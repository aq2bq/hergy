package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexStatusMarksAnUnchangedWorkingScreen(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "working"), cliBlock(2, "demo-builder", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	previous := screenClock
	t.Cleanup(func() { screenClock = previous })
	now := time.Unix(1000, 0)
	screenClock = func() time.Time { return now }

	wantCLIContains(t, mustRun(t, "status", "demo"), "demo-lead: working\n")
	now = now.Add(12 * time.Minute)
	wantCLIContains(t, mustRun(t, "status", "demo"), "demo-lead: working (unchanged for 12 min)\n")
	out := mustRun(t, "status", "demo", "--json")
	var got statusJSONInstance
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Instance != "demo" || len(got.Members) != 2 {
		t.Fatalf("status JSON: %s", out)
	}
	lead, builder := got.Members[0], got.Members[1]
	if lead.Name != "demo-lead" || lead.State != "working" || !lead.Live || lead.UnchangedMinutes == nil || *lead.UnchangedMinutes != 12 ||
		builder.Name != "demo-builder" || builder.State != "idle" || !builder.Live || builder.UnchangedMinutes != nil {
		t.Errorf("status JSON: %s", out)
	}

	writeFile(t, filepath.Join(root, "screen"), "changed screen\n")
	now = now.Add(8 * time.Minute)
	wantCLIContains(t, mustRun(t, "status", "demo"), "demo-lead: working\n")
	onlyCLIRexReads(t, root)
}

func TestRexStatusReportsMembersAndJudgement(t *testing.T) {
	for _, tc := range []struct {
		name, lead, builder, builderText, judgement string
		worker                                      bool
	}{
		{"blocked", "working", "blocked", "blocked (waiting for permission)", "waiting for permission", true},
		{"idle", "idle", "idle", "idle", "stalled", false},
		{"absent", "idle", "", "not running", "stalled", false},
		{"working", "working", "idle", "idle", "working", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, root := newCLIRex(t)
			mustRun(t, "new", "demo")
			team := cliWindow(1, "demo", cliBlock(1, "demo-lead", tc.lead))
			if tc.builder != "" {
				team.Blocks = append(team.Blocks, cliBlock(2, "demo-builder", tc.builder))
			}
			windows := []cliRexWindow{team}
			if tc.worker {
				windows = append(windows, cliWindow(2, "worker:demo/helper", cliBlock(3, "demo-helper", "idle")))
			}
			registerCLIRun(t, f.proj, "demo", "demo", windows...)
			if tc.worker {
				if err := teststate.Hire("demo", teststate.Worker{Name: "demo-helper", From: "lead"}); err != nil {
					t.Fatal(err)
				}
			}
			placeCLIWindows(t, root, windows...)
			out := mustRun(t, "status", "demo", "--lang", "ja")
			wantCLIContains(t, out, "team instance: demo\n", "demo-lead: "+tc.lead+"\n",
				"demo-builder: "+tc.builderText+"\n", "no watcher is running", "\n"+tc.judgement+"\n")
			if tc.worker {
				wantCLIContains(t, out, "demo-helper: idle (worker)\n")
			}
			onlyCLIRexReads(t, root)
		})
	}
}

func TestRexStatusAndLsDistinguishTeamNamesFromTemplates(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	alpha := cliWindow(1, "alpha", cliBlock(1, "alpha-lead", "idle"))
	beta := cliWindow(2, "beta", cliBlock(2, "beta-lead", "working"))
	unregistered := cliWindow(3, "demo", cliBlock(3, "demo-lead", "working"))
	registerCLIRun(t, f.proj, "alpha", "demo", alpha)
	registerCLIRun(t, f.proj, "beta", "demo", beta)
	placeCLIWindows(t, root, alpha, beta, unregistered)

	for _, name := range []string{"alpha", "beta"} {
		out := mustRun(t, "status", name)
		wantCLIContains(t, out, "team instance: "+name+" (from demo)\n", name+"-lead:")
		if strings.Count(out, "-lead:") != 1 {
			t.Errorf("status for %s includes a sibling: %s", name, out)
		}
	}
	out := mustRun(t, "status")
	wantCLIContains(t, out, "team instance: alpha (from demo)\n  members: 2\n  workers: 0\n  stalled\n",
		"team instance: beta (from demo)\n  members: 2\n  workers: 0\n  working\n")
	if strings.Count(out, "team instance: ") != 2 {
		t.Errorf("unexpected team in status: %s", out)
	}
	wantCLIContains(t, mustRun(t, "ls"), "team template: demo\n", "  running: alpha, beta\n")
	if _, stderr, code := run("status", "demo"); code == 0 {
		t.Errorf("an unregistered window became a running team: %s", stderr)
	}
}

