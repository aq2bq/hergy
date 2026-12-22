package main

import (
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/fsnotify/fsnotify"
	"github.com/gorilla/websocket"
)

func serveControl(root string, endpoint string) {
	socket, err := url.Parse(endpoint)
	check(err)
	listener, err := net.Listen("unix", socket.Path)
	check(err)
	upgrader := websocket.Upgrader{Subprotocols: []string{"rex.control.v1"}}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		controlConnection(conn, root)
	})}
	send(object{"ready": true})
	check(server.Serve(listener))
}

type controlRequest struct {
	Type, ID, Method string
	Payload          struct {
		Session string `json:"session_id"`
		Block   string `json:"block_id"`
	}
}

type controlFixture struct {
	current   fixture
	revisions map[string]uint64
	session   string
	all       bool
	seq       uint64
}

func controlConnection(conn *websocket.Conn, root string) {
	var hello controlRequest
	if conn.ReadJSON(&hello) != nil || hello.Type != "hello" {
		return
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	defer func() { _ = watcher.Close() }()
	if watcher.Add(filepath.Join(root, "rex")) != nil || conn.WriteJSON(object{"type": "welcome"}) != nil {
		return
	}
	next := make(chan controlRequest)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		defer close(next)
		for {
			var req controlRequest
			if conn.ReadJSON(&req) != nil {
				return
			}
			select {
			case next <- req:
			case <-stop:
				return
			}
		}
	}()
	f := controlFixture{current: openFixture(root), revisions: map[string]uint64{}}
	for {
		select {
		case req, ok := <-next:
			if !ok || !f.changed(conn, openFixture(root)) {
				return
			}
			payload := f.reply(req)
			answer := object{"type": "response", "id": req.ID, "seq": f.seq, "payload": payload}
			if payload == nil {
				answer["error"] = object{"code": "not_found", "message": req.Method}
			}
			if conn.WriteJSON(answer) != nil {
				return
			}
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			switch filepath.Base(event.Name) {
			case "created.json", "agents.json", "tabs.json", "workspaces.json":
				if !f.changed(conn, openFixture(root)) {
					return
				}
			}
		case <-watcher.Errors:
			return
		}
	}
}

func (f *controlFixture) changed(conn *websocket.Conn, next fixture) bool {
	prev := f.current
	f.current = next
	if !f.all && f.session == "" {
		return true
	}
	if f.all && !slices.Equal(prev.sessions, next.sessions) {
		if !f.event(conn, "session_created", object{}) {
			return false
		}
	}
	for _, session := range next.sessions {
		id := session.ID
		if !f.all && f.session != id {
			continue
		}
		if !reflect.DeepEqual(prev.view(id), next.view(id)) {
			f.revisions[id]++
			if !f.sessionEvent(conn, id, "session_view_changed", object{"revision": f.revisions[id]}) {
				return false
			}
		}
		for _, agent := range next.agents {
			tab := slices.IndexFunc(next.tabs, func(row tab) bool { return row.ID == agent.Tab })
			if tab < 0 || id != fixtureSession(next.tabs[tab]) {
				continue
			}
			block := fixtureBlock(agent)
			old := prev.findAgent(block)
			if old.Label == "" || old == agent {
				continue
			}
			if !f.sessionEvent(conn, id, "block_event", object{"block_id": block, "creator_name": "com.superlogical.terminal", "name": "program_status_changed"}) {
				return false
			}
		}
	}
	return true
}

func fixtureSession(row tab) string { return id("session", or(row.Session, "w1")) }
func fixtureBlock(row agent) string { return id("block", row.Block) }

func (f *controlFixture) event(conn *websocket.Conn, kind string, payload object) bool {
	f.seq++
	return conn.WriteJSON(object{"type": "event", "seq": f.seq, "payload": object{"type": kind, "payload": payload}}) == nil
}

func (f *controlFixture) sessionEvent(conn *websocket.Conn, id, kind string, payload object) bool {
	return f.event(conn, "session_event", object{"session_id": id, "event": object{"type": kind, "payload": payload}})
}

func (f *controlFixture) view(id string) object {
	view := f.current.view(id)
	view["revision"] = f.revisions[id]
	return view
}

func (f *controlFixture) reply(req controlRequest) object {
	session := req.Payload.Session
	switch req.Method {
	case "session.attach_all":
		f.all = true
		return object{"sessions": f.current.sessions}
	case "session.list":
		return object{"sessions": f.current.sessions}
	case "session.attach":
		f.session = session
		return object{"view": f.view(session)}
	case "session.view":
		return f.view(session)
	case "target.resolve":
		return nil
	}
	const terminal = "com.superlogical.terminal."
	member := f.current.findAgent(req.Payload.Block)
	switch method := strings.TrimPrefix(req.Method, terminal); method {
	case "format":
		return object{"content": string(f.current.screen(member))}
	case "size":
		return object{"cols": 120, "rows": 40}
	case "program_resume_records":
		return object{"records": []object{}}
	default:
		if strings.HasPrefix(req.Method, terminal) {
			return blockResult([]string{method}, member)
		}
	}
	return nil
}
