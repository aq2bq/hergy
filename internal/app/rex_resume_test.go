package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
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
			config, err := rexrules.ReadConfig(fmt.Appendf(nil, `{"settings_incomplete": %t}`, tc.invalid))
			if err != nil {
				t.Fatal(err)
			}
			assessment := rexadapter.AssessResume(config, harness.Here{}, nil, tc.state)
			warning, present := rexResumeWarning(assessment, rexadapter.ResumeStatus{
				Label: "sample-codex", File: tc.check, Managed: tc.managed, Server: tc.server,
			})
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
	assessment := rexadapter.AssessResume(config, harness.Here{}, nil, rexrules.Missing)
	good, _ := driver.ForecastRexResume(harness.Here{Bin: "/local/hergy"}, staffingrex.LaunchInput(member), rules, nil)
	if warning, present := rexResumeWarning(assessment, rexadapter.ResumeStatus{Label: "sample-codex", File: good}); present {
		t.Fatalf("a working manual rule produced %+v", warning)
	}

	member.Args = []string{"--not-allowed=" + secret}
	bad, _ := driver.ForecastRexResume(harness.Here{Bin: "/local/hergy"}, staffingrex.LaunchInput(member), rules, nil)
	warning, present := rexResumeWarning(assessment, rexadapter.ResumeStatus{Label: "sample-codex", File: bad})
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
	warning, present := rexResumeWarning(assessment, assessment.ForecastMember(member))
	if !present || warning.Reason != rexrules.NoRule {
		t.Fatalf("without the Codex rule, got %+v / %t; want no_rule", warning, present)
	}
}
