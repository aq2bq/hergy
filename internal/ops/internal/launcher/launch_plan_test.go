package launcher

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/status"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/screenlog"
)

func TestRexBootContinuesOnlyAfterMissingReceipt(t *testing.T) {
	for _, tc := range []struct {
		marker       string
		continueBoot bool
	}{
		{"no-receipt-demo-lead", true},
		{"fail-prompt-demo-lead", false},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			f := newRexLaunch(t)
			f.set(t, tc.marker, "")
			err := f.Boot("hergy up demo")
			if err == nil || IsUndelivered(err) != tc.continueBoot || f.Received("demo-lead") || f.Started("demo-lead") ||
				f.Received("demo-builder") != tc.continueBoot || f.Started("demo-builder") != tc.continueBoot {
				t.Fatalf("boot = %v, trace = %s", err, f.trace(t))
			}
			if missing, ok := errors.AsType[*Undelivered](err); ok && (missing.RuleID() != "prompt.missing-receipt" ||
				missing.Pane != f.paneOf("demo-lead") || !strings.Contains(err.Error(), "hergy reprompt demo-lead")) {
				t.Fatalf("wrong receipt error: %+v", missing)
			}
		})
	}
}

func TestRexBootPreflightRejectsConflictingNamesOrBadDirectory(t *testing.T) {
	f := newRexLaunch(t)
	f.starts[0].Cwd += "/missing"
	if err := f.Boot(""); err == nil || f.CreatedTeamTab() || !strings.Contains(err.Error(), f.starts[0].Cwd) {
		t.Fatalf("bad directory: %v", err)
	}
	f.starts[0].Cwd = f.root
	f.boot(t)
	if err := f.Boot(""); err == nil || !strings.Contains(err.Error(), "demo-lead") ||
		!strings.Contains(err.Error(), "demo-builder") || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("duplicate boot = %v, trace = %s", err, f.trace(t))
	}
}

func TestRexStatusRowsMembersThenWorkers(t *testing.T) {
	f := newRexLaunch(t)
	lead, builder := f.member("lead"), f.member("builder")
	lead.Role = "planner"
	builder.Role = "builder"
	observed := func(label string) name.Seen { return f.member(label).Name.Observation() }
	teamLabel := f.team.Observation()
	agents := []terminal.Agent{
		{Name: observed("helper"), PaneID: "worker-pane", TabID: "worker-tab", Kind: agentkind.FromProfile("codex"), Status: "working"},
		{Name: observed("lead"), PaneID: "member-pane", TabID: "team-tab", Kind: agentkind.FromProfile("opencode"), Status: "done"},
		{Name: observed("lead"), PaneID: "duplicate-pane", TabID: "team-tab", Kind: agentkind.FromProfile("claude")},
		{Name: observed("other-worker"), PaneID: "other-pane", TabID: "other-tab"},
		{Name: observed("no-pane"), TabID: "worker-tab"},
		{Name: observed("no-tab"), PaneID: "pane"},
		{PaneID: "nameless", TabID: "worker-tab"},
	}
	tabs := []terminal.Tab{
		{ID: "team-tab", Label: teamLabel},
		{ID: "worker-tab", Label: observedname.Observe("worker:demo/helper")},
		{ID: "other-tab", Label: observedname.Observe("worker:demo-other/worker")},
	}
	var reads []string
	roster := rexadapter.ObserveRoster(teamLabel, []staffing.MemberStart{lead, builder}, agents, tabs)
	rows := status.FromRoster(roster, func(member name.Seen) (string, error) {
		reads = append(reads, member.String())
		return "plan drawn", nil
	})
	if len(rows) != 3 || !slices.Equal(reads, []string{"demo-lead"}) {
		t.Fatalf("rows = %+v, screens = %v", rows, reads)
	}
	if r := rows[0]; r.Name != "demo-lead" || !r.Live || r.Worker || r.PaneID != "member-pane" ||
		r.Role != "planner" || r.Kind != "opencode" || r.State != "done" || r.Screen != screenlog.Hash("plan drawn") {
		t.Errorf("lead row = %+v", r)
	}
	if r := rows[1]; r.Name != "demo-builder" || r.Live || r.Role != "builder" || r.Kind != "claude" {
		t.Errorf("builder row = %+v", r)
	}
	if r := rows[2]; r.Name != "demo-helper" || !r.Live || !r.Worker || r.State != "working" {
		t.Errorf("worker row = %+v", r)
	}
}

