package rexclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gorilla/websocket"
)

const (
	rexControlProtocol = "rex.control.v1"
	rexAPIRevision     = 31
	// RequestTimeout bounds a request to the local control socket.
	RequestTimeout = 10 * time.Second
)

// Frame is a message on the Rex control connection.
type Frame struct {
	Type    string          `json:"Type"`
	ID      string          `json:"ID"`
	Seq     uint64          `json:"Seq"`
	Payload json.RawMessage `json:"Payload"`
	Error   *APIError       `json:"Error"`
	// Event and Early come from numbered event frames read on this connection.
	Event Event   `json:"-"`
	Early []Event `json:"-"`
}

// APIError is an error response from the Rex control server.
type APIError struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

func (e *APIError) Error() string { return "rex: " + e.Code + ": " + e.Message }

// Control owns a single local Rex control connection.
type Control struct {
	conn    *websocket.Conn
	frames  chan Frame
	cancel  context.CancelFunc
	done    chan struct{}
	id      uint64
	readErr error
}

// OpenControl opens a local Unix socket and completes the control handshake.
func OpenControl(ctx context.Context, endpoint string) (*Control, error) {
	socket, err := url.Parse(endpoint)
	if err != nil || socket.Scheme != "unix" || !filepath.IsAbs(socket.Path) {
		return nil, errors.New("the Rex control connection requires a local Unix socket")
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: RequestTimeout,
		Subprotocols:     []string{rexControlProtocol},
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket.Path)
		},
	}
	conn, res, err := dialer.DialContext(ctx, "ws://localhost/api/control", nil)
	if err != nil {
		if res != nil {
			_ = res.Body.Close()
		}
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	control := &Control{conn: conn, frames: make(chan Frame, 32), cancel: cancel, done: make(chan struct{})}
	conn.SetReadLimit(1 << 20)
	go control.receive(ctx)
	if err := control.hello(ctx); err != nil {
		control.Close()
		return nil, err
	}
	return control, nil
}

func (c *Control) hello(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	hello := map[string]any{
		"type": "hello", "api_revision": rexAPIRevision, "api_min_revision": rexAPIRevision,
		"client": map[string]string{"kind": "cli", "name": "hergy"},
	}
	if err := c.write(hello); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case frame, ok := <-c.frames:
		if !ok || frame.Type != "welcome" || c.conn.Subprotocol() != rexControlProtocol {
			return errors.New("control protocol rejected by Rex")
		}
		return nil
	}
}

func (c *Control) receive(ctx context.Context) {
	defer close(c.done)
	defer func() { _ = c.conn.Close() }()
	defer close(c.frames)
	c.readErr = c.read(ctx)
}

// ReceiveError waits for the receiver and returns its error.
func (c *Control) ReceiveError() error {
	<-c.done
	return c.readErr
}

func (c *Control) read(ctx context.Context) error {
	var buffer bytes.Buffer
	var frame Frame
	var sequence rexEventSequence
	for {
		_, reader, err := c.conn.NextReader()
		if err != nil {
			return err
		}
		buffer.Reset()
		if _, err := buffer.ReadFrom(reader); err != nil {
			return err
		}
		frame = Frame{Payload: frame.Payload[:0]}
		if err := json.Unmarshal(buffer.Bytes(), &frame); err != nil {
			return err
		}
		message := frame
		switch frame.Type {
		case "event":
			detail, err := decodeRexEvent(frame.Payload)
			if err != nil {
				return err
			}
			send, err := sequence.observe(frame.Seq, detail)
			if err != nil {
				return err
			}
			if !send {
				continue
			}
			message = Frame{Type: "event", Event: Event{Seq: frame.Seq, Detail: detail}}
		case "response":
			if !sequence.active {
				message.Early, err = sequence.attach(frame.Seq)
				if err != nil {
					return err
				}
			}
			frame.Payload = nil // the owner now holds the response bytes
		default:
			frame.Payload = nil
		}
		select {
		case c.frames <- message:
		case <-ctx.Done():
			return ctx.Err()
		default:
			return errors.New("Rex receive queue overflow") //nolint:staticcheck // ST1005: preserve Rex as a proper name in the diagnostic.
		}
	}
}

// Close closes the connection and waits for the receiver.
func (c *Control) Close() {
	c.cancel()
	_ = c.conn.Close()
	<-c.done
}

func (c *Control) write(request any) error {
	if err := c.conn.SetWriteDeadline(time.Now().Add(RequestTimeout)); err != nil {
		return err
	}
	return c.conn.WriteJSON(request)
}

// Call sends a request while also receiving events. Calls are serialized by the owner.
func (c *Control) Call(ctx context.Context, method string, input any, out any, apply func(Event)) (Frame, error) {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	c.id++
	id := strconv.FormatUint(c.id, 10)
	if err := c.write(map[string]any{"type": "request", "id": id, "method": method, "payload": input}); err != nil {
		return Frame{}, err
	}
	for {
		select {
		case <-ctx.Done():
			return Frame{}, ctx.Err()
		case frame, ok := <-c.frames:
			if !ok {
				return Frame{}, c.ReceiveError()
			}
			if frame.Type == "event" {
				if apply == nil {
					return Frame{}, fmt.Errorf("unexpected Rex frame type %q", frame.Type)
				}
				apply(frame.Event)
				continue
			}
			if frame.Type != "response" || frame.ID != id {
				return Frame{}, fmt.Errorf("unexpected Rex frame type %q", frame.Type)
			}
			if err := ctx.Err(); err != nil {
				return Frame{}, err
			}
			if frame.Error != nil {
				return frame, frame.Error
			}
			return frame, json.Unmarshal(frame.Payload, out)
		}
	}
}

// Frames is the connection's incoming stream. The owner reads it between calls.
func (c *Control) Frames() <-chan Frame { return c.frames }

// Done closes after the receiver stops.
func (c *Control) Done() <-chan struct{} { return c.done }

// Attach subscribes to a Rex session, or all sessions if session is empty.
// It decodes the initial reply into out and returns events newer than the reply.
func (c *Control) Attach(ctx context.Context, session string, out any) ([]Event, error) {
	method := "session.attach_all"
	input := map[string]string{"event_scope": "all"}
	if session != "" {
		method, input = "session.attach", map[string]string{"session_id": session}
	}
	reply, err := c.Call(ctx, method, input, out, nil)
	return reply.Early, err
}
