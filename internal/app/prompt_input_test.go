package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/progress"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

func TestRexStartCancellationAfterFirstConfirmationKeepsItsResult(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := StartInstance(ctx, StartInput{
		Env: serveEnv(t), Now: fixedOpsTime,
		Request: startrequest.Request{Template: fixtureTemplateName(),
			Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.Member == "demo-lead" && e.Progress.State == progress.StartupPromptReceived {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("up after the first receipt = %v", err)
	}
	state := teamState(t, "demo")
	reg := state.Staffing().Registration()
	if reg.Startup != staffing.StartupCancelled || len(reg.Bootstrap) != 1 ||
		reg.Bootstrap[0].Agent.Member.Name != "demo-lead" || reg.Bootstrap[0].Result != staffing.ReceiptConfirmed {
		t.Fatalf("cancelled up = %s, bootstrap = %+v", reg.Startup, reg.Bootstrap)
	}
	receipts := state.ReceiptsByName()
	if len(receipts) != 1 || receipts["demo-lead"].Prompt == "" || receipts["demo-lead"].Command != launchlog.CommandUp ||
		len(reg.Received) != 1 {
		t.Fatalf("cancelled up recorded %d receipts", len(receipts))
	}
	if got := reg.Received[0].Input.TurnDestinations; !slices.Equal(got, []string{"builder", "human"}) {
		t.Fatalf("cancelled up saved destinations %v", got)
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if records, err := log.Read(); err != nil || len(records) != 0 {
		t.Fatalf("cancelled up launch history = %+v, %v", records, err)
	}
}

func TestRexApplyAfterReplacementPromptRefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refused string
		viaChat bool
		pending []string
	}{
		{name: "system/builder", refused: "demo-builder"},
		{name: "system/lead", refused: "demo-lead", pending: []string{"demo-builder"}},
		{name: "message/builder", refused: "demo-builder", viaChat: true, pending: []string{"demo-builder"}},
		{name: "message/lead", refused: "demo-lead", viaChat: true, pending: []string{"demo-lead", "demo-builder"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			profile := filepath.Join(f.proj, ".hergy", "profiles.yaml")
			extraArgs := ""
			if tc.viaChat {
				extraArgs = ", --append-system-prompt, custom"
				writeFile(t, profile, "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, initial"+extraArgs+"]\n")
			}
			startRexTestTeam(t, env, "demo")
			before := teamState(t, "demo")
			writeFile(t, profile,
				"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--model, changed"+extraArgs+"]\n")
			writeFile(t, filepath.Join(root, "fail-prompt-"+tc.refused), "")
			in := ApplyInput{Env: env, Now: fixedOpsTime, Timeout: 2000,
				Selection: staffing.ApplySelectionInput{Policy: staffing.ContinueAvailable}}
			if _, err := Apply(t.Context(), in); err == nil {
				t.Fatal("apply accepted the refused prompt")
			}

			after := teamState(t, "demo")
			previous, _ := before.Staffing().Agent(tc.refused)
			replacement, ok := after.Staffing().Agent(tc.refused)
			if !ok || replacement.Ref == previous.Ref {
				t.Fatalf("refused prompt was not reported for a replacement: %+v", replacement)
			}
			outcomes := after.Staffing().Registration().Bootstrap
			if !slices.Contains(outcomes, staffing.PromptOutcome{Agent: replacement.Ref, Result: staffing.ReceiptRefused}) {
				t.Fatalf("no refused outcome for replacement: %+v", outcomes)
			}
			in.Dry = true
			next, err := Apply(t.Context(), in)
			var pending []string
			for _, team := range next.Plan.Apply.Instances {
				for _, member := range team.Members {
					pending = append(pending, member.Name)
				}
			}
			if err != nil || !slices.Equal(pending, tc.pending) {
				t.Fatalf("next apply lists %v, want %v, err = %v", pending, tc.pending, err)
			}
			log, err := launchlog.Open()
			if err != nil {
				t.Fatal(err)
			}
			if records, err := log.Read(); err != nil || len(records) != 1 || records[0].Command != launchlog.CommandUp {
				t.Fatalf("refused apply changed launch history: %+v, %v", records, err)
			}
			retry := "hergy reprompt " + tc.refused + " --team demo"
			if got := mustRun(t, "status", "demo"); !strings.Contains(got, retry) {
				t.Fatalf("status missing %q:\n%s", retry, got)
			}
			if err := os.Remove(filepath.Join(root, "fail-prompt-"+tc.refused)); err != nil {
				t.Fatal(err)
			}
			t.Setenv("REX_BLOCK", teststate.LaunchCaller)

			mustRun(t, "reprompt", tc.refused, "--team", "demo")
			if got := mustRun(t, "status", "demo"); strings.Contains(got, retry) {
				t.Fatalf("status still suggests %q after confirmation:\n%s", retry, got)
			}
		})
	}
}

func TestRexStartRecordsEachMembersConfirmationTime(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	at := activityNow
	expected := map[string]time.Time{
		"demo-lead":    at.Add(time.Minute),
		"demo-builder": at.Add(2 * time.Minute),
	}
	_, err := StartInstance(t.Context(), StartInput{
		Env: serveEnv(t), Now: func() time.Time { return at },
		Request: startrequest.Request{Template: fixtureTemplateName(),
			Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.State == progress.PromptRequested {
				at = expected[e.Progress.Member]
			}
			if e.Progress != nil && e.Progress.State == progress.StartupPromptReceived {
				receipt := teamState(t, "demo").ReceiptsByName()[e.Progress.Member]
				if !receipt.Time.Equal(expected[e.Progress.Member]) {
					t.Errorf("%s receipt at progress = %v, want %v", e.Progress.Member, receipt.Time, expected[e.Progress.Member])
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved := teamState(t, "demo").ReceiptsByName()
	for member, want := range expected {
		if !saved[member].Time.Equal(want) {
			t.Errorf("%s receipt time = %v, want %v", member, saved[member].Time, want)
		}
	}
}

func TestRexRepromptRepairsAConfirmedPromptMissingItsBody(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo")
	path := store.Path(state.Name())
	var file staffingfile.File
	if err := json.Unmarshal([]byte(readFile(t, path)), &file); err != nil {
		t.Fatal(err)
	}
	want := state.ReceiptsByName()["demo-lead"].Prompt
	file.Members, file.Staffing.Members, file.Staffing.ReceiptTurnDestinations = nil, nil, nil
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(data))
	bootstrap := state.Staffing().Registration().Bootstrap
	if _, err := Reprompt(t.Context(), MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Now: fixedOpsTime, Timeout: 2000}); err != nil {
		t.Fatal(err)
	}
	saved := teamState(t, "demo")
	receipts := saved.ReceiptsByName()
	if len(receipts) != 1 || receipts["demo-lead"].Prompt != want || receipts["demo-lead"].Command != launchlog.CommandReprompt ||
		!slices.Equal(saved.Staffing().Registration().Bootstrap, bootstrap) {
		t.Fatalf("reprompt left receipts %+v and bootstrap %+v", receipts, saved.Staffing().Registration().Bootstrap)
	}
}

func TestRexRepromptWarnsOncePerSaveFailureKindWithoutResending(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	state := teamState(t, "demo")
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(log.Dir()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, log.Dir(), "not a directory")
	path := store.Path(state.Name())
	trace := filepath.Join(root, "calls")
	before := readFile(t, trace)
	var warnings, confirmed []string
	// Make the state unreadable after each send, then restore it before the
	// next member is read. The operation must warn and keep the send result.
	_, err = Reprompt(t.Context(), MemberInput{Env: env, Instance: opsTeam(t, "demo"), All: true, Timeout: 2000,
		Now: func() time.Time {
			if err := os.Rename(path, path+".original"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			return activityNow
		},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.State == progress.PromptResent {
				confirmed = append(confirmed, e.Progress.Member)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path+".original", path); err != nil {
					t.Fatal(err)
				}
			}
			if e.Warning != "" {
				warnings = append(warnings, e.Warning)
			}
		},
	})
	statePrefix, _, _ := strings.Cut(i18n.T("state.not_recorded"), "%v")
	logPrefix, _, _ := strings.Cut(i18n.T("launch.not_recorded"), "%v")
	if err != nil || len(confirmed) != 2 || len(warnings) != 2 ||
		!strings.HasPrefix(warnings[0], statePrefix) || !strings.HasPrefix(warnings[1], logPrefix) {
		t.Fatalf("reprompt = %v, confirmed %v, warnings %q", err, confirmed, warnings)
	}
	if sent := strings.TrimPrefix(readFile(t, trace), before); strings.Count(sent, "prompt ") != 2 {
		t.Fatalf("reprompt retried after a save failure: %s", sent)
	}
}

func TestRexRefreshWarnsWhenAnAdversePromptResultCannotBeSaved(t *testing.T) {
	for _, tc := range []struct {
		marker      string
		undelivered bool
	}{
		{"fail-prompt-demo-lead", false},
		{"no-receipt-demo-lead", true},
	} {
		t.Run(tc.marker, func(t *testing.T) {
			newFixture(t)
			mustRun(t, "new", "demo")
			root := teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			writeFile(t, filepath.Join(root, tc.marker), "")
			team := teamState(t, "demo").Name()
			store, err := staffingfile.Open()
			if err != nil {
				t.Fatal(err)
			}
			path := store.Path(team)
			var warnings []string
			var submitted, disrupted bool
			_, err = Refresh(t.Context(), MemberInput{Env: env, Instance: opsTeam(t, "demo"), Member: "lead", Timeout: 2000,
				Now: func() time.Time {
					if submitted && !disrupted {
						if err := os.Rename(path, path+".original"); err != nil {
							t.Fatal(err)
						}
						if err := os.Mkdir(path, 0700); err != nil {
							t.Fatal(err)
						}
						disrupted = true
					}
					return activityNow
				},
				Observe: func(e Event) {
					if e.Progress != nil && e.Progress.State == progress.PromptRequested {
						submitted = true
					}
					if e.Warning != "" {
						warnings = append(warnings, e.Warning)
					}
				},
			})
			prefix, _, _ := strings.Cut(i18n.T("state.not_recorded"), "%v")
			if !disrupted || err == nil || launcher.IsUndelivered(err) != tc.undelivered ||
				len(warnings) != 1 || !strings.HasPrefix(warnings[0], prefix) {
				t.Fatalf("refresh = %v, disrupted %t, warnings %q", err, disrupted, warnings)
			}
		})
	}
}

func TestRecordingWarningsKeepTheFirstCauseOfEachKind(t *testing.T) {
	initLocales(t)
	var w recordingWarnings
	firstState := errors.New("first state failure")
	firstLaunch := errors.New("first history failure")
	w.stateFailed(firstState)
	w.stateFailed(errors.New("later publish failure"))
	w.launchFailed(firstLaunch)
	w.launchFailed(errors.New("later history failure"))
	var got []string
	w.emit(func(e Event) { got = append(got, e.Warning) })
	want := []string{i18n.Tf("state.not_recorded", firstState), i18n.Tf("launch.not_recorded", firstLaunch)}
	if !slices.Equal(got, want) {
		t.Fatalf("warnings = %q, want %q", got, want)
	}
}

func TestRexRepromptKeepsTheEarlierConfirmationAfterARefusal(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	before := teamState(t, "demo").ReceiptsByName()
	agreement := filepath.Join(f.proj, ".hergy", "teams", "demo", "agreement.md")
	writeFile(t, agreement, readFile(t, agreement)+"\n- Read the revised outline.\n")
	writeFile(t, filepath.Join(root, "fail-prompt-demo-builder"), "")
	_, err := Reprompt(t.Context(), MemberInput{Env: env, Instance: opsTeam(t, "demo"), All: true, Now: fixedOpsTime, Timeout: 2000})
	if err == nil || launcher.IsUndelivered(err) {
		t.Fatalf("reprompt after refusal = %v", err)
	}
	saved := teamState(t, "demo").ReceiptsByName()
	if lead := saved["demo-lead"]; lead.Command != launchlog.CommandReprompt ||
		!strings.Contains(lead.Prompt, "Read the revised outline.") || saved["demo-builder"].Prompt != before["demo-builder"].Prompt {
		t.Fatalf("reprompt with a later refusal saved %+v", saved)
	}
}

func TestRexStartWarnsOnceWhenPromptSaveAndPublishBothFail(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	path := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy", "teams", "demo.json")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var warnings []string
	var builderResult, disrupted bool
	_, err := StartInstance(ctx, StartInput{Env: serveEnv(t), Request: startrequest.Request{Template: fixtureTemplateName(),
		Destination: place.ExistingRexSession(teststate.LaunchSession), Timeout: 2000},
		Now: func() time.Time {
			if builderResult && !disrupted {
				if err := os.Rename(path, path+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				disrupted = true
			}
			return activityNow
		},
		Observe: func(e Event) {
			if e.Progress != nil && e.Progress.Member == "demo-builder" {
				switch e.Progress.State {
				case progress.PromptRequested:
					builderResult = true
				case progress.StartupPromptReceived:
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
					writeFile(t, path, "invalid JSON")
					cancel()
				default:
					// Other progress messages do not affect the simulated write failure.
				}
			}
			if e.Warning != "" {
				warnings = append(warnings, e.Warning)
			}
		},
	})
	prefix, _, _ := strings.Cut(i18n.T("state.not_recorded"), "%v")
	if !disrupted || !errors.Is(err, context.Canceled) || len(warnings) != 1 ||
		!strings.HasPrefix(warnings[0], prefix) || !strings.Contains(warnings[0], "is a directory") {
		t.Fatalf("cancelled up with two failed saves = %v, disrupted %t, warnings %q", err, disrupted, warnings)
	}
	if got := readFile(t, path); got != "invalid JSON" {
		t.Fatalf("failed publish unexpectedly changed the test state: %q", got)
	}
}