func TestWatcherStripSharesAvailableRows(t *testing.T) {
	unavailable := errors.New("rows unavailable")
	for _, tc := range []struct {
		rows int
		err  error
		want float64
	}{
		{24, nil, 19.0 / 24},
		{10, nil, 0.85},
		{24, unavailable, 0.85},
		{11, nil, 6.0 / 11},
	} {
		if got := membersShare(tc.rows, tc.err); got != tc.want {
			t.Errorf("share(%d, %v) = %v, want %v", tc.rows, tc.err, got, tc.want)
		}
	}
	for _, tc := range []struct {
		rows, tab int
		want      float64
	}{
		{6, 24, 2.0 / 24},
		{4, 24, 0},
		{3, 24, 0},
		{6, 0, 0},
		{6, -5, 0},
	} {
		if got := stripMove(tc.rows, tc.tab); got != tc.want {
			t.Errorf("move(%d, %d) = %v, want %v", tc.rows, tc.tab, got, tc.want)
		}
	}
}

func TestRexBootKeepsCreatedTabWhenNamingFails(t *testing.T) {
	f := newRexLaunch(t)
	f.set(t, "fail-window-label", "yes")
	err := f.Boot("hergy up demo")
	if err == nil || !f.CreatedTeamTab() || strings.Contains(f.trace(t), "prompt") {
		t.Fatalf("boot = %v, tab = %s, calls = %s", err, f.tabID(), f.trace(t))
	}
}

func TestRexWatcherFailureLetsMembersStart(t *testing.T) {
	f := newRexLaunch(t)
	f.WithWatcher([]string{"watcher-probe"})
	f.set(t, "fail-run", "demo-turns")
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	if !f.Received("demo-lead") || !f.Received("demo-builder") || !strings.Contains(f.out.String(), "watcher could not be started") ||
		strings.Contains(f.trace(t), "prompt demo-turns") {
		t.Fatalf("boot after watcher failure: %s\n%s", &f.out, f.trace(t))
	}
}

func TestRexWatcherSplitsFromMeasuredRowsAndWaitsForThemToSettle(t *testing.T) {
	for _, tc := range []struct {
		label, rootRows, watcherRows, ratio string
		waits                               int
		wantRows                            bool
	}{
		{"known", `{"rows":20}`, `{"rows":8}`, "25", 3, true},
		{"unknown root", "unavailable", `{"rows":8}`, "15", 0, false},
		{"unknown strip", `{"rows":20}`, "unavailable", "25", 0, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := newRexLaunch(t)
			f.WithWatcher([]string{"watcher-probe"})
			f.set(t, "rows-demo-lead", tc.rootRows)
			f.set(t, "rows-demo-turns", tc.watcherRows)
			waits := 0
			f.WithWaitClock(nil, func(d time.Duration) {
				waits++
				if d != settleStep || waits > tc.waits {
					t.Fatalf("unexpected settle wait %d of %d: %s", waits, tc.waits, d)
				}
				f.set(t, "rows-demo-turns", `{"rows":4}`)
			})
			if err := f.Boot("hergy up demo"); err != nil {
				t.Fatal(err)
			}
			splits, err := os.ReadFile(filepath.Join(f.root, "splits"))
			if err != nil || !strings.Contains(string(splits), "demo-turns below "+tc.ratio+"\n") || waits != tc.waits ||
				strings.Contains(f.out.String(), "keeps 4 rows") != tc.wantRows || strings.Contains(f.out.String(), "keeps 0 rows") {
				t.Fatalf("splits = %q, %v, waits = %d, output = %s", splits, err, waits, &f.out)
			}
		})
	}
}

func TestRexBootStopsWhenTheReservationRefuses(t *testing.T) {
	f := newRexLaunch(t)
	conflict := errors.New("reservation refused")
	f.BeforeBoot(func(_, _ string) (*host.Rex, error) {
		return nil, conflict
	})
	if err := f.Boot("hergy up demo"); !errors.Is(err, conflict) ||
		f.CreatedTeamTab() || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("boot = %v, placement = %s, trace = %s", err, f.tabID(), f.trace(t))
	}
}
