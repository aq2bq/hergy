package rexclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

const receiveSession = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
const receiveBlock = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"

func TestRexReceiveChecksIgnoredEventNumbersWithoutQueueing(t *testing.T) {
	for _, tc := range []struct {
		name string
		skip int
	}{
		{name: "continuous"},
		{name: "gap in ignored events", skip: 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const end = 100
			last := end
			if tc.skip != 0 {
				last = tc.skip + 1
			}
			endpoint := receiveSocket(t, func(conn *websocket.Conn) {
				for seq := 1; seq <= last; seq++ {
					if seq != tc.skip && conn.WriteMessage(websocket.TextMessage, ignoredRexEvent(seq)) != nil {
						return
					}
				}
				if tc.skip == 0 {
					if err := conn.WriteMessage(websocket.TextMessage, receiveViewEvent(end+1)); err != nil {
						t.Error(err)
					}
				}
			})
			c := attachForReceiveTest(t, endpoint)
			select {
			case message, ok := <-c.Frames():
				if tc.skip != 0 {
					if ok {
						t.Fatalf("ignored event gap produced a frame: %+v", message)
					}
					if err := c.ReceiveError(); err == nil || !strings.Contains(err.Error(), "expected 42, received 43") {
						t.Fatalf("ignored event gap closed the socket with %v", err)
					}
				} else {
					want := Event{Seq: end + 1, Detail: ViewChanged{Session: receiveSession, Revision: 3}}
					if !ok || message.Event == nil || *message.Event != want {
						t.Fatalf("receiver got %+v, open=%t, want %+v", message.Event, ok, want)
					}
				}
			case <-time.After(5 * time.Second):
				t.Fatal("receiver did not deliver the view change or close")
			}
		})
	}
}

func TestRexReceiveKeepsSequenceAcrossUnknownEventPayloads(t *testing.T) {
	for _, tc := range []struct {
		name, event string
	}{
		{"unknown session event", `{"type":"session_custom_changed","payload":{"revision":"opaque"}}`},
		{"foreign block creator", fmt.Sprintf(`{"type":"block_event","payload":{"creator_name":"example.custom","block_id":%q,"name":{"opaque":true}}}`, receiveBlock)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := receiveSocket(t, func(conn *websocket.Conn) {
				unknown := fmt.Appendf(nil, `{"type":"event","seq":1,"payload":{"type":"session_event","payload":{"session_id":%q,"event":%s}}}`, receiveSession, tc.event)
				if err := conn.WriteMessage(websocket.TextMessage, unknown); err != nil {
					t.Error(err)
					return
				}
				_ = conn.WriteMessage(websocket.TextMessage, receiveViewEvent(2))
			})
			c := attachForReceiveTest(t, endpoint)
			select {
			case frame, ok := <-c.Frames():
				if !ok {
					t.Fatalf("receiver closed before delivering the view change: %v", c.ReceiveError())
				}
				want := Event{Seq: 2, Detail: ViewChanged{Session: receiveSession, Revision: 3}}
				if frame.Event == nil || *frame.Event != want {
					t.Fatalf("receiver got %+v, want %+v", frame.Event, want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("receiver did not deliver the view change")
			}
		})
	}
}

func TestRexReceiveClosesOnMalformedViewEventPayload(t *testing.T) {
	endpoint := receiveSocket(t, func(conn *websocket.Conn) {
		badView := strings.Replace(string(receiveViewEvent(1)), `"revision":3`, `"revision":"opaque"`, 1)
		if err := conn.WriteMessage(websocket.TextMessage, []byte(badView)); err != nil {
			t.Error(err)
		}
	})
	c := attachForReceiveTest(t, endpoint)
	select {
	case <-c.Done():
		err := c.ReceiveError()
		if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); !ok || typeErr.Value != "string" {
			t.Fatalf("malformed view event closed the receiver with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("malformed view event did not close the receiver")
	}
}

func TestRexReceiveQueueStillClosesOnUsefulOverflow(t *testing.T) {
	endpoint := receiveSocket(t, func(conn *websocket.Conn) {
		for seq := 1; seq <= 64; seq++ {
			if err := conn.WriteMessage(websocket.TextMessage, receiveViewEvent(seq)); err != nil {
				return
			}
		}
	})
	c := attachForReceiveTest(t, endpoint)
	select {
	case <-c.Done():
		if err := c.ReceiveError(); err == nil || !strings.Contains(err.Error(), "receive queue overflow") {
			t.Fatalf("saturated queue closed with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("saturated queue did not close")
	}
}

func attachForReceiveTest(t *testing.T, endpoint string) *Control {
	t.Helper()
	c, err := OpenControl(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	var reply json.RawMessage
	if _, err := c.Attach(t.Context(), "", &reply); err != nil {
		t.Fatal(err)
	}
	return c
}

func receiveSocket(t *testing.T, events func(*websocket.Conn)) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hergy-receive-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "rex.sock")
	listen, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{Subprotocols: []string{rexControlProtocol}}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		if err := acceptReceiveSubscription(conn); err != nil {
			t.Error(err)
			return
		}
		events(conn)
		var extra json.RawMessage
		if err := conn.ReadJSON(&extra); err == nil {
			t.Errorf("unexpected Rex request %s", extra)
		}
	})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listen)
	}()
	t.Cleanup(func() { _ = server.Close(); <-done })
	return "unix://" + path
}

func acceptReceiveSubscription(conn *websocket.Conn) error {
	var hello struct{ Type string }
	if err := conn.ReadJSON(&hello); err != nil {
		return err
	}
	if hello.Type != "hello" {
		return fmt.Errorf("hello = %+v", hello)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"welcome"}`)); err != nil {
		return err
	}
	var request struct{ ID, Method string }
	if err := conn.ReadJSON(&request); err != nil {
		return err
	}
	if request.Method != "session.attach_all" {
		return fmt.Errorf("attach_all = %+v", request)
	}
	reply := fmt.Appendf(nil, `{"type":"response","id":%q,"seq":0,"payload":{"sessions":[]}}`, request.ID)
	return conn.WriteMessage(websocket.TextMessage, reply)
}

func receiveViewEvent(seq int) []byte {
	return fmt.Appendf(nil, `{"type":"event","seq":%d,"payload":{"type":"session_event","payload":{"session_id":%q,"event":{"type":"session_view_changed","payload":{"revision":3}}}}}`, seq, receiveSession)
}

func ignoredRexEvent(seq int) []byte {
	if seq%4 == 3 {
		return fmt.Appendf(nil, `{"type":"event","seq":%d,"payload":{"type":"client_joined","payload":{}}}`, seq)
	}
	events := [...]string{"title_changed", "pwd_changed", "size_changed"}
	return fmt.Appendf(nil, `{"type":"event","seq":%d,"payload":{"type":"session_event","payload":{"session_id":%q,"event":{"type":"block_event","payload":{"block_id":%q,"creator_name":"com.superlogical.terminal","name":%q}}}}}`, seq, receiveSession, receiveBlock, events[seq%4])
}
