package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectCommandsDispatchToTheParsedDirectory(t *testing.T) {
	f := newFixture(t)
	outside := t.TempDir()
	t.Chdir(outside)
	mustRun(t, "new", "sample", "-C", f.proj)
	team := filepath.Join(f.proj, ".hergy", "teams", "sample", "team.yaml")
	if _, err := os.Stat(team); err != nil {
		t.Fatal(err)
	}
	wantCLIContains(t, mustRun(t, "ls", "-C", f.proj), "team template: sample")
	wantCLIContains(t, mustRun(t, "show", "sample", "-C", f.proj), "team template: sample")
	wantCLIContains(t, mustRun(t, "validate", "-C", f.proj), "sample")

	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, strings.TrimSuffix(role, ".md")+".yaml", "version: 1\ntitle: Legacy\nsections:\n  - rules:\n      - text: Sample\n")
	if err := os.Remove(role); err != nil {
		t.Fatal(err)
	}
	wantCLIContains(t, mustRun(t, "migrate", "--dry", "-C", f.proj), "lead.yaml")
	if _, err := os.Stat(role); !os.IsNotExist(err) {
		t.Errorf("migrate --dry wrote the role: %v", err)
	}

	mustRun(t, "projects", "add", f.proj)
	wantCLIContains(t, readFile(t, filepath.Join(f.cfg, "hergy", "config.yaml")), "projects:\n  - "+f.proj+"\n")
}

func TestHireDispatchUsesParsedHirerAndTask(t *testing.T) {
	f := newFixture(t)
	workersProject(t, f)
	registerCLIRun(t, f.proj, "alias", "dev")
	out := mustRun(t, "hire", "helper", "--team", "alias", "--from", "lead", "--purpose", "調査", "--task", "fixture task", "--dry", "--timeout", "5432")
	wantCLIContains(t, out, "mode: spawn", "member: alias-helper", "profile: seeker", "fixture task", "hergy tell alias-lead", "timeout: 5432")
}
