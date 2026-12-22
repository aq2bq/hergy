package ops

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/websocket"
)

type testRexRequest struct {
	ID      string
	Method  string
	Payload struct {
		Session string `json:"session_id"`
		Block   string `json:"block_id"`
	}
}

func testRexSocket(t *testing.T, reply func(testRexRequest) string) {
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
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			var request testRexRequest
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
