// Package rexfixture provides scripted Rex control replies for tests.
package rexfixture

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// RexRequest contains the control values used by the socket fixture.
type RexRequest struct {
	ID      string
	Method  string
	Payload struct {
		Kinds   []string `json:"kinds"`
		Queries []string `json:"queries"`
		Session string   `json:"session_id"`
		Block   string   `json:"block_id"`
	}
}

// RexSocket serves predetermined Rex responses for a test.
func RexSocket(t *testing.T, reply func(RexRequest) string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hergy-ops-rex-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "rex.sock")
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_SERVER", "unix://"+path)
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{Subprotocols: []string{"rex.control.v1"}}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		var hello json.RawMessage
		if conn.ReadJSON(&hello) != nil || conn.WriteJSON(map[string]string{"type": "welcome"}) != nil {
			return
		}
		for {
			var request RexRequest
			if conn.ReadJSON(&request) != nil {
				return
			}
			answer := map[string]any{"type": "response", "id": request.ID, "seq": 0}
			if payload := reply(request); payload != "" {
				answer["payload"] = json.RawMessage(payload)
			} else {
				answer["error"] = map[string]string{"code": "not_found", "message": request.Method}
			}
			if conn.WriteJSON(answer) != nil {
				return
			}
		}
	})}
	done := make(chan struct{})
	go func() { defer close(done); _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close(); <-done })
}

// Args adapts a control read to the legacy launcher fixture’s scripted response.
func (r RexRequest) Args() []string {
	session, block := r.Payload.Session, r.Payload.Block
	if r.Method == "session.view" {
		return []string{"api", "call", "-s", session, r.Method}
	}
	if terminal, ok := strings.CutPrefix(r.Method, "com.superlogical.terminal."); ok {
		if terminal == "format" {
			return []string{"capture", "-s", session, "-b", block, "--trim", "--unwrap"}
		}
		return []string{"block", "call", "-s", session, "-b", block, terminal}
	}
	return nil
}

// Result encodes the scripted response as a control payload.
func (r RexRequest) Result(data []byte) string {
	if r.Method == "com.superlogical.terminal.format" {
		data, _ = json.Marshal(map[string]string{"content": string(data)})
	}
	return string(data)
}
