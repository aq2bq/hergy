package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	launch "github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func registeredDown(t *testing.T, team name.TeamName) staffing.Down {
	t.Helper()
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	launch, exists, err := store.ReadLaunch(team)
	if err != nil || !exists {
		t.Fatalf("read launch %s: exists %v, error %v", team, exists, err)
	}
	return launch.PlanDown()
}

func downRex(f *rexLaunch, path string, self name.PaneID, dry bool) (int, error) {
	switch path {
	case "by name":
		return f.downWithOrder(launch.DownReportOrder{
			Members: []name.Seen{name.Observe("demo-lead"), name.Observe("demo-builder"), name.Observe("demo-missing")}, RosterFirst: true,
		}, self, dry)
	case "stopped":
		return f.downWithOrder(launch.DownReportOrder{}, self, dry)
	default:
		return f.downFromDefinition(append(slices.Clone(f.starts), f.member("missing")), self, dry)
	}
}

func (f *rexLaunch) downFromDefinition(members []staffing.MemberStart, self name.PaneID, dry bool) (int, error) {
	order := launch.DownReportOrder{RosterFirst: true}
	for _, member := range members {
		order.Members = append(order.Members, member.Name.Observation())
	}
	return f.downWithOrder(order, self, dry)
}

func (f *rexLaunch) downWithOrder(order launch.DownReportOrder, self name.PaneID, dry bool) (int, error) {
	count, _, err := f.Down(order, self, dry)
	return count, err
}

func TestRexTeamDownPlansAndClosesOnlyOwnedPanes(t *testing.T) {
	for _, path := range []string{"members", "by name", "stopped"} {
		t.Run(path, func(t *testing.T) {
			f := newRexLaunch(t)
			f.WithWatcher([]string{"watcher-probe"})
			f.boot(t)
			worker := f.member("helper")
			hire := launch.On(f.starts, f.team.Observation(), f.project, f.driver, 3000, &f.out)
			var workerPane name.PaneID
			hire.Observe(func(event launch.Event) {
				if event.Member == worker.Name.String() && event.Pane != "" {
					workerPane = event.Pane
				}
			})
			if err := hire.Hire(&worker, "review"); err != nil {
				t.Fatal(err)
			}
			lead := f.paneOf("demo-lead")
			builder := f.paneOf("demo-builder")
			f.set(t, f.paneOf("demo-builder").String()+".process", exitedRexProcess)
			f.set(t, "window:01a27827-3a5c-74e5-a45d-90b85942a5ff", "demo-other")
			f.set(t, "block:01a27827-3a5c-74e5-a45d-90b85942a5ff", "demo-other-lead window:01a27827-3a5c-74e5-a45d-90b85942a5ff")
			f.set(t, "window:01a27827-3a5c-74e5-a45d-90b85942a5fe", "worker:template/helper")
			f.set(t, "block:01a27827-3a5c-74e5-a45d-90b85942a5fe", "template-helper window:01a27827-3a5c-74e5-a45d-90b85942a5fe")
			f.set(t, "calls", "")
			f.out.Reset()
			f.WithWaitClock(nil, func(time.Duration) { t.Fatal("dry down waited for release") })

			count, err := downRex(f, path, lead, true)
			if err != nil || count != 4 || strings.TrimSpace(f.trace(t)) != "" {
				t.Fatalf("dry down = %d, %v, calls = %q", count, err, f.trace(t))
			}
			for _, want := range []string{
				i18n.Tf("down.would_close_self", "demo-lead", lead),
				i18n.Tf("down.would_close_stopped", "demo-builder", builder),
				i18n.Tf("down.would_close_worker", "demo-helper", workerPane),
			} {
				if !strings.Contains(f.out.String(), want) {
					t.Errorf("dry output lacks %q: %s", want, &f.out)
				}
			}
			registered := registeredDown(t, f.team).Panes()
			var planned []staffing.PaneRef
			for _, closed := range f.ClosedPanes() {
				planned = append(planned, staffing.PaneRef(closed.Pane))
			}
			slices.Sort(registered)
			slices.Sort(planned)
			if !slices.Equal(registered, planned) {
				t.Fatalf("registered panes %v differ from planned panes %v", registered, planned)
			}
			absent := 0
			if path != "stopped" {
				absent = 1
			}
			if !strings.Contains(f.out.String(), i18n.Tf("down.dry_done", 4, absent)) ||
				(absent == 1 && !strings.Contains(f.out.String(), i18n.Tf("down.would_skip", "demo-missing"))) {
				t.Errorf("dry output has wrong plan totals: %s", &f.out)
			}
			f.useLauncher(3000)
			f.out.Reset()
			if count, err := downRex(f, path, lead, false); err != nil || count != 4 {
				t.Fatalf("down = %d, %v", count, err)
			}
			closed := f.ClosedPanes()
			if len(closed) != 4 || closed[3].Pane != lead {
				t.Fatalf("closed = %v", closed)
			}
			if !slices.ContainsFunc(closed, func(p launch.ClosedPane) bool { return p.Pane == workerPane && p.Worker }) ||
				!slices.ContainsFunc(closed, func(p launch.ClosedPane) bool { return p.Name.String() == "demo-turns" && p.Watcher }) {
				t.Fatalf("worker or watcher missing: %v", closed)
			}
			if strings.Contains(f.trace(t), "90b85942a5ff") || strings.Contains(f.trace(t), "90b85942a5fe") {
				t.Fatal("closed a pane from the other team")
			}
			if !strings.Contains(f.out.String(), i18n.Tf("down.done", 4, absent)) ||
				(absent == 1 && !strings.Contains(f.out.String(), i18n.Tf("down.skipped", "demo-missing"))) {
				t.Errorf("down output has wrong totals: %s", &f.out)
			}
		})
	}
}

