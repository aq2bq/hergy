package cli

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestUpDispatchUsesExplicitResumeConversation(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	const old = "11111111-1111-4111-8111-111111111111"
	const selected = "22222222-2222-4222-8222-222222222222"
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	for _, id := range []string{old, selected} {
		writeFile(t, filepath.Join(claude, "projects", "fixture", id+".jsonl"), "")
	}
	writeTranscriptLog(t, f, "alias", cliResumeRecord(t, f.proj, "lead", "claude", old))
	argv := []string{"up", "demo", "--as", "alias", "--dry", "--json", "--resume", "--fresh", "builder"}
	for _, tc := range []struct {
		name string
		id   string
		args []string
	}{
		{name: "recorded", id: old},
		{name: "explicit", id: selected, args: []string{"--resume-from", "alias-lead=" + selected}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := mustRun(t, append(argv, tc.args...)...)
			var plan struct {
				Instance string `json:"team"`
				Members  []struct {
					Name   string `json:"Name"`
					Resume string `json:"Resume"`
				} `json:"Members"`
			}
			if err := json.Unmarshal([]byte(out), &plan); err != nil {
				t.Fatal(err)
			}
			if plan.Instance != "alias" || len(plan.Members) != 2 {
				t.Fatalf("unexpected plan: %+v", plan)
			}
			if lead := plan.Members[0]; lead.Name != "alias-lead" || lead.Resume != "resume ("+tc.id+")" {
				t.Errorf("lead = %+v, want resume from %s", lead, tc.id)
			}
		})
	}
}
