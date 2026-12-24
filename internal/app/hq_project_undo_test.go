package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestHQProjectUndoRestoresTheOriginalConfigLine(t *testing.T) {
	f, env, other := hqFixture(t)
	path := filepath.Join(f.cfg, "hergy", "config.yaml")
	line := "  - " + other
	original := strings.Replace(readFile(t, path), line+"\n", "  # keep the reason\n"+line+"\n", 1)
	if !strings.Contains(original, "# keep the reason") {
		t.Fatal("fixture has no listed project to annotate")
	}
	writeFile(t, path, original)
	read := newActivityRead(env)
	t.Cleanup(read.Close)

	_, at, err := read.RemoveProject(other)
	if err != nil || at != 1 {
		t.Fatalf("remove project index = %d, error = %v", at, err)
	}
	if got := readFile(t, path); strings.Contains(got, line) {
		t.Fatalf("config still lists the removed project: %s", got)
	}
	if _, err := read.AddProject(other, at); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != original {
		t.Fatalf("undo changed config bytes:\n%s\nwant:\n%s", got, original)
	}
}
