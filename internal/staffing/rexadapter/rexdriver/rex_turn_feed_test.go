package rexdriver

import (
	"context"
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

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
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
	store := staffingfile.At(t.TempDir())
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	teamInstance, _ := name.ParseInstanceName("demo")
	def, _ := name.ParseTemplateName("demo")
	session, _ := rexid.ParseSession(feedSession)
	window, _ := rexid.ParseWindow(feedWindow)
	block, _ := rexid.ParseBlock(feedBlock)
	gen, err := store.Begin(teamInstance, staffingfile.LaunchInputs{Template: def, Project: project, TeamYAML: project,
		Workspace: staffingfile.Workspace{ID: feedSession}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(teamInstance, gen, "demo-lead", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PlaceRexAttempt(teamInstance, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	driver := &Rex{ctx: t.Context()}
	driver.bind(teamInstance, gen, session, store)
	return driver
}

type feedScript struct {
	method string
	frames []string
}

func feedSocket(t *testing.T, scripts ...[]feedScript) string {
	t.Helper()
	requests := make(chan []feedScript, len(scripts))
	for _, script := range scripts {
		requests <- script
	}
	close(requests)
	return serveFeedSocket(t, func(conn *websocket.Conn) { runFeedScript(t, conn, <-requests) })
}

func serveFeedSocket(t *testing.T, handle func(*websocket.Conn)) string {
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
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{Subprotocols: []string{"rex.control.v1"}}
		conn, err := u.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		handle(conn)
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
	if err := replyToFeedScript(conn, script); err != nil {
		t.Error(err)
		return
	}
	expectFeedClose(t, conn)
}

func replyToFeedScript(conn *websocket.Conn, script []feedScript) error {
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
	return replyToFeedSteps(conn, script)
}

func replyToFeedSteps(conn *websocket.Conn, script []feedScript) error {
	for _, step := range script {
		var req struct{ ID, Method string }
		if err := conn.ReadJSON(&req); err != nil {
			return fmt.Errorf("want %s: %w", step.method, err)
		}
		if req.Method != step.method {
			return fmt.Errorf("want %s, got %+v", step.method, req)
		}
		for _, frame := range step.frames {
			if err := conn.WriteMessage(websocket.TextMessage, []byte(strings.Replace(frame, `"id":"1"`, fmt.Sprintf(`"id":%q`, req.ID), 1))); err != nil {
				return err
			}
		}
	}
	return nil
}

func expectFeedClose(t *testing.T, conn *websocket.Conn) {
	t.Helper()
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
	teamInstance := feedTeam(t)
	feed, err := teamInstance.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	assertFeedSnapshot(t, feed, "original", "idle")
	feed.Close()
	feed, err = teamInstance.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	assertFeedSnapshot(t, feed, "renamed", "done")
}

func TestRexFeedRechecksProcessWhenStatusOwnerNameChanges(t *testing.T) {
	const renamed = "codex.1.old"
	for _, tc := range []struct {
		name, refreshed, want string
		ownerPID              int
	}{
		{name: "renamed", ownerPID: 7, refreshed: renamed, want: "done"},
		{name: "different PID", ownerPID: 8},
		{name: "still different", ownerPID: 7, refreshed: "unrelated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := []feedScript{
				{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
				processStep(0), statusStep(0, "working", blockStatusEvent(1)),
				{terminalMethod + "program_status", []string{feedReply(1, fmt.Sprintf(
					`{"records":[{"app":"codex","owner":{"pid":%d,"name":%q},"state":"done"}]}`, tc.ownerPID, renamed))}},
			}
			if tc.refreshed != "" {
				steps = append(steps, feedScript{terminalMethod + "process", []string{feedReply(1, fmt.Sprintf(
					`{"foreground":{"pid":7,"name":%q,"argv0":"/bin/codex"}}`, tc.refreshed))}})
			}
			endpoint := feedSocket(t, steps)
			feed, err := feedTeam(t).TurnFeed(t.Context(), endpoint)
			if err != nil {
				t.Fatal(err)
			}
			defer feed.Close()
			assertFeedSnapshot(t, feed, "demo", tc.want)
		})
	}
}

func TestRexEndpointParsesEncodedUnixPath(t *testing.T) {
	endpoint := "unix:///tmp/unknown%20rex%20socket"
	_, err := rexclient.OpenControl(context.Background(), endpoint)
	if err == nil || !strings.Contains(err.Error(), "/tmp/unknown rex socket") {
		t.Fatalf("dial %q = %v", endpoint, err)
	}
}

func attachAllStep(seq int, before ...string) feedScript {
	return feedScript{"session.attach_all", append(before, feedReply(seq, fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"work"}]}`, feedSession)))}
}

func TestRexReaderRefreshesTheWorkspaceListAfterASessionEvent(t *testing.T) {
	event := `{"type":"event","seq":1,"payload":{"type":"session_label_changed","payload":{}}}`
	list := fmt.Sprintf(`{"sessions":[{"session_id":%q,"label":"renamed"}]}`, feedSession)
	endpoint := feedSocket(t, []feedScript{
		attachAllStep(0, event),
		{"session.list", []string{feedReply(1, list)}},
		{"session.view", []string{feedReply(1, feedView(1, "demo"))}},
		processStep(1), statusStep(1, "idle"),
	})
	t.Setenv("REX_SERVER", endpoint)
	reader, err := OpenRex(t.Context(), feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	got, err := reader.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if spaces := got.Layout().Workspaces(); len(spaces) != 1 || spaces[0].ID != feedSession || spaces[0].Label != "renamed" {
		t.Fatalf("workspaces after session event = %+v", spaces)
	}
	if runs := got.Layout().Runs(); len(runs) != 1 || len(runs[0].Panes()) != 1 {
		t.Fatalf("launch after session event = %+v", runs)
	}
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
	target, ok := got.Target(run, name.Observe("demo-lead"))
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
	teamInstance := feedTeam(t)
	turns, err := teamInstance.TurnFeed(t.Context(), endpoint)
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
	target, ok := s.Target(s.Layout().Runs()[0], name.Observe("demo-lead"))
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

func TestWatchRexReattachesAfterServerClosesLaggingConnection(t *testing.T) {
	first := []feedScript{attachAllStep(0), {"session.view", []string{feedReply(0, feedView(1, "demo"))}}, processStep(0), statusStep(0, "blocked")}
	second := []feedScript{attachAllStep(0), {"session.view", []string{feedReply(0, feedView(1, "demo"))}}, processStep(0), statusStep(0, "idle")}
	disconnect := make(chan struct{})
	reconnected := make(chan struct{})
	connections := make(chan []feedScript, 2)
	connections <- first
	connections <- second
	close(connections)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	endpoint := serveFeedSocket(t, func(conn *websocket.Conn) {
		script, ok := <-connections
		if !ok {
			t.Error("extra connection")
			return
		}
		if err := replyToFeedScript(conn, script); err != nil {
			t.Error(err)
			return
		}
		if script[3].frames[0] == first[3].frames[0] {
			select {
			case <-ctx.Done():
			case <-disconnect:
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "8 MiB lag"))
			}
			return
		}
		close(reconnected)
		expectFeedClose(t, conn)
	})
	reader, ready := newRexReader(ctx, feedTeam(t).store, rexReadSource{endpoint: endpoint, watch: true})
	defer func() { cancel(); reader.Close() }()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	initial, err := reader.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	old, ok := initial.Target(initial.Layout().Runs()[0], name.Observe("demo-lead"))
	if !ok {
		t.Fatal("initial target missing")
	}
	close(disconnect)
	select {
	case <-reconnected:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	fresh, err := reader.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := fresh.Agents(fresh.Layout().Runs()[0])
	if err != nil || len(agents) != 1 || agents[0].Status != "idle" {
		t.Fatalf("fresh agents = %+v, %v", agents, err)
	}
	if _, err := reader.Screen(ctx, old); err == nil {
		t.Fatal("accepted a screen target from the old connection")
	}
}

func TestRexControlRejectsOldReplyID(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		attachAllStep(0),
		{"session.view", []string{`{"type":"response","id": "1","seq":0,"payload":{}}`}},
	})
	t.Setenv("REX_SERVER", endpoint)
	r, err := OpenRex(t.Context(), feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.All(t.Context()); err == nil || !strings.Contains(err.Error(), "unexpected Rex frame") {
		t.Fatalf("old reply got error %v", err)
	}
}

func TestRexRefreshesChangedReportsBeforeAnyNewRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), rexclient.RequestTimeout)
	defer cancel()
	change := make(chan struct{})
	refreshed := make(chan struct{})
	endpoint := serveFeedSocket(t, func(conn *websocket.Conn) {
		initial := []feedScript{attachAllStep(0), {"session.view", []string{feedReply(0, feedView(1, "demo"))}}, processStep(0), statusStep(0, "idle")}
		if err := replyToFeedScript(conn, initial); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-change:
		case <-ctx.Done():
			return
		}
		title := strings.Replace(blockStatusEvent(1), "program_status_changed", "title_changed", 1)
		if err := conn.WriteMessage(websocket.TextMessage, []byte(title)); err != nil {
			t.Error(err)
			return
		}
		if err := conn.WriteMessage(websocket.TextMessage, []byte(blockStatusEvent(2))); err != nil {
			t.Error(err)
			return
		}
		if err := replyToFeedSteps(conn, []feedScript{statusStep(2, "done")}); err != nil {
			t.Error(err)
			return
		}
		close(refreshed)
		expectFeedClose(t, conn)
	})
	t.Setenv("REX_SERVER", endpoint)
	reader, err := OpenRex(ctx, feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.All(ctx); err != nil {
		t.Fatal(err)
	}
	close(change)
	select {
	case <-refreshed:
	case <-ctx.Done():
		t.Fatal("Rex waited for another read before refreshing the report")
	}
	got, err := reader.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := got.Agents(got.Layout().Runs()[0])
	if err != nil || len(agents) != 1 || agents[0].Status != "done" {
		t.Fatalf("agents = %+v, %v", agents, err)
	}
}

func TestRexCanceledReadDoesNotConsumeAnotherRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), rexclient.RequestTimeout)
	defer cancel()
	pending := make(chan struct{})
	resume := make(chan struct{})
	endpoint := serveFeedSocket(t, func(conn *websocket.Conn) {
		initial := []feedScript{attachAllStep(0), {"session.view", []string{feedReply(0, feedView(1, "demo"))}}, processStep(0)}
		if err := replyToFeedScript(conn, initial); err != nil {
			t.Error(err)
			return
		}
		var req struct{ ID, Method string }
		if err := conn.ReadJSON(&req); err != nil || req.Method != terminalMethod+"program_status" {
			t.Errorf("status request = %+v, %v", req, err)
			return
		}
		close(pending)
		select {
		case <-resume:
		case <-ctx.Done():
			return
		}
		text := strings.Replace(statusStep(0, "done").frames[0], `"id":"1"`, fmt.Sprintf(`"id":%q`, req.ID), 1)
		if err := conn.WriteMessage(websocket.TextMessage, []byte(text)); err != nil {
			t.Error(err)
			return
		}
		expectFeedClose(t, conn)
	})
	t.Setenv("REX_SERVER", endpoint)
	reader, err := OpenRex(ctx, feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	call, stop := context.WithCancel(ctx)
	defer stop()
	canceled := make(chan error, 1)
	go func() { _, err := reader.All(call); canceled <- err }()
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	active := make(chan error, 1)
	go func() {
		got, err := reader.All(ctx)
		if err == nil {
			agents, readErr := got.Agents(got.Layout().Runs()[0])
			if readErr != nil {
				err = readErr
			} else if len(agents) != 1 || agents[0].Status != "done" {
				err = fmt.Errorf("agents = %+v", agents)
			}
		}
		active <- err
	}()
	stop()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v", err)
	}
	close(resume)
	if err := <-active; err != nil {
		t.Fatal(err)
	}
}

func TestRexCloseRechecksGenerationBeforeWriting(t *testing.T) {
	r := feedTeam(t)
	state, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	r.query = func(context.Context, string, any, any) error {
		t.Fatal("stale selection queried the replacement run")
		return nil
	}
	r.run = func(context.Context, []byte, ...string) ([]byte, error) {
		t.Fatal("stale selection wrote to Rex")
		return nil, nil
	}
	if _, err := r.store.Begin(r.team, state.Launch()); err != nil {
		t.Fatal(err)
	}
	if err := r.ClosePane(name.PaneID(feedBlock)); !errors.Is(err, staffingfile.ErrRunChanged) {
		t.Fatalf("close = %v", err)
	}
}

func TestRexWorkerDownTabRejectsAnOldHireBeforeClosingPanes(t *testing.T) {
	r := feedTeam(t)
	hire := staffingfile.Worker{Name: "demo-worker", Time: time.Unix(100, 0)}
	if err := r.store.Hire(r.team, r.generation, hire); err != nil {
		t.Fatal(err)
	}
	state, err := r.current()
	if err != nil {
		t.Fatal(err)
	}
	plan, ok := state.Staffing().PlanWorkerDown(hire.Name)
	if !ok {
		t.Fatal("worker has no down plan")
	}
	hire.Time = hire.Time.Add(time.Second)
	if err := r.store.Hire(r.team, r.generation, hire); err != nil {
		t.Fatal(err)
	}
	r.query = func(context.Context, string, any, any) error {
		t.Fatal("an old down plan accessed Rex")
		return nil
	}
	if err := r.CloseWorkerDownTab(feedWindow, plan); !errors.Is(err, staffingfile.ErrRunChanged) {
		t.Fatalf("close worker tab = %v", err)
	}
	if err := r.CloseWorkerDownPane(name.PaneID(feedBlock), plan); !errors.Is(err, staffingfile.ErrRunChanged) {
		t.Fatalf("close worker pane = %v", err)
	}
}

func TestRexTurnsKeepSubscriptionWhenBlockClosesBeforeViewUpdates(t *testing.T) {
	missing := `{"type":"response","id":"1","seq":0,"error":{"code":"not_found","message":"block closed"}}`
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
		{terminalMethod + "process", []string{missing}},
		{"session.view", []string{feedReply(0, feedView(1, "demo"))}},
	})
	feed, err := feedTeam(t).TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	got, next, err := feed.Current(t.Context())
	if err != nil || len(got.Agents) != 0 {
		t.Fatalf("closed block: agents=%+v, err=%v", got.Agents, err)
	}
	select {
	case <-next:
		t.Fatal("subscription closed before the layout event")
	default:
	}
	got, _, err = feed.Current(t.Context())
	if err != nil || len(got.Agents) != 0 {
		t.Fatalf("next read: agents=%+v, err=%v", got.Agents, err)
	}
}

func TestRexAttachIgnoresUnneededEventsBeforeReply(t *testing.T) {
	const ignored = 100
	events := make([]string, 0, ignored+1)
	for i := range ignored {
		events = append(events, strings.Replace(blockStatusEvent(i+1), "program_status_changed", "title_changed", 1))
	}
	events = append(events, revisionEvent(ignored+1, 3))
	endpoint := feedSocket(t, []feedScript{
		attachAllStep(0, events...),
		{"session.view", []string{feedReply(ignored+1, feedView(3, "demo"))}},
		processStep(ignored + 1), statusStep(ignored+1, "idle"),
	})
	t.Setenv("REX_SERVER", endpoint)
	reader, err := OpenRex(t.Context(), feedTeam(t).store)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	got, err := reader.All(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	agents, err := got.Agents(got.Layout().Runs()[0])
	if err != nil || len(agents) != 1 || agents[0].Status != "idle" {
		t.Fatalf("agents=%+v, err=%v", agents, err)
	}
}

func TestTurnRecoveryReusesTheConnectionAndCachedProcess(t *testing.T) {
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
		{"server.status", []string{feedReply(0, `{"instance_id":"example-instance"}`)}},
		processStep(0), statusStep(0, "done"),
	})
	feed, err := feedTeam(t).TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	for range 2 {
		s, _, err := feed.CurrentWithProcesses(t.Context())
		if err != nil || s.Instance != "example-instance" || len(s.Processes) != 1 ||
			s.Processes[0].Agent.Member.Name != "demo-lead" || !s.Processes[0].ProcessRead || !s.Processes[0].StatusRead || s.Processes[0].Status != rexclient.StatusDone {
			t.Fatalf("snapshot = %+v, %v", s, err)
		}
	}
}

func TestTurnRecoveryReadsEveryRegistrationEvenWithoutAPane(t *testing.T) {
	driver := feedTeam(t)
	worker, err := driver.store.NewRexAttempt(driver.team, driver.generation, "demo-worker", agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
		{"server.status", []string{feedReply(0, `{"instance_id":"example-instance"}`)}},
		processStep(0), statusStep(0, "done"),
	})
	feed, err := driver.TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()

	snapshot, _, err := feed.CurrentWithProcesses(t.Context())
	if err != nil || len(snapshot.Processes) != 2 {
		t.Fatalf("process readings = %+v, %v", snapshot.Processes, err)
	}
	for _, reading := range snapshot.Processes {
		if reading.Agent.Member.Name == worker.Label {
			if string(reading.Agent.ID) != worker.ID || reading.Agent.Pane != "" || reading.ProcessRead || reading.StatusRead {
				t.Fatalf("unplaced worker's reading = %+v", reading)
			}
			return
		}
	}
	t.Fatalf("process readings omitted the unplaced worker: %+v", snapshot.Processes)
}
