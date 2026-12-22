package host

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/gorilla/websocket"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

const (
	feedSession = "session:01a27827-3a32-7de2-8311-7bab3356b0bd"
	feedWindow  = "window:01a27827-3a5c-74e5-a45d-90b85942a5e0"
	feedBlock   = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
)

func feedTeam(t *testing.T) *Rex {
	t.Helper()
	store := runningstate.At(t.TempDir())
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	team, _ := name.ParseTeamName("demo")
	def, _ := name.ParseDefinitionName("demo")
	session, _ := rexid.ParseSession(feedSession)
	window, _ := rexid.ParseWindow(feedWindow)
	block, _ := rexid.ParseBlock(feedBlock)
	gen, err := store.Begin(team, runningstate.Launch{Definition: def, Project: project, TeamYAML: project,
		Workspace: runningstate.Workspace{ID: feedSession}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(team, gen, "demo-lead", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PlaceRexAttempt(team, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	driver := &Rex{ctx: t.Context()}
	driver.bind(team, gen, session, store)
	return driver
}

type feedScript struct {
	method string
	frames []string
}

func feedSocket(t *testing.T, scripts ...[]feedScript) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hergy-feed-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "rex.sock")
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan []feedScript, len(scripts))
	for _, script := range scripts {
		requests <- script
	}
	close(requests)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{Subprotocols: []string{rexControlProtocol}}
		conn, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		runFeedScript(t, conn, <-requests)
	})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() { _ = server.Close(); <-done })
	return "unix://" + path
}

func runFeedScript(t *testing.T, conn *websocket.Conn, script []feedScript) {
	t.Helper()
	var hello struct{ Type string }
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "hello" {
		t.Errorf("hello = %+v, %v", hello, err)
		return
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"welcome"}`)); err != nil {
		t.Error(err)
		return
	}
	for _, step := range script {
		var req struct{ ID, Method string }
		if err := conn.ReadJSON(&req); err != nil || req.Method != step.method {
			t.Errorf("want %s, got %+v, %v", step.method, req, err)
			return
		}
		for _, frame := range step.frames {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(strings.Replace(frame, `"id":"1"`, fmt.Sprintf(`"id":%q`, req.ID), 1))); err != nil {
				t.Error(err)
				return
			}
		}
	}
	// Leave the connection up until the test sends a closing frame, or close
	// explicitly when the script calls for a disconnect.
	var extra json.RawMessage
	if err := conn.ReadJSON(&extra); err == nil {
		t.Errorf("unexpected Rex request %s", extra)
	}
}

func feedReply(seq int, payload string) string {
	return fmt.Sprintf(`{"type":"response","id":"1","seq":%d,"payload":%s}`, seq, payload)
}

func feedView(revision int, label string) string {
	return fmt.Sprintf(`{"revision":%d,"session_id":%q,"windows":[{"window_id":%q,"label":%q,"layers":[{"blocks":[{"block_id":%q,"label":"demo-lead"}]}]}]}`,
		revision, feedSession, feedWindow, label, feedBlock)
}

func revisionEvent(seq, revision int) string {
	return fmt.Sprintf(`{"type":"event","seq":%d,"payload":{"type":"session_event","payload":{"session_id":%q,"event":{"type":"session_view_changed","payload":{"revision":%d}}}}}`, seq, feedSession, revision)
}

func blockStatusEvent(seq int) string {
	return fmt.Sprintf(`{"type":"event","seq":%d,"payload":{"type":"session_event","payload":{"session_id":%q,"event":{"type":"block_event","payload":{"block_id":%q,"creator_name":"com.superlogical.terminal","name":"program_status_changed"}}}}}`, seq, feedSession, feedBlock)
}

func processStep(seq int) feedScript {
	return feedScript{"com.superlogical.terminal.process", []string{feedReply(seq, `{"foreground":{"pid":7,"name":"codex"}}`)}}
}

func statusStep(seq int, state string, before ...string) feedScript {
	return feedScript{"com.superlogical.terminal.program_status", append(before, feedReply(seq, fmt.Sprintf(`{"records":[{"app":"codex","owner":{"pid":7,"name":"codex"},"state":%q}]}`, state)))}
}

func assertFeedSnapshot(t *testing.T, feed *RexTurnFeed, tab, status string) {
	t.Helper()
	snapshot, _, err := feed.Current(t.Context())
	if err != nil || len(snapshot.Tabs) != 1 || snapshot.Tabs[0].Label.String() != tab || len(snapshot.Agents) != 1 || snapshot.Agents[0].Status != status {
		t.Fatalf("snapshot = %+v, %v, want %s/%s", snapshot, err, tab, status)
	}
}

func TestRexFeedAppliesOutOfOrderRevisionsOnce(t *testing.T) {
	for _, olderFirst := range []bool{true, false} {
		t.Run(fmt.Sprint(olderFirst), func(t *testing.T) {
			older, newer := 2, 3
			if !olderFirst {
				older, newer = newer, older
			}
			endpoint := feedSocket(t, []feedScript{
				{"session.attach", []string{revisionEvent(1, older), revisionEvent(2, newer), feedReply(0, `{"view":`+feedView(1, "old")+`}`)}},
				{"session.view", []string{feedReply(2, feedView(3, "demo"))}},
				processStep(2), statusStep(2, "idle"),
			})
			feed, err := feedTeam(t).TurnFeed(t.Context(), endpoint)
			if err != nil {
				t.Fatal(err)
			}
			defer feed.Close()
			assertFeedSnapshot(t, feed, "demo", "idle")
			assertFeedSnapshot(t, feed, "demo", "idle")
		})
	}
}

func TestRexFeedReconnectReadsChangesMissedWhileAway(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "original")+`}`)}},
		processStep(0), statusStep(0, "idle"),
	}, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(5, "renamed")+`}`)}},
		processStep(0), statusStep(0, "working", blockStatusEvent(1)),
		statusStep(1, "done"),
	})
	team := feedTeam(t)
	feed, err := team.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	assertFeedSnapshot(t, feed, "original", "idle")
	feed.Close()
	feed, err = team.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	assertFeedSnapshot(t, feed, "renamed", "done")
}

func TestRexEndpointParsesEncodedUnixPath(t *testing.T) {
	endpoint := "unix:///tmp/unknown%20rex%20socket"
	_, err := openRexControl(context.Background(), endpoint)
	if err == nil || !strings.Contains(err.Error(), "/tmp/unknown rex socket") {
		t.Fatalf("dial %q = %v", endpoint, err)
	}
}

func attachAllStep(seq int, before ...string) feedScript {
	return feedScript{"session.attach_all", append(before, feedReply(seq, fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"work"}]}`, feedSession)))}
}