func TestRexTeamDownProjectsRegisteredPanesThroughObservation(t *testing.T) {
	for _, observation := range []string{"original tab", "renamed tab", "missing block"} {
		t.Run(observation, func(t *testing.T) {
			f := newRexLaunch(t, "lead")
			f.boot(t)
			pane := f.paneOf("demo-lead")
			registration := registeredDown(t, f.team).Panes()
			if !slices.Equal(registration, []staffing.PaneRef{staffing.PaneRef(pane)}) {
				t.Fatalf("registered panes = %v, want %s", registration, pane)
			}
			switch observation {
			case "renamed tab":
				f.set(t, f.tabID(), "renamed")
			case "missing block":
				f.remove(t, pane.String())
			}
			for _, path := range []string{"members", "by name", "stopped"} {
				t.Run(path, func(t *testing.T) {
					f.useLauncher(3000)
					count, err := downRex(f, path, "", true)
					var want []staffing.PaneRef
					if observation != "missing block" {
						want = registration
					}
					var got []staffing.PaneRef
					for _, closed := range f.ClosedPanes() {
						got = append(got, staffing.PaneRef(closed.Pane))
					}
					if err != nil || count != len(want) || !slices.Equal(got, want) {
						t.Fatalf("closed %v (count %d, err %v), want %v from registration %v", got, count, err, want, registration)
					}
				})
			}
			if got := strings.TrimSpace(f.trace(t)); got != "" {
				t.Fatalf("dry down changed Rex: %s", got)
			}
		})
	}
}

func TestRexDownOnAbsentTeamDoesNothing(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	for _, member := range f.starts {
		f.remove(t, f.paneOf(member.Name.String()).String())
	}
	for _, path := range []string{"members", "by name", "stopped"} {
		if count, err := downRex(f, path, "", false); count != 0 || err != nil {
			t.Fatalf("%s = %d, %v", path, count, err)
		}
	}
	if got := strings.TrimSpace(f.trace(t)); got != "" || !strings.Contains(f.out.String(), i18n.Tf("down.absent_only", f.team)) {
		t.Fatalf("calls = %s, output = %s", got, &f.out)
	}
}