func TestRexStatusContinuesPastUnavailableTemplates(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	mustRun(t, "new", "broken")
	mustRun(t, "new", "missing")
	remote := t.TempDir()
	away, broken, missing, local := cliWindow(1, "a-away", cliBlock(2, "a-away-lead", "idle")),
		cliWindow(2, "b-broken", cliBlock(3, "b-broken-lead", "idle")),
		cliWindow(3, "c-missing", cliBlock(4, "c-missing-lead", "idle")),
		cliWindow(4, "z-local", cliBlock(1, "z-local-lead", "idle"))
	registerCLIRun(t, remote, "a-away", "other", away)
	registerCLIRun(t, f.proj, "b-broken", "broken", broken)
	registerCLIRun(t, f.proj, "c-missing", "missing", missing)
	registerCLIRun(t, f.proj, "z-local", "demo", local)
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "broken", "team.yaml"), "version: [\n")
	if err := os.Remove(filepath.Join(f.proj, ".hergy", "teams", "missing", "team.yaml")); err != nil {
		t.Fatal(err)
	}
	placeCLIWindows(t, root, away, broken, missing, local)
	out := mustRun(t, "status")
	wantCLIContains(t, out, "team instance: a-away (from other)\n  the team template is not in this project",
		"team instance: b-broken (from broken)\n  detail:", ".hergy/teams/broken/team.yaml",
		"team instance: c-missing (from missing)", "team instance: z-local (from demo)\n  members: 2\n")
}

func TestRexStatusWithoutRunningTeams(t *testing.T) {
	newCLIRex(t)
	wantLines(t, mustRun(t, "status"), "no team instances are running")
	wantCLIContains(t, mustRun(t, "status", "--json"), `"teams": []`)
}

func TestRexStatusKeepsTemplateAndHireOrderInTextAndJSON(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	windows := []cliRexWindow{
		cliWindow(1, "demo", cliBlock(1, "demo-lead", "blocked")),
		cliWindow(2, "worker:demo/zeta", cliBlock(2, "demo-zeta", "blocked")),
		cliWindow(3, "worker:demo/alpha", cliBlock(3, "demo-alpha", "done")),
	}
	registerCLIRun(t, f.proj, "demo", "demo", windows...)
	for _, label := range []string{"demo-zeta", "demo-alpha"} {
		if err := teststate.Hire("demo", teststate.Worker{Name: label, From: "lead"}); err != nil {
			t.Fatal(err)
		}
	}
	placeCLIWindows(t, root, windows...)

	text := mustRun(t, "status", "demo")
	lines := []string{
		"demo-lead: blocked (waiting for permission)",
		"demo-builder: not running",
		"demo-zeta: blocked (waiting for permission) (worker)",
		"demo-alpha: done (worker)",
	}
	if !strings.Contains(text, strings.Join(lines, "\n")+"\n") {
		t.Fatalf("status text lost its ordered member and worker lines:\n%s", text)
	}
	var list statusJSONList
	raw := mustRun(t, "status", "--json")
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Instances) != 1 {
		t.Fatalf("status list = %s, %v", raw, err)
	}
	want := []statusRowJSON{
		{Name: "demo-lead", State: "blocked", Live: true},
		{Name: "demo-builder", State: "not running"},
		{Name: "demo-zeta", State: "blocked", Live: true, Worker: true},
		{Name: "demo-alpha", State: "done", Live: true, Worker: true},
	}
	if got := list.Instances[0].Members; !slices.Equal(got, want) {
		t.Fatalf("status JSON rows = %+v, want %+v", got, want)
	}
}

