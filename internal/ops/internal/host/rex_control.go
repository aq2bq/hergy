package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/rexcli"
	"github.com/gorilla/websocket"
)

const (
	rexControlProtocol = "rex.control.v1"
	rexAPIRevision     = 31
	rexRequestTimeout  = 10 * time.Second
)

// rexFrame is a frame from the team's control connection. Only the feed
// interprets it, including events interleaved with replies to its reads.
type rexFrame struct {
	Type, ID string
	Seq      uint64
	Payload  json.RawMessage
	Error    *rexAPIError
}

type rexAPIError struct{ Code, Message string }

func (e *rexAPIError) Error() string { return "rex: " + e.Code + ": " + e.Message }

type rexControl struct {
	conn   *websocket.Conn
	frames chan rexFrame
	cancel context.CancelFunc
	done   chan struct{}
	id     uint64
}

// RexTurnEndpoint selects the endpoint used by the local Rex CLI.
func RexTurnEndpoint(ctx context.Context) (string, error) {
	if endpoint := os.Getenv("REX_SERVER"); endpoint != "" {
		return endpoint, nil
	}
	status, err := rexJSON[struct{ Endpoint string }](ctx, rexcli.Run, nil, "server", "status", "--json")
	return status.Endpoint, err
}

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
	for {
		var frame rexFrame
		if err := c.conn.ReadJSON(&frame); err != nil {
			return
		}
		select {
		case c.frames <- frame:
		case <-ctx.Done():
			return
		default:
			return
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
func (c *rexControl) call(ctx context.Context, method string, input any, out any, apply func(rexFrame)) (uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, rexRequestTimeout)
	defer cancel()
	c.id++
	id := strconv.FormatUint(c.id, 10)
	if err := c.write(map[string]any{"type": "request", "id": id, "method": method, "payload": input}); err != nil {
		return 0, err
	}
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case frame, ok := <-c.frames:
			if !ok {
				return 0, io.EOF
			}
			if frame.Type == "event" {
				apply(frame)
				continue
			}
			if frame.Type != "response" || frame.ID != id {
				return 0, fmt.Errorf("unexpected Rex frame type %q", frame.Type)
			}
			if frame.Error != nil {
				return frame.Seq, frame.Error
			}
			return frame.Seq, json.Unmarshal(frame.Payload, out)
		}
	}
}
