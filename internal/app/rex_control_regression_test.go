package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexTellFromAnAgentOrTheHuman(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	attempt, ok := teamState(t, "demo").RexAttempt("demo-a")
	if !ok || attempt.BlockID == "" {
		t.Fatal("missing sender's block")
	}
	in := TellInput{MemberInput: MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "b"}, Body: "Read the outline."}
	shown := filepath.Join(root, "last-prompt.json")
	for i, tc := range []struct{ block, prefix string }{{attempt.BlockID, "From demo-a:"}, {"", "From the human:"}} {
		t.Setenv("REX_BLOCK", tc.block)
		at := activityNow.Add(time.Duration(i) * time.Second)
		in.Now = func() time.Time { return at }
		if _, err := Tell(t.Context(), in); err != nil {
			t.Fatal(err)
		}
		var sent struct {
			Block string `json:"Block"`
			Text  string `json:"Text"`
		}
		if err := json.Unmarshal([]byte(readFile(t, shown)), &sent); err != nil {
			t.Fatal(err)
		}
		if got := sent.Text; got != tc.prefix+" "+in.Body {
			t.Fatalf("prompt = %q, want %s %s", got, tc.prefix, in.Body)
		}
	}
	t.Setenv("REX_BLOCK", attempt.BlockID)
	before := readFile(t, shown)
	in.Member = "human"
	in.Now = func() time.Time { return activityNow.Add(2 * time.Second) }
	in.Body = "Ready for review."
	if _, err := Tell(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	tells, err := turnfile.TakeTells(turnfile.TellDir(filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy"), "demo"))
	if err != nil || len(tells) != 3 || tells[2].To != "human" || tells[0].From != "a" || tells[1].From != "" || tells[2].From != "a" {
		t.Fatalf("recorded tells = %+v, %v", tells, err)
	}
	if got := readFile(t, shown); got != before {
		t.Fatalf("tell to the human changed a member pane: %q", got)
	}
	t.Setenv("REX_BLOCK", "")
	if _, err := Tell(t.Context(), in); err == nil {
		t.Fatal("tell to the human from outside a member pane succeeded")
	}
}

func TestRexExplicitTellSenderWinsAndAnEmptyBodyDoesNotSend(t *testing.T) {
	fixture := newFixture(t)
	receiptTeam(t, fixture)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	t.Setenv("REX_BLOCK", testDemoRexBlockID(t, "demo-a"))
	in := TellInput{
		MemberInput: MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "a"},
		From:        "b", Now: fixedOpsTime,
	}
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	if _, err := Tell(t.Context(), in); err == nil || err.Error() != i18n.T("error.tell_needs_body") || readFile(t, trace) != before {
		t.Fatalf("empty member tell = %v", err)
	}
	in.Body = "Review this."
	out, err := Tell(t.Context(), in)
	if err != nil || out.From.String() != "demo-b" || out.To.String() != "demo-a" {
		t.Fatalf("explicit sender = %+v, %v", out, err)
	}
	var sent struct {
		Text string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil || sent.Text != "From demo-b: Review this." {
		t.Fatalf("sent prompt = %+v, %v", sent, err)
	}
	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
	notes, err := turnfile.TakeTells(turnfile.TellDir(dir, "demo"))
	if err != nil || len(notes) != 1 || notes[0].From != "b" || notes[0].OriginPane != "" {
		t.Fatalf("explicit sender note = %+v, %v", notes, err)
	}
}

func TestRexNudgeAndStopRespectMemberState(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	attempt, ok := teamState(t, "demo").RexAttempt("demo-a")
	if !ok {
		t.Fatal("missing sender")
	}
	t.Setenv("REX_BLOCK", attempt.BlockID)
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "b", Timeout: 2000}
	trace := filepath.Join(root, "calls")
	prompt := filepath.Join(root, "last-prompt.json")
	original := readFile(t, trace)
	in.Dry = true
	if err := Nudge(t.Context(), in, "Check the sample."); err != nil || readFile(t, trace) != original {
		t.Fatalf("dry nudge changed trace: %v", err)
	}
	in.Dry = false
	if err := Nudge(t.Context(), in, "Check the sample."); err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Text string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, prompt)), &sent); err != nil || sent.Text != "From demo-a: Check the sample." {
		t.Fatalf("nudge prompt = %+v, %v", sent, err)
	}
	if err := Nudge(t.Context(), in, ""); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, prompt)), &sent); err != nil || sent.Text != "From demo-a: Please carry on." {
		t.Fatalf("default nudge prompt = %+v, %v", sent, err)
	}
	status := filepath.Join(root, "status")
	writeFile(t, status, "done\n")
	if err := Nudge(t.Context(), in, "Continue with the review."); err != nil {
		t.Fatalf("nudge of a done member failed: %v", err)
	}
	if got := readFile(t, prompt); !strings.Contains(got, "Continue with the review.") {
		t.Fatalf("done nudge was not delivered: %q", got)
	}

	before := readFile(t, trace)
	writeFile(t, status, "working\n")
	if err := Nudge(t.Context(), in, "Do not deliver this."); err == nil || readFile(t, trace) != before {
		t.Fatalf("working member nudge = %v", err)
	}
	in.Member = "a"
	if _, err := StopMember(t.Context(), in); err == nil || readFile(t, trace) != before {
		t.Fatalf("self stop = %v", err)
	}
	in.Member = "b"
	stopped, err := StopMember(t.Context(), in)
	if err != nil || stopped.Next == "" {
		t.Fatalf("working member stop = %+v, %v", stopped, err)
	}
	if idle, err := StopMember(t.Context(), in); err != nil || idle.Next != "" {
		t.Fatalf("idle stop = %+v, %v", idle, err)
	}
	if got := strings.TrimPrefix(readFile(t, trace), before); got != "interrupt "+testDemoRexBlockID(t, "demo-b")+"\n" {
		t.Fatalf("working then idle stop sent %q", got)
	}
}

