package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRexRefreshMissingBlockPointsToApply(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	history := filepath.Join(f.state, "hergy", "launches", "log.jsonl")
	initial := `{"team":"demo","command":"up","time":"2026-01-01T00:00:00Z"}` + "\n"
	writeFile(t, history, initial)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"dry", []string{"builder", "--dry"}},
		{"live", []string{"builder"}},
		{"all", []string{"--all"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"refresh", "--team", "demo"}, tc.args...)
			out, stderr, code := run(args...)
			if code == 0 || !strings.Contains(stderr, "builder") || !strings.Contains(stderr, "hergy apply") {
				t.Fatalf("missing block should direct to apply: exit %d, out %q, stderr %q", code, out, stderr)
			}
			onlyCLIRexReads(t, root)
			if got := readFile(t, history); got != initial {
				t.Errorf("refused refresh modified launch history: %q, want %q", got, initial)
			}
		})
	}
}