func TestRexTeamDownWaitsForReleaseBeforeClosingSelf(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		label := "released"
		if timeout {
			label = "deadline"
		}
		t.Run(label, func(t *testing.T) {
			f := newRexLaunch(t)
			f.boot(t)
			lead, builder := f.paneOf("demo-lead"), f.paneOf("demo-builder")
			worker := f.member("helper")
			if err := f.Hire(&worker, "review"); err != nil {
				t.Fatal(err)
			}
			f.set(t, "calls", "")
			helper := f.paneOf("demo-helper")
			f.set(t, "keep-block", builder.String()+"\n"+helper.String())
			f.useLauncher(350)
			start := f.now()
			pause := f.pause
			f.WithWaitClock(nil, func(d time.Duration) {
				trace := f.trace(t)
				if !strings.Contains(trace, "close "+builder.String()) || !strings.Contains(trace, "close "+helper.String()) ||
					strings.Contains(trace, "close "+lead.String()) {
					t.Fatalf("wrong close order while waiting: %s", trace)
				}
				if f.now().Equal(start) {
					f.remove(t, builder.String())
					if !timeout {
						f.remove(t, helper.String())
					}
				}
				pause(d)
			})
			count, err := f.downFromDefinition(f.starts, lead, false)
			elapsed := f.now().Sub(start)
			if timeout {
				if _, ok := errors.AsType[*launch.TeamDownTimeout](err); !ok || count != 2 || elapsed != 350*time.Millisecond {
					t.Fatalf("down = %d, %v after %s", count, err, elapsed)
				}
				if want := i18n.Tf("error.team_not_gone_self", "demo-helper", 350, f.team); err.Error() != want ||
					strings.Contains(f.trace(t), "close "+lead.String()) {
					t.Fatalf("timeout = %v, trace = %s", err, f.trace(t))
				}
			} else if count != 3 || err != nil || elapsed != 200*time.Millisecond ||
				!strings.HasSuffix(f.trace(t), "close "+lead.String()+"\n") {
				t.Fatalf("down = %d, %v after %s, trace = %s", count, err, elapsed, f.trace(t))
			}
		})
	}
}

func TestRexWorkerDownPlansAndWaitsForRelease(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		label := "released"
		if timeout {
			label = "deadline"
		}
		t.Run(label, func(t *testing.T) {
			f := newRexLaunch(t)
			f.boot(t)
			worker := f.member("helper")
			if err := f.Hire(&worker, "review"); err != nil {
				t.Fatal(err)
			}
			pane := f.paneOf(worker.Name.String())
			tab := name.Observe("worker:demo/helper")
			f.set(t, "calls", "")
			f.out.Reset()
			f.set(t, "keep-block", pane.String())
			f.useLauncher(125)
			start := f.now()
			pause := f.pause
			f.WithWaitClock(nil, func(d time.Duration) {
				if !strings.Contains(f.trace(t), "close "+pane.String()) {
					t.Fatal("wait began before the close")
				}
				if !timeout && f.now().Equal(start) {
					f.remove(t, pane.String())
				}
				pause(d)
			})
			if n, err := f.DownWorker(tab, pane, true); err != nil || n != 1 || !f.now().Equal(start) || strings.TrimSpace(f.trace(t)) != "" {
				t.Fatalf("dry down = %d, %v, calls = %s", n, err, f.trace(t))
			}
			for _, want := range []string{i18n.Tf("down.would_close_worker_self", worker.Name, pane), i18n.Tf("down.would_close_tab", worker.Name)} {
				if !strings.Contains(f.out.String(), want) {
					t.Errorf("dry down lacks %q: %s", want, &f.out)
				}
			}
			f.out.Reset()
			count, err := f.DownWorker(tab, "", false)
			for _, want := range []string{i18n.Tf("down.closing_worker", worker.Name, pane), i18n.Tf("down.closing_tab", worker.Name)} {
				if !strings.Contains(f.out.String(), want) {
					t.Errorf("down worker lacks %q: %s", want, &f.out)
				}
			}
			if timeout {
				if count != 1 || err == nil || err.Error() != i18n.Tf("error.worker_not_gone", worker.Name, 125, worker.Name) ||
					strings.Contains(f.out.String(), i18n.Tf("down.done", 1, 0)) || f.now().Sub(start) != 125*time.Millisecond {
					t.Fatalf("worker down = %d, %v, output = %s, elapsed = %s", count, err, &f.out, f.now().Sub(start))
				}
				return
			}
			if count != 1 || err != nil || f.now().Sub(start) != 125*time.Millisecond {
				t.Fatalf("worker down = %d, %v, elapsed = %s", count, err, f.now().Sub(start))
			}
			if labels, err := f.driver.PaneLabels(); err != nil || slices.Contains(labels, worker.Name.String()) {
				t.Fatalf("worker name still visible after release: labels=%v err=%v", labels, err)
			}
		})
	}
}