func TestRexAllUsesOneObservationAndInvalidatesScreen(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		attachAllStep(1, revisionEvent(1, 5), revisionEvent(2, 3)),
		{"session.view", []string{feedReply(2, feedView(3, "demo"))}},
		processStep(2), statusStep(2, "idle"),
		{terminalMethod + "format", []string{blockStatusEvent(3), feedReply(2, `{"content":"old"}`)}},
		statusStep(3, "blocked"),
	})
	t.Setenv("REX_SERVER", endpoint)
	reader, err := OpenRex(t.Context(), feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for range 2 {
		got, err := reader.All(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		run := got.Layout().Runs()[0]
		agents, err := got.Agents(run)
		if err != nil || len(agents) != 1 || agents[0].Status != "idle" {
			t.Fatalf("agents=%+v, %v", agents, err)
		}
	}
	got, err := reader.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	run := got.Layout().Runs()[0]
	target, ok := got.Target(run, observedname.Observe("demo-lead"))
	if !ok {
		t.Fatal("screen target missing")
	}
	if screen, err := reader.Screen(t.Context(), target); err == nil || screen != "" {
		t.Fatalf("screen=%q, %v", screen, err)
	}
	got, err = reader.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	agents, err := got.Agents(got.Layout().Runs()[0])
	if err != nil || len(agents) != 1 || agents[0].Status != "blocked" {
		t.Fatalf("agents=%+v, %v", agents, err)
	}
}

func TestRexRejectsMissingEventSequence(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		attachAllStep(0, revisionEvent(2, 3)),
	})
	t.Setenv("REX_SERVER", endpoint)
	if reader, err := OpenRex(t.Context(), feedTeam(t).store); err == nil {
		reader.Close()
		t.Fatal("accepted incomplete Rex events")
	}
}

func TestRexCurrentIncludesNextChange(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
		processStep(0), statusStep(0, "idle"),
		{terminalMethod + "format", []string{blockStatusEvent(1), feedReply(0, `{"content":"screen"}`)}},
		statusStep(1, "done"),
	})
	team := feedTeam(t)
	turns, err := team.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer turns.Close()
	got, next, err := turns.Current(t.Context())
	if err != nil || len(got.Agents) != 1 || got.Agents[0].Status != "idle" {
		t.Fatalf("snapshot=%+v, %v", got, err)
	}
	s, err := turns.reader.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	target, ok := s.Target(s.Layout().Runs()[0], observedname.Observe("demo-lead"))
	if !ok {
		t.Fatal("screen target missing")
	}
	_, _ = turns.reader.Screen(t.Context(), target)
	select {
	case <-next:
	default:
		t.Fatal("change from previous observation was lost")
	}
	assertFeedSnapshot(t, turns, "demo", "done")
}
