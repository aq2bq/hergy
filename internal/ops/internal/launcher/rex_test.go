package launcher

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/ops/teststate"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
)

const launchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ef"

type rexLaunch struct {
	*Launcher
	team    name.TeamName
	project place.Project
	root    string
	events  []Event
	out     bytes.Buffer
	log     sessionlog.Log
}

func newRexLaunch(t *testing.T) *rexLaunch {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("REX_BIN_DIR", root)
	t.Setenv("REX_SERVER", "unix://"+filepath.Join(root, "unused.sock"))
	t.Setenv("REX_BLOCK", "")
	t.Setenv("LAUNCH_REX_FIXTURE", root)
	if err := os.WriteFile(filepath.Join(root, "rex"), []byte(rexLaunchScript), 0o755); err != nil {
		t.Fatal(err)
	}

	teststate.RexSocket(t, func(request teststate.RexRequest) string {
		if request.Method == "session.attach_all" {
			return `{"sessions":[{"session_id":"` + launchSession + `","label":"launch-fixture"}]}`
		}
		args := request.Args()
		if len(args) == 0 {
			return ""
		}
		out, err := exec.Command(filepath.Join(root, "rex"), append([]string{"--autostart=false", "--color=never"}, args...)...).Output()
		if err != nil {
			return ""
		}
		return request.Result(out)
	})

	team, _ := name.NewTeamName("demo")
	project, err := place.NewProject(root)
	if err != nil {
		t.Fatal(err)
	}
	start, err := host.InSession(t.Context(), launchSession)
	if err != nil {
		t.Fatal(err)
	}
	store, err := runningstate.Open()
	if err != nil {
		t.Fatal(err)
	}
	f := &rexLaunch{team: team, root: root, project: project, log: sessionlog.At(filepath.Join(root, "history"))}
	f.set(t, "calls", "")
	members := []definition.Start{f.member("lead"), f.member("builder")}
	f.Launcher = OnBoot(members, team.Observation(), project, start, 3000, &f.out)
	f.Observe(func(e Event) { f.events = append(f.events, e) })
	now := time.Unix(10, 0)
	f.WithWaitClock(func() time.Time { return now }, func(wait time.Duration) { now = now.Add(wait) })
	definitionName, _ := name.ParseDefinitionName("demo")
	run := sessionlog.Run{Team: team, Project: project}
	f.WithSessions(&sessionlog.Recorder{
		Log: f.log, Run: func() sessionlog.Run { return run }, Now: f.now,
		Report: func(err error) { t.Error(err) },
	})
	f.BeforeBoot(func(id, label string) (*host.Rex, error) {
		facts := runningstate.Launch{Definition: definitionName, Project: project, TeamYAML: project,
			Workspace: runningstate.Workspace{ID: id, Label: label}}
		bound, generation, err := start.Begin(store, team, facts, runningstate.Generation{})
		run.Generation = generation
		return bound, err
	})
	return f
}

func (f *rexLaunch) member(short string) definition.Start {
	member, _ := name.ParseMemberName(short)
	agent, _ := f.team.Member(member)
	return definition.Start{Name: agent, Short: member.Short(), Kind: "claude", Cwd: f.project.String(), Prompt: "Read the plan."}
}

func (f *rexLaunch) set(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, file), []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *rexLaunch) trace(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestRexTeamLaunchHireRefreshAndDown(t *testing.T) {
	f := newRexLaunch(t)
	f.WithWatcher([]string{"watcher-probe"})
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	if !f.CreatedTeamTab() || f.WorkspaceID() != launchSession || f.WorkspaceLabel() != "launch-fixture" {
		t.Fatalf("launch placement = %+v", f.events)
	}
	if !slices.Equal(f.started, []string{"demo-lead", "demo-builder"}) {
		t.Fatalf("confirmed members = %v", f.started)
	}
	lead := &f.starts[0]
	old := f.paneOf(lead.Name.String())
	if err := f.Focus(lead); err != nil {
		t.Fatal(err)
	}
	if err := f.Nudge(lead, "Continue."); err != nil {
		t.Fatal(err)
	}
	f.set(t, "status", "working")
	if err := f.Reprompt(f.starts); err == nil {
		t.Fatal("reprompt accepted a working member")
	}
	if stopped, err := f.Stop(lead, ""); err != nil || !stopped {
		t.Fatalf("stop = %v, %v", stopped, err)
	}
	if err := f.Reprompt(f.starts); err != nil {
		t.Fatal(err)
	}
	if err := f.Refresh(f.starts[:1], ""); err != nil {
		t.Fatal(err)
	}
	fresh := f.paneOf(lead.Name.String())
	if fresh == "" || fresh == old {
		t.Fatalf("refresh did not replace pane %s: %s", old, fresh)
	}
	if _, err := os.Stat(filepath.Join(f.root, old.String())); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old pane survived refresh: %v", err)
	}

	worker := f.member("helper")
	worker.From, _ = name.ParseMemberName("lead")
	worker.Purpose = "review"
	workerLauncher := On(f.starts, f.team.Observation(), f.project, f.driver, 3000, &f.out).WithSessions(f.sessions)
	if err := workerLauncher.Hire(&worker, "Read the plan."); err != nil {
		t.Fatal(err)
	}
	label := observedname.Observe("worker:demo/helper")
	if count, err := workerLauncher.DownWorker(label, "", false); err != nil || count != 1 {
		t.Fatalf("worker down = %d, %v", count, err)
	}

	if count, err := f.Down(f.starts, fresh, true); err != nil || count != 3 {
		t.Fatalf("dry down = %d, %v", count, err)
	}
	if count, err := f.Down(f.starts, fresh, false); err != nil || count != 3 {
		t.Fatalf("down = %d, %v, output = %s", count, err, &f.out)
	}
	calls := strings.FieldsFunc(f.trace(t), func(r rune) bool { return r == '\n' })
	if last := calls[len(calls)-1]; last != "close "+fresh.String() {
		t.Fatalf("the caller pane was not closed last: %v", calls)
	}
	records, err := f.log.Read(f.team)
	if err != nil || !slices.ContainsFunc(records, func(r sessionlog.Record) bool {
		return r.Phase == sessionlog.Closing && r.Pane == fresh
	}) {
		t.Fatalf("replacement's close not recorded: %v, %v", records, err)
	}
}

