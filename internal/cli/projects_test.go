package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// otherProject makes a second directory to list, and a config.yaml that lists it
// with a comment a person wrote.
func (f *fixture) listOther(t *testing.T) (other, config string) {
	t.Helper()
	other = filepath.Join(filepath.Dir(f.proj), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	config = filepath.Join(f.cfg, "hergy", "config.yaml")
	writeFile(t, config, "version: 1\n# the ones serve shows\nprojects:\n  - "+other+"\n")
	return other, config
}

// TestProjectsAddListsTheProject is ac-db73: hergy projects add <directory>
// writes that directory's project at the end of config.yaml's projects:, once,
// and leaves every other line as it was.
func TestProjectsAddListsTheProject(t *testing.T) {
	f := newFixture(t)
	other, config := f.listOther(t)
	before := readFile(t, config)
	sub := filepath.Join(f.proj, "deep", "er")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)

	out := mustRun(t, "projects", "add", ".")
	want := before + "  - " + f.proj + "\n"
	if got := readFile(t, config); got != want {
		t.Fatalf("config.yaml reads:\n%s\nwant:\n%s", got, want)
	}
	if !strings.HasPrefix(out, "added to projects: "+f.proj+" ") {
		t.Errorf("the first add answers: %s", out)
	}

	// The second add says the project was there, not that it was added.
	if out := mustRun(t, "projects", "add", f.proj); !strings.HasPrefix(out, "already in projects: "+f.proj+" ") {
		t.Errorf("the second add answers: %s", out)
	}
	if got := readFile(t, config); got != want {
		t.Errorf("a second add rewrote config.yaml:\n%s", got)
	}

	file := filepath.Join(other, "file")
	writeFile(t, file, "x")
	for _, argv := range [][]string{
		{"projects", "add", file},
		{"projects", "add"},
		{"projects", "remove", f.proj},
		{"projects", "add", f.proj, other},
	} {
		if _, stderr, code := run(argv...); code == 0 || stderr == "" {
			t.Errorf("hergy %v: exit %d, stderr %q", argv, code, stderr)
		}
	}
	if got := readFile(t, config); got != want {
		t.Errorf("a refused add rewrote config.yaml:\n%s", got)
	}
}

// TestProjectsAddStartsTheListWhenThereIsNone: a config.yaml that lists no
// project gets the key with this project under it.
func TestProjectsAddStartsTheListWhenThereIsNone(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "projects", "add", ".")
	got := readFile(t, filepath.Join(f.cfg, "hergy", "config.yaml"))
	if !strings.Contains(got, "projects:\n  - "+f.proj+"\n") {
		t.Errorf("config.yaml reads:\n%s", got)
	}
}
