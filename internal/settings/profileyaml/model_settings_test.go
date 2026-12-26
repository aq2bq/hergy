package profileyaml

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

func TestModelSettingsYAMLBooleansAndComments(t *testing.T) {
	raw := []byte("version: 1\r\nprofiles:\r\n  p:\r\n    kind: claude\r\n    fast: true # keep\r\n")
	before := agentmodel.Settings{Fast: agentmodel.FastOn}
	after := agentmodel.Settings{Fast: agentmodel.FastOff}
	edits := ModelSettingEdits("p", before, after)
	if len(edits) != 1 {
		t.Fatalf("got %d edits, want one", len(edits))
	}
	edited, err := EditYAML(raw, "profiles.yaml", edits[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(edited) != strings.Replace(string(raw), "true", "false", 1) {
		t.Fatalf("edit did not preserve the source: %q", edited)
	}
	profiles, err := ParseProfiles(string(edited), "profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if profiles["p"].ModelSettings.Fast != agentmodel.FastOff {
		t.Fatalf("fast did not decode as off: %+v", profiles["p"])
	}
	emitted, err := EmitProfiles(profiles)
	if err != nil || !strings.Contains(emitted, "fast: false") {
		t.Fatalf("emit = %q (%v)", emitted, err)
	}
	edits = ModelSettingEdits("p", after, agentmodel.Settings{})
	if len(edits) != 1 {
		t.Fatalf("got %d edits, want one to clear fast", len(edits))
	}
	cleared, err := EditYAML(edited, "profiles.yaml", edits[0])
	if err != nil || strings.Contains(string(cleared), "fast:") {
		t.Fatalf("clear fast = %q (%v)", cleared, err)
	}
}

func TestModelSettingsCanMigrateAFlowProfile(t *testing.T) {
	raw := []byte("version: 1\nprofiles: {p: {kind: claude, args: [--model, opus]}, q: {kind: codex}} # keep\n")
	next := agentmodel.Settings{Model: "opus", Effort: "high", Fast: agentmodel.FastOff}
	edits := append(ModelSettingEdits("p", agentmodel.Settings{}, next), ArgsEdit{Name: "p", Args: nil})
	for _, edit := range edits {
		var err error
		raw, err = EditYAML(raw, "profiles.yaml", edit)
		if err != nil {
			t.Fatal(err)
		}
	}
	profiles, err := ParseProfiles(string(raw), "profiles.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := profiles["p"]
	if p.ModelSettings != (agentmodel.Settings{Model: "opus", Effort: "high", Fast: agentmodel.FastOff}) || len(p.Args) != 0 {
		t.Fatalf("profile = %+v", p)
	}
	if !strings.HasSuffix(string(raw), ", q: {kind: codex}} # keep\n") {
		t.Fatalf("unrelated entry or comment changed: %q", raw)
	}
}