func TestRexWorkerDownKeepsAnotherPaneInTheWindow(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	worker := f.member("helper")
	if err := f.Hire(&worker, "review"); err != nil {
		t.Fatal(err)
	}
	workerPane := f.paneOf(worker.Name.String())
	neighbor := f.member("neighbor")
	neighborPane, err := f.driver.SplitMember(workerPane, "right", &neighbor)
	if err != nil {
		t.Fatal(err)
	}
	f.out.Reset()
	f.set(t, "calls", "")
	tab := name.Observe("worker:demo/helper")
	if count, err := f.DownWorker(tab, "", true); count != 1 || err != nil {
		t.Fatalf("dry worker down = %d, %v", count, err)
	}
	if strings.Contains(f.out.String(), i18n.Tf("down.would_close_tab", worker.Name)) {
		t.Fatalf("dry run would close the shared window: %s", &f.out)
	}
	if count, err := f.DownWorker(tab, workerPane, false); count != 1 || err != nil {
		t.Fatalf("worker down = %d, %v", count, err)
	}
	if got := strings.TrimSpace(f.trace(t)); got != "close "+workerPane.String() {
		t.Fatalf("trace = %s (neighbor %s)", got, neighborPane)
	}
	if _, err := f.driver.Lookup(neighbor.Name); err != nil {
		t.Fatalf("neighbor did not survive: %v", err)
	}
	if _, err := f.DownWorker(name.Observe("worker:other/helper"), "", false); err == nil {
		t.Fatal("accepted another team's worker")
	}
}

func TestRexTeamDownKeepsWorkerCallerUntilLast(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	worker := f.member("helper")
	if err := f.Hire(&worker, "review"); err != nil {
		t.Fatal(err)
	}
	pane := f.paneOf(worker.Name.String())
	f.set(t, "calls", "")
	f.out.Reset()
	if count, err := f.downFromDefinition(f.starts, pane, false); count != 3 || err != nil {
		t.Fatalf("down = %d, %v", count, err)
	}
	if !strings.HasSuffix(f.trace(t), "close "+pane.String()+"\n") ||
		!strings.Contains(f.out.String(), i18n.Tf("down.closing_worker_self", worker.Name, pane)) {
		t.Fatalf("worker caller was not closed last: %s\n%s", f.trace(t), &f.out)
	}
}

func TestRexDownReportsReadFailureInsteadOfAssumingRelease(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	lead, builder := f.paneOf("demo-lead"), f.paneOf("demo-builder")
	start := f.now()
	f.set(t, "keep-block", builder.String())
	f.WithWaitClock(nil, func(d time.Duration) {
		f.set(t, "fail-view", "yes")
		f.WithWaitClock(func() time.Time { return start.Add(d) }, func(time.Duration) {
			t.Fatal("retried after a Rex read failed")
		})
	})
	count, err := f.downFromDefinition(f.starts, lead, false)
	if count != 1 || err == nil || strings.Contains(f.trace(t), "close "+lead.String()) {
		t.Fatalf("down = %d, %v, trace = %s", count, err, f.trace(t))
	}
	if _, timeout := errors.AsType[*launch.TeamDownTimeout](err); timeout {
		t.Fatalf("read failure was reported as release timeout: %v", err)
	}
}

func TestRexDownDryReportsStandaloneMemberAndWorker(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	lead := f.paneOf("demo-lead")
	worker := f.member("helper")
	if err := f.Hire(&worker, "review"); err != nil {
		t.Fatal(err)
	}
	helper := f.paneOf(worker.Name.String())
	f.set(t, "calls", "")
	f.out.Reset()
	if count, err := f.downFromDefinition(f.starts[:1], "", true); count != 3 || err != nil || strings.TrimSpace(f.trace(t)) != "" {
		t.Fatalf("down = %d, %v, trace = %s", count, err, f.trace(t))
	}
	for _, want := range []string{i18n.Tf("down.would_close", "demo-lead", lead), i18n.Tf("down.would_close_worker", worker.Name, helper)} {
		if !strings.Contains(f.out.String(), want) {
			t.Errorf("dry output lacks %q: %s", want, &f.out)
		}
	}
}

func TestRexDownTimeoutWithoutCallerNamesEveryRemainingPane(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	f.set(t, "keep-block", "*")
	f.useLauncher(250)
	start := f.now()
	count, err := f.downWithOrder(launch.DownReportOrder{
		Members: []name.Seen{f.starts[0].Name.Observation(), f.starts[1].Name.Observation()}, RosterFirst: true,
	}, "", false)
	if _, ok := errors.AsType[*launch.TeamDownTimeout](err); !ok || count != 2 || f.now().Sub(start) != 250*time.Millisecond {
		t.Fatalf("down = %d, %v, elapsed = %s", count, err, f.now().Sub(start))
	}
	if want := i18n.Tf("error.team_not_gone", "demo-lead, demo-builder", 250, f.team); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}
