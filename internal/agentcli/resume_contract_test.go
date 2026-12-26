package agentcli

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

const (
	contractBin     = "/fixture/bin/hergy"
	contractState   = "/fixture/state/hergy"
	contractUUID    = "11111111-2222-4333-8444-555555555555"
	contractSession = "ses_fixture-42"
	pendingUUID     = "00000000-0000-4000-8000-000000000000"
)

func TestReportedSessionContract(t *testing.T) {
	for _, tt := range []struct {
		name, kind string
		command    []string
		want       string
	}{
		{"claude", "claude", []string{"/fixture/bin/claude", "--resume", contractUUID, "--model", "fixture"}, contractUUID},
		{"codex", "codex", []string{"codex", "resume", contractUUID}, contractUUID},
		{"agy", "agy", []string{"agy", "--conversation", contractUUID}, contractUUID},
		{"opencode wrapper", "opencode", []string{contractBin, "__rex-opencode", contractState, "attempt", contractSession}, contractSession},
		{"opencode native", "opencode", []string{"opencode", "--session", contractSession}, contractSession},
		{"opencode native UUID", "opencode", []string{"opencode", "--session", contractUUID}, contractUUID},
		{"opencode wrapper UUID", "opencode", []string{contractBin, "__rex-opencode", contractState, "attempt", contractUUID}, ""},
		{"opencode wrapper extra argument", "opencode", []string{contractBin, "__rex-opencode", contractState, "attempt", contractSession, "extra"}, ""},
		{"opencode wrapper wrong executable", "opencode", []string{"other", "__rex-opencode", contractState, "attempt", contractSession}, ""},
		{"claude wrong option", "claude", []string{"claude", "--session", contractUUID}, ""},
		{"codex wrapper", "codex", []string{contractBin, "__rex-codex", contractState, "attempt", "resume", contractUUID}, ""},
		{"agy non-UUID", "agy", []string{"agy", "--conversation", contractSession}, ""},
		{"short argv", "claude", []string{"claude", "--resume"}, ""},
		{"unregistered", "other", []string{"other", "--resume", contractUUID}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Lookup(agentkind.FromProfile(tt.kind)).ReportedSession(tt.command); got != tt.want {
				t.Fatalf("ReportedSession = %q, want %q", got, tt.want)
			}
		})
	}
}

