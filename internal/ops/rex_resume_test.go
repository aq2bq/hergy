package ops

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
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
			assessment := rexResumeAssessment{install: tc.state, incomplete: tc.invalid}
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
	driver := harness.Lookup(agentkind.FromProfile("codex"))
	const secret = "private-test-marker"
	member := &staffing.MemberStart{Kind: agentkind.FromProfile("codex"), Args: []string{"--custom=" + secret}}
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

func TestRexResumeWarnsWhenAConfigErrorOmitsTheCodexRule(t *testing.T) {
	dir := t.TempDir()
	path, err := json.Marshal(filepath.Join(dir, "init.lua"))
	if err != nil {
		t.Fatal(err)
	}
	config, err := rexrules.ReadConfig([]byte(`{
		"path": ` + string(path) + `,
		"settings_incomplete": false,
		"diagnostics": [{"severity":"error","source":"init.lua:1",
			"message":"setting resume.trust.codex.flags.-z: unknown flag action nonsense"}],
		"resume_rules": [{"name":"claude","rule":{"command":["claude","--resume",{"match":"uuid"}]}}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	here := harness.Here{Bin: "/fixture/hergy", StateDir: dir}
	assessment := assessRexResumeFile(t.Context(), config, here)
	member := &staffing.MemberStart{Kind: agentkind.FromProfile("codex"), Args: []string{"--model", "fixture"}}
	file, managed := harness.Lookup(agentkind.FromProfile("codex")).ForecastRexResume(here, member, assessment.rules, assessment.owned)
	warning, present := assessment.warning("sample-codex", file, managed, "")
	if !present || warning.Reason != rexrules.NoRule {
		t.Fatalf("without the Codex rule, got %+v / %t; want no_rule", warning, present)
	}
}

func TestRexResumeWarningTextAndJSONFlags(t *testing.T) {
	for _, tc := range []struct {
		reason rexrules.Reason
		want   string
	}{
		{"rules_missing", "hergy.lua is missing; run hergy install rex"},
		{"rules_broken", "hergy.lua is invalid; run hergy install rex"},
		{"rules_outdated", "hergy.lua is outdated; run hergy install rex"},
		{"rules_unloaded", "hergy.lua is not loaded; run hergy install rex"},
		{rexrules.FlagNotListed, "flag missing from the Rex rule, --model"},
	} {
		t.Run(string(tc.reason), func(t *testing.T) {
			warning := RexResumeWarning{Member: "sample-codex", Reason: tc.reason, Flags: []string{"--model"}}
			if got, want := warning.Text(), "sample-codex will not resume after Rex restarts ("+tc.want+")"; got != want {
				t.Errorf("warning text = %q, want %q", got, want)
			}
			data, err := json.Marshal(warning)
			if err != nil || !strings.Contains(string(data), `"flags":["--model"]`) {
				t.Errorf("JSON warning does not include the flag: %s, %v", data, err)
			}
		})
	}
	text := (RexResumeWarning{Member: "sample-codex", Reason: rexrules.NoRule}).Text()
	if strings.Contains(text, "hergy install rex") {
		t.Fatalf("missing arbitrary rule was advertised as repairable: %q", text)
	}
}
