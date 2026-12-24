package ops

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

func TestRexResumeWarningReasons(t *testing.T) {
	const flag = "--custom"
	for _, tc := range []struct {
		name    string
		state   rexrules.InstallState
		invalid bool
		check   rexrules.Mismatch
		managed bool
		server  rexrules.Reason
		want    rexrules.Reason
	}{
		{name: "unlisted", check: rexrules.Mismatch{Reason: rexrules.FlagNotListed, Flags: []string{flag}}, want: rexrules.FlagNotListed},
		{name: "no rule", check: rexrules.Mismatch{Reason: rexrules.NoRule}, want: rexrules.NoRule},
		{name: "missing install", state: rexrules.Missing, managed: true, check: rexrules.Mismatch{Reason: rexrules.NoRule}, want: "rules_missing"},
		{name: "broken install", state: rexrules.Broken, managed: true, check: rexrules.Mismatch{Reason: rexrules.NoRule}, want: "rules_broken"},
		{name: "outdated install", state: rexrules.Outdated, managed: true, check: rexrules.Mismatch{Reason: rexrules.NoRule}, want: "rules_outdated"},
		{name: "not loaded", state: rexrules.Unloaded, managed: true, check: rexrules.Mismatch{Reason: rexrules.NoRule}, want: "rules_unloaded"},
		{name: "manually managed", state: rexrules.Missing},
		{name: "config incomplete", invalid: true, want: "config_incomplete"},
		{name: "unknown file scheme uses server record", check: rexrules.Mismatch{Uncertain: true}, server: "future_reason", want: "future_reason"},
		{name: "unknown file scheme with no server verdict", check: rexrules.Mismatch{Uncertain: true}},
		{name: "server refused otherwise matching file", server: "program_differs", want: "program_differs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assessment := rexResumeAssessment{install: tc.state, invalid: tc.invalid}
			warning, present := assessment.warning("sample-codex", tc.check, tc.managed, tc.server)
			if present != (tc.want != "") || warning.Reason != tc.want || warning.Member != "sample-codex" {
				t.Fatalf("got %+v / %t, want %q", warning, present, tc.want)
			}
		})
	}
}

func TestRexResumeWarningUsesTheFileEvenForManuallyManagedRules(t *testing.T) {
	config, err := rexrules.ReadConfig([]byte(`{"resume_rules":[{"name":"user-codex","rule":{
	  "command":["codex","resume",{"match":"uuid"}],
	  "flags":{"--custom":{"1":"keep","values":1}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rules := config.EffectiveRules()
	driver := harness.Lookup("codex")
	const secret = "private-test-marker"
	member := &definition.Start{Kind: "codex", Args: []string{"--custom=" + secret}}
	assessment := rexResumeAssessment{install: rexrules.Missing}
	good, _ := driver.ForecastRexResume(harness.Here{Bin: "/local/hergy"}, member, rules, nil)
	if warning, present := assessment.warning("sample-codex", good, false, ""); present {
		t.Fatalf("a working manual rule produced %+v", warning)
	}

	member.Args = []string{"--not-allowed=" + secret}
	bad, _ := driver.ForecastRexResume(harness.Here{Bin: "/local/hergy"}, member, rules, nil)
	warning, present := assessment.warning("sample-codex", bad, false, "")
	rendered, err := json.Marshal(warning)
	if err != nil || !present || !strings.Contains(string(rendered), "--not-allowed") ||
		strings.Contains(string(rendered), secret) || strings.Contains(warning.Text(), secret) {
		t.Fatalf("unexpected warning projection: %+v, %v", warning, err)
	}
}