// Exact literal rules make a change to any restored argv word observable in
// both checks. Neither check needs to prepare a launch or read a Rex server.
func TestRexResumeCommandContract(t *testing.T) {
	here := Here{Bin: contractBin, StateDir: contractState}
	for _, tt := range []struct {
		kind, session      string
		args, launch       []string
		restored, forecast []string
	}{
		{
			kind: "claude", session: contractUUID, args: []string{"--model", "fixture"},
			launch:   []string{"/fixture/bin/claude", "--resume", pendingUUID, "--model", "fixture"},
			restored: []string{"claude", "--resume", contractUUID, "--model", "fixture"},
			forecast: []string{"claude", "--resume", pendingUUID, "--model", "fixture"},
		},
		{
			kind: "codex", args: []string{"--model", "fixture"},
			launch:   []string{contractBin, "__rex-codex", contractState, "attempt", "resume", contractUUID, "--model", "fixture"},
			restored: []string{"codex", "resume", contractUUID, "--model", "fixture"},
			forecast: []string{"codex", "resume", pendingUUID, "--model", "fixture"},
		},
		{
			kind: "agy", session: contractUUID, args: []string{"--mode", "fixture"},
			launch:   []string{contractBin, "__rex-agy", contractState, "attempt", "--mode", "fixture"},
			restored: []string{"agy", "--conversation", contractUUID, "--mode", "fixture"},
			forecast: []string{"agy", "--conversation", pendingUUID, "--add-dir", contractState + "/rex-agy/62a2fed3d6e08c44835fce71f02210b1ddabfb066e39edf1e6c261988f824dd3/workspace", "--mode", "fixture"},
		},
		{
			kind: "opencode", session: contractSession, args: []string{"--standalone", "--model", "fixture"},
			launch:   []string{contractBin, "__rex-opencode", contractState, "attempt", "--standalone", "--model", "fixture"},
			restored: []string{contractBin, "__rex-opencode", contractState, "attempt", contractSession},
			forecast: []string{contractBin, "__rex-opencode", contractState, "pending", "ses_pending"},
		},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			driver := Lookup(agentkind.FromProfile(tt.kind))
			if got := driver.rexResumeCommand(tt.launch, tt.session); !slices.Equal(got, tt.restored) {
				t.Errorf("restored argv = %q, want %q", got, tt.restored)
			}
			if got := driver.CheckRexResume(exactResumeRule(tt.restored), tt.launch, "/fixture/project", tt.session); !reflect.DeepEqual(got, rexrules.Mismatch{}) {
				t.Errorf("CheckRexResume = %+v, want match", got)
			}
			member := LaunchInput{Kind: agentkind.FromProfile(tt.kind), Cwd: "/fixture/project", Args: tt.args}
			want := exactResumeRule(tt.forecast)
			if got, managed := driver.ForecastRexResume(here, member, want, want); !reflect.DeepEqual(got, rexrules.Mismatch{}) || !managed {
				t.Errorf("ForecastRexResume = %+v, managed=%t, want match and managed", got, managed)
			}
			noRule := rexrules.Mismatch{Reason: rexrules.NoRule}
			if got, managed := driver.ForecastRexResume(here, member, nil, want); !reflect.DeepEqual(got, noRule) || !managed {
				t.Errorf("ForecastRexResume with missing effective rule = %+v, managed=%t", got, managed)
			}
			if got := driver.CheckRexResume(want, []string{"wrong-program"}, member.Cwd, tt.session); !reflect.DeepEqual(got, noRule) {
				t.Errorf("CheckRexResume with incompatible argv = %+v, want %+v", got, noRule)
			}
		})
	}
}

func exactResumeRule(argv []string) []rexrules.Rule {
	words := make([]rexrules.Word, len(argv))
	for i, arg := range argv {
		words[i] = rexrules.Literal(arg)
	}
	return []rexrules.Rule{{Command: words}}
}

func TestRexResumeRulesContract(t *testing.T) {
	here := Here{Bin: contractBin, StateDir: contractState}
	byKind := make(map[string]rexrules.Rule)
	for _, entry := range drivers {
		t.Run(entry.name, func(t *testing.T) {
			driver := entry.Driver
			resume, supported := driver.RexResume()
			if driver.noRexResume {
				if supported || resume.LaunchArgv != nil || resume.RestoreArgv != nil ||
					resume.ReportedSession != nil || resume.SelectProcess != nil {
					t.Fatal("driver opts out of Rex resume but supplies Rex resume callbacks")
				}
				return
			}
			if !supported {
				t.Fatal("driver must implement Rex resume or set noRexResume")
			}
			if resume.LaunchArgv == nil || resume.RestoreArgv == nil ||
				resume.ReportedSession == nil || resume.SelectProcess == nil {
				t.Fatal("driver has an incomplete Rex resume implementation")
			}
			rule := resume.Rule(here)
			if rule.Name == "" {
				t.Fatal("Rex resume rule must have a name")
			}
			byKind[entry.name] = rule
			member := LaunchInput{Kind: agentkind.FromProfile(entry.name), Cwd: "/fixture/project"}
			own := []rexrules.Rule{rule}
			if got, managed := driver.ForecastRexResume(here, member, own, own); !got.Fits() || !managed {
				t.Errorf("driver's own Rex rule does not cover its forecast: %+v, managed=%t", got, managed)
			}
		})
	}
	if t.Failed() {
		return
	}
	var want []rexrules.Rule
	for _, kind := range slices.Sorted(maps.Keys(byKind)) {
		want = append(want, byKind[kind])
	}
	if got := RexResumeRules(here); !reflect.DeepEqual(got, want) {
		t.Errorf("RexResumeRules = %+v, want registered rules in kind name order: %+v", got, want)
	}
}