func TestRexStatusShowsUndeliveredFromTheWatchersCheckpoint(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	teamPane := cliWindow(1, "demo", cliBlock(1, "demo-lead", "done"))
	watcherBlock := cliBlock(2, "demo-turns", "")
	watcherPane := cliWindow(2, "turns:demo", watcherBlock)
	registerCLIRun(t, f.proj, "demo", "demo", teamPane)
	placeCLIWindows(t, root, teamPane, watcherPane)

	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	instance, _ := domainname.ParseInstanceName("demo")
	run, ok, err := store.Read(instance)
	if err != nil || !ok {
		t.Fatalf("read launch: %t, %v", ok, err)
	}
	watcher, err := store.StageWatcher(instance, run.Generation(), watcherBlock.Label)
	if err != nil {
		t.Fatal(err)
	}
	window, _ := rexid.ParseWindow(watcherPane.ID)
	block, _ := rexid.ParseBlock(watcherBlock.ID)
	if err := store.PlaceRexAttempt(instance, run.Generation(), watcher, window, block); err != nil {
		t.Fatal(err)
	}
	executable := run.Launch().Executable
	if executable == "" {
		executable = "/fixture/hergy"
	}
	processFile := filepath.Join(root, watcherBlock.ID+".process")
	writeFile(t, processFile, fmt.Sprintf(`{"foreground":{"pid":8,"name":"hergy","path":%q}}`, executable))

	dir, err := statefile.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	previous := screenClock
	t.Cleanup(func() { screenClock = previous })
	now := time.Unix(1000, 0).UTC()
	screenClock = func() time.Time { return now }
	launch := run.Staffing()
	model := turntaking.NewInstance(launch.Ref())
	model.SetParticipations(launch.Participations(), now)

	out := mustRun(t, "status", "demo", "--json")
	if strings.Contains(out, `"undelivered"`) {
		t.Fatalf("status with an empty inbox and box = %s", out)
	}

	inbox := turnfile.InboxDir(dir, "demo")
	oldest := now.Add(-2 * time.Minute)
	queued := turntaking.TeamMessage{Sender: staffing.MemberRef{Launch: "audit", Name: "audit-writer"},
		Recipient: launch.Member("demo-lead"), At: oldest, Text: "boxed"}
	model.ReceiveTeamMessage(queued)
	if err := turnfile.Write(turnfile.Path(dir, "demo"), "demo", model); err != nil {
		t.Fatal(err)
	}
	if err := turnfile.WriteInbox(inbox, queued); err != nil {
		t.Fatal(err)
	}
	queued.At, queued.Text = now.Add(-time.Minute), "unread"
	if err := turnfile.WriteInbox(inbox, queued); err != nil {
		t.Fatal(err)
	}

	wantCLIContains(t, mustRun(t, "status", "demo", "--lang", "ja"), "demo-lead: done",
		"undelivered to demo-lead: 2 messages, oldest 2m0s ago (the watcher last recorded its status as unknown)")
	wantCLIContains(t, mustRun(t, "status"), "  undelivered to demo-lead: 2 messages")
	check := func(out, reason string) {
		t.Helper()
		entry := fmt.Sprintf(`{"member":"demo-lead","count":2,"oldest_at":%q,"reason":%q}`, oldest.Format(time.RFC3339), reason)
		var value struct {
			Undelivered []map[string]any `json:"undelivered"`
		}
		if err := json.Unmarshal([]byte(out), &value); err != nil {
			t.Fatal(err)
		}
		var want map[string]any
		if err := json.Unmarshal([]byte(entry), &want); err != nil {
			t.Fatal(err)
		}
		if len(value.Undelivered) != 1 || !maps.Equal(value.Undelivered[0], want) {
			t.Fatalf("undelivered = %s, want %s", out, entry)
		}
	}
	check(mustRun(t, "status", "demo", "--json"), "status_unknown")
	var all struct {
		Teams []json.RawMessage `json:"teams"`
	}
	if err := json.Unmarshal([]byte(mustRun(t, "status", "--json")), &all); err != nil || len(all.Teams) != 1 {
		t.Fatalf("status JSON list = %v, %v", all, err)
	}
	check(string(all.Teams[0]), "status_unknown")
	writeFile(t, processFile, `{"last_exit":{"exit_code":0}}`)
	check(mustRun(t, "status", "demo", "--json"), "no_watcher")
	if items, err := turnfile.ReadInbox(inbox); err != nil || len(items) != 2 {
		t.Fatalf("status changed the inbox: %v, %v", items, err)
	}
	onlyCLIRexReads(t, root)
}
