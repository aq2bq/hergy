package display

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func TestRexResumeWarningTextAndJSONFlags(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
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