func TestRexStartupDoesNotSendUntilTheMemberIsReady(t *testing.T) {
	f := newRexLaunch(t)
	f.starts = f.starts[:1]
	f.set(t, "status", "blocked")
	var waits []time.Duration
	f.WithWaitClock(nil, func(duration time.Duration) {
		waits = append(waits, duration)
		if strings.Contains(f.trace(t), "prompt") {
			t.Fatal("bootstrap sent before startup settled")
		}
		f.set(t, "status", "idle")
	})
	if err := f.Boot("hergy up demo"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waits, []time.Duration{startupWatchStep, startupSettleFor}) {
		t.Fatalf("startup waits = %v", waits)
	}
	if !slices.ContainsFunc(f.events, func(e Event) bool { return e.Waiting != nil && e.Waiting.Member == "demo-lead" }) {
		t.Fatalf("startup question missing: %+v", f.events)
	}
	if !strings.Contains(f.trace(t), "prompt") {
		t.Fatal("bootstrap was not sent after startup settled")
	}
}

func TestRexBootstrapCanBeSubmittedWithoutReceipt(t *testing.T) {
	f := newRexLaunch(t)
	f.set(t, "receipt", "unconfirmed")
	err := f.Boot("hergy up demo")
	if !IsUndelivered(err) || len(f.started) != 0 {
		t.Fatalf("boot = %v, confirmed members = %v", err, f.started)
	}
	f.ReportFailure(&f.out)
	if !strings.Contains(f.out.String(), "demo-lead") {
		t.Fatalf("failure did not identify the member: %s", &f.out)
	}
}

const rexLaunchScript = `#!/bin/sh
set -eu
cd "$LAUNCH_REX_FIXTURE"
shift 2
command=$1
case "$command" in
run)
  shift
  label=; anchor=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    esac
    shift
  done
  while [ "$1" != hergy-rex ]; do shift; done
  rm -f -- "$2"
  if [ -n "$anchor" ]; then
    read -r old window < "$anchor"
  elif [ "$label" = demo-helper ]; then
    window=window:01a27827-3a5c-74e5-a45d-90b85942a5e2
  else
    window=window:01a27827-3a5c-74e5-a45d-90b85942a5e1
  fi
  seq=0; [ ! -f seq ] || read -r seq < seq
  seq=$((seq + 1)); printf '%s\n' "$seq" > seq
  block=$(printf 'block:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  printf '%s %s\n' "$label" "$window" > "$block"
  printf '{"window_id":"%s","block_ids":["%s"]}\n' "$window" "$block"
  ;;
api)
  case "$*" in
  *session.view)
    printf '{"session_id":"` + launchSession + `","label":"launch-fixture","windows":['
    comma=
    for window in window:*; do
      [ -f "$window" ] || continue
      read -r label < "$window"
      [ -n "$label" ] || continue
      printf '%s{"window_id":"%s","label":"%s","layers":[{"blocks":[' "$comma" "$window" "$label"
      comma=,
      sep=
      for block in block:*; do
        [ -f "$block" ] || continue
        read -r title owner < "$block"
        [ "$owner" = "$window" ] || continue
        printf '%s{"block_id":"%s","label":"%s"}' "$sep" "$block" "$title"
        sep=,
      done
      printf ']}]}'
    done
    printf ']}\n'
    ;;
  *session.set_window_label*)
    input=$(cat)
    window=$(printf '%s\n' "$input" | sed 's/.*"window_id":"\([^"]*\)".*/\1/')
    label=$(printf '%s\n' "$input" | sed 's/.*"label":"\([^"]*\)".*/\1/')
    printf '%s\n' "$label" > "$window"
    printf '{}\n'
    ;;
  *block.close*)
    block=$(sed 's/.*"block_id":"\([^"]*\)".*/\1/')
    printf 'close %s\n' "$block" >> calls
    read -r label window < "$block"
    rm -- "$block"
    for candidate in block:*; do
      [ -f "$candidate" ] || continue
      read -r title owner < "$candidate"
      [ "$owner" != "$window" ] || break
    done
    [ "${owner:-}" = "$window" ] || rm -- "$window"
    printf '{}\n'
    ;;
  *) printf '{}\n' ;;
  esac
  ;;
block)
  block=$6
  read -r title window < "$block"
  case "$7" in
  process) printf '{"foreground":{"pid":31,"name":"claude"}}\n' ;;
  program_status)
    state=idle; [ ! -f status ] || read -r state < status
    printf '{"records":[{"app":"claude-code","state":"%s","owner":{"pid":31,"name":"claude"}}]}\n' "$state"
    ;;
  size) if [ "$title" = demo-turns ]; then printf '{"rows":4}\n'; else printf '{"rows":24}\n'; fi ;;
  *) exit 2 ;;
  esac
  ;;
do)
  cat >/dev/null
  printf 'prompt\n' >> calls
  printf 'hergy:submitted\n'
  if [ -f receipt ]; then exit 1; fi
  printf 'hergy:received\n'
  ;;
send-key)
  printf 'idle\n' > status
  ;;
*) exit 2 ;;
esac
`
