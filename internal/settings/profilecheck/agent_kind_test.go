package profilecheck

import (
	"reflect"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/settings/profileyaml"
)

func TestProfileAcceptsAnUnregisteredAgentKind(t *testing.T) {
	const text = "version: 1\nprofiles:\n  custom:\n    kind: future-agent\n    args: [--local, \"3\"]\n    env: {MODE: plain}\n"
	profiles, err := profileyaml.ParseProfiles(text, "profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	got := profiles["custom"]
	if got.Kind != "future-agent" || !reflect.DeepEqual(got.Args, []string{"--local", "3"}) || got.Env["MODE"] != "plain" {
		t.Errorf("profile = %+v, want the configured kind, args and env", got)
	}
	entries, problems := ReadAll(text, "profiles.yaml", agentcli.ProfileRules{})
	if len(problems) != 0 || len(entries) != 1 || entries[0].Kind != got.Kind {
		t.Errorf("editor entries = %+v, problems = %+v", entries, problems)
	}
}
