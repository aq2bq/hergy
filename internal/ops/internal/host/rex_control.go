package host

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

	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/gorilla/websocket"
)

const (
	rexControlProtocol = "rex.control.v1"
	rexAPIRevision     = 31
	rexRequestTimeout  = 10 * time.Second
)

type rexFrame struct {
	Type, ID string
	Seq      uint64
	Payload  json.RawMessage
	Error    *rexAPIError
	event    rexEvent
	early    []rexEvent
}

type rexAPIError struct{ Code, Message string }

func (e *rexAPIError) Error() string { return "rex: " + e.Code + ": " + e.Message }

type rexControl struct {
	conn    *websocket.Conn
	frames  chan rexFrame
	cancel  context.CancelFunc
	done    chan struct{}
	id      uint64
	readErr error
}

// RexTurnEndpoint selects the endpoint used by the local Rex CLI.
func RexTurnEndpoint(ctx context.Context) (string, error) { return rexcmd.Endpoint(ctx) }

func openRexControl(ctx context.Context, endpoint string) (*rexControl, error) {
	socket, err := url.Parse(endpoint)
	if err != nil || socket.Scheme != "unix" || !filepath.IsAbs(socket.Path) {
		return nil, errors.New("the Rex control connection requires a local Unix socket")
	}
	dialer := websocket.Dialer{
		HandshakeTimeout: rexRequestTimeout,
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
	control := &rexControl{conn: conn, frames: make(chan rexFrame, 32), cancel: cancel, done: make(chan struct{})}
	conn.SetReadLimit(1 << 20)
	go control.receive(ctx)
	if err := control.hello(ctx); err != nil {
		control.close()
		return nil, err
	}
	return control, nil
}

func (c *rexControl) hello(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, rexRequestTimeout)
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

func (c *rexControl) receive(ctx context.Context) {
	defer close(c.done)
	defer func() { _ = c.conn.Close() }()
	defer close(c.frames)
	c.readErr = c.read(ctx)
}

func (c *rexControl) receiveError() error {
	<-c.done
	return c.readErr
}

func (c *rexControl) read(ctx context.Context) error {
	var buffer bytes.Buffer
	var frame rexFrame
	var body rexEventBody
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
		frame = rexFrame{Payload: frame.Payload[:0]}
		if err := json.Unmarshal(buffer.Bytes(), &frame); err != nil {
			return err
		}
		message := frame
		switch frame.Type {
		case "event":
			body = rexEventBody{}
			if err := json.Unmarshal(frame.Payload, &body); err != nil {
				return err
			}
			event := body.event(frame.Seq)
			send, err := sequence.observe(event)
			if err != nil {
				return err
			}
			if !send {
				continue
			}
			message = rexFrame{Type: "event", event: event}
		case "response":
			if !sequence.active {
				message.early, err = sequence.attach(frame.Seq)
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
			return errors.New("Rex receive queue overflow")
		}
	}
}

func (c *rexControl) close() {
	c.cancel()
	_ = c.conn.Close()
	<-c.done
}

func (c *rexControl) write(request any) error {
	if err := c.conn.SetWriteDeadline(time.Now().Add(rexRequestTimeout)); err != nil {
		return err
	}
	return c.conn.WriteJSON(request)
}

// The feed sends one request at a time. Events continue coming while it waits.
func (c *rexControl) call(ctx context.Context, method string, input any, out any, apply func(rexEvent)) (rexFrame, error) {
	ctx, cancel := context.WithTimeout(ctx, rexRequestTimeout)
	defer cancel()
	c.id++
	id := strconv.FormatUint(c.id, 10)
	if err := c.write(map[string]any{"type": "request", "id": id, "method": method, "payload": input}); err != nil {
		return rexFrame{}, err
	}
	for {
		select {
		case <-ctx.Done():
			return rexFrame{}, ctx.Err()
		case frame, ok := <-c.frames:
			if !ok {
				return rexFrame{}, c.receiveError()
			}
			if frame.Type == "event" {
				if apply == nil {
					return rexFrame{}, fmt.Errorf("unexpected Rex frame type %q", frame.Type)
				}
				apply(frame.event)
				continue
			}
			if frame.Type != "response" || frame.ID != id {
				return rexFrame{}, fmt.Errorf("unexpected Rex frame type %q", frame.Type)
			}
			if err := ctx.Err(); err != nil {
				return rexFrame{}, err
			}
			if frame.Error != nil {
				return frame, frame.Error
			}
			return frame, json.Unmarshal(frame.Payload, out)
		}
	}
}