func TestRexTellNamesBadPartiesAndResolvesTheHiredWorker(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "helper", Timeout: 2000, Now: fixedOpsTime}
	hi := HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Inspect the outline."}
	if _, err := Hire(t.Context(), hi); err != nil {
		t.Fatal(err)
	}
	tell := TellInput{MemberInput: in, Body: "Review the outline.", Now: fixedOpsTime}
	tell.From = "outsider"
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	if _, err := Tell(t.Context(), tell); err == nil || err.Error() != i18n.Tf("error.tell_from_unknown", "outsider") ||
		readFile(t, trace) != before {
		t.Fatalf("tell from outside the team = %v", err)
	}
	tell.From, tell.Member = "a", "nonmember"
	if _, err := Tell(t.Context(), tell); err == nil || err.Error() != i18n.Tf("error.tell_target_unknown", "nonmember") ||
		readFile(t, trace) != before {
		t.Fatalf("tell to unknown member = %v", err)
	}
	tell.Member = "helper"
	out, err := Tell(t.Context(), tell)
	if err != nil || out.To.String() != "demo-helper" || out.From.String() != "demo-a" {
		t.Fatalf("tell to hired worker = %+v, %v", out, err)
	}
	var sent struct {
		Block string `json:"Block"`
		Text  string `json:"Text"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(root, "last-prompt.json"))), &sent); err != nil {
		t.Fatal(err)
	}
	worker, ok := teamState(t, "demo").RexAttempt("demo-helper")
	if !ok || sent.Block != worker.BlockID || sent.Text != "From demo-a: Review the outline." {
		t.Fatalf("tell targeted %q with %q", sent.Block, sent.Text)
	}
	t.Setenv("REX_BLOCK", worker.BlockID)
	tell.From, tell.Member = "", "a"
	out, err = Tell(t.Context(), tell)
	if err != nil || out.From.String() != "demo-helper" || out.To.String() != "demo-a" {
		t.Fatalf("tell from hired worker = %+v, %v", out, err)
	}
	tell.Member = "human"
	out, err = Tell(t.Context(), tell)
	if err != nil || out.From.String() != "demo-helper" || !out.Human {
		t.Fatalf("tell from hired worker to the human = %+v, %v", out, err)
	}

}

func TestRexHireDryUsesRegistrationButLiveHireNeedsATeam(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	seedRunningTeam(t, f.proj, "alias", "demo")
	dry := mustRun(t, "hire", "helper", "--purpose", "research", "--task", "review", "--dry", "--json")
	var plan struct {
		Team string `json:"Team"`
	}
	if err := json.Unmarshal([]byte(dry), &plan); err != nil || plan.Team != "alias" {
		t.Fatalf("dry hire alias = %q, %v", plan.Team, err)
	}
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	_, stderr, code := run("hire", "helper", "--purpose", "research", "--task", "review", "--team", "alias")
	if code == 0 || !strings.Contains(stderr, "alias") || calls(t, filepath.Join(root, "calls")) != "" {
		t.Fatalf("live hire of stopped team = %d, %s", code, stderr)
	}
}

func TestRexReceiptRecoveryPreservesTheProjectFromDir(t *testing.T) {
	for _, command := range []string{"hire", "reprompt"} {
		t.Run(command, func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			startRexTestTeam(t, serveEnv(t), "demo")
			t.Setenv("REX_BLOCK", teststate.LaunchCaller)
			caller := t.TempDir()
			alias := filepath.Join(caller, "project")
			if err := os.Symlink(f.proj, alias); err != nil {
				t.Fatal(err)
			}
			t.Chdir(caller)
			args := []string{command, "--team", "demo", "-C", "project"}
			target, want := "demo-b", "hergy reprompt demo-b --team demo -C '"+f.proj+"'"
			if command == "hire" {
				args = append(args, "helper", "--from", "a", "--purpose", "research", "--task", "Read the sample.")
				target, want = "demo-helper", "hergy hire helper --team demo -C '"+f.proj+"'"
			} else {
				args = append(args, "b")
			}
			writeFile(t, filepath.Join(root, "no-receipt-"+target), "")
			if _, stderr, code := run(args...); code != 1 || !strings.Contains(stderr, want) {
				t.Fatalf("%s recovery did not name the project: %d %s", command, code, stderr)
			}
		})
	}
}

func TestRexMemberOperationsCancelThroughTheirSharedContext(t *testing.T) {
	for _, command := range []string{"hire", "refresh", "reprompt"} {
		t.Run(command, func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			log, err := launchlog.Open()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			cancelled := false
			in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "a", Now: fixedOpsTime, Timeout: 2000,
				Observe: func(e Event) {
					if command == "reprompt" && e.Plan != nil || e.Progress != nil && e.Progress.Waiting != nil {
						cancel()
					}
					cancelled = cancelled || e.Cancelled
				}}
			switch command {
			case "hire":
				writeFile(t, filepath.Join(root, "start-status.demo-helper"), teststate.LaunchStatus("blocked"))
				_, err = Hire(ctx, HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read the outline."})
			case "refresh":
				writeFile(t, filepath.Join(root, "start-status.demo-a"), teststate.LaunchStatus("blocked"))
				_, err = Refresh(ctx, in)
			case "reprompt":
				_, err = Reprompt(ctx, in)
			}
			if !errors.Is(err, context.Canceled) || !cancelled {
				t.Fatalf("%s cancellation: %t, %v", command, cancelled, err)
			}
			if history, err := log.Read(); err != nil || len(history) != 1 || history[0].Command != launchlog.CommandUp {
				t.Fatalf("%s cancellation wrote launch history: %+v, %v", command, history, err)
			}
		})
	}
}

func TestRexHireSavesTheWorkerBeforeReportingSuccess(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo")
	point := store.Path(state.Name())
	var warnings []string
	in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Now: fixedOpsTime, Timeout: 2000, Observe: func(e Event) {
		if strings.Contains(e.Text, "hired: demo-helper") {
			if err := os.Rename(point, point+".backup"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(point, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if e.Warning != "" {
			warnings = append(warnings, e.Warning)
		}
	}}
	_, err = Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read the outline."})
	if err != nil || len(warnings) != 0 ||
		!strings.Contains(readFile(t, filepath.Join(root, "last-prompt.json")), "Read the outline.") {
		t.Fatalf("hire and state warnings = %v, %q", err, warnings)
	}
	var saved staffingfile.LegacyRegistration
	if err := json.Unmarshal([]byte(readFile(t, point+".backup")), &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Workers) != 1 || saved.Workers[0].Name != "demo-helper" || saved.RexAttempts["demo-helper"].BlockID == "" {
		t.Fatalf("success was reported before registration: %+v, %+v", saved.Workers, saved.RexAttempts["demo-helper"])
	}
}

func TestRexUnconfirmedRefreshAndHireDoNotRecordReceipts(t *testing.T) {
	for _, task := range []struct{ command, target string }{{"hire", "demo-helper"}, {"refresh", "demo-a"}} {
		t.Run(task.command, func(t *testing.T) {
			f := newFixture(t)
			receiptTeam(t, f)
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			before := teamState(t, "demo")
			writeFile(t, filepath.Join(root, "no-receipt-"+task.target), "")
			in := MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "a", Now: fixedOpsTime, Timeout: 2000}
			var err error
			if task.command == "hire" {
				_, err = Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Read the sample."})
			} else {
				_, err = Refresh(t.Context(), in)
			}
			if !launcher.IsUndelivered(err) {
				t.Fatalf("unconfirmed %s = %v", task.command, err)
			}
			after := teamState(t, "demo")
			if after.ReceiptsByName()["demo-a"].Command != launchlog.CommandUp || len(after.Members()) != len(before.Members()) {
				t.Fatalf("unconfirmed %s changed the member receipt", task.command)
			}
			log, err := launchlog.Open()
			if err != nil {
				t.Fatal(err)
			}
			if history, err := log.Read(); err != nil || len(history) != 1 || history[0].Command != launchlog.CommandUp {
				t.Fatalf("unconfirmed %s wrote history: %+v, %v", task.command, history, err)
			}
		})
	}
}

func TestRexTeamCommandsResolveWithoutLaunchHistory(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	teststate.RexLaunch(t)
	startRexTestTeam(t, serveEnv(t), "alpha")
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(log.Dir()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BLOCK", teststate.LaunchCaller)
	for _, argv := range [][]string{
		{"status", "alpha"},
		{"tell", "a", "Hello.", "--team", "alpha"},
		{"stop", "a", "--team", "alpha"},
		{"focus", "a", "--team", "alpha"},
		{"nudge", "a", "Continue.", "--team", "alpha"},
		{"down", "alpha"},
	} {
		mustRun(t, argv...)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	alpha, err := name.ParseInstanceName("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists, err := store.Read(alpha); err != nil || exists {
		t.Fatalf("down did not release alias without history: exists=%t, %v", exists, err)
	}
}
