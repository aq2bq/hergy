package profileyaml

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentmodel"
)

func TestModelSettingsYAMLBooleansAndComments(t *testing.T) {
	raw := []byte("version: 1\r\nprofiles:\r\n  p:\r\n    kind: claude\r\n    fast: true # keep\r\n")
	edited, err := EditYAML(raw, "profiles.yaml", SetFast("p", agentmodel.FastOff))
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
}
