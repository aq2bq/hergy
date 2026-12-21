package ops

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func wantLines(t *testing.T, got string, want ...string) {
	t.Helper()
	wantText := strings.Join(want, "\n") + "\n"
	if got != wantText {
		t.Fatalf("output differs\n got:\n%s\nwant:\n%s", got, wantText)
	}
}

// TestSharedAgreementIsNotReadAndStops: the agreement every team used to share
// (agreement.md beside the teams, in either place) does not reach a member's
// prompt any more; while one is left, the commands that build a prompt and
// validate stop on it, name the path and say where the rules go (d-31ad,
// r-7de2, ac-b7b6).
// sharedID finds the shared agreement's rule id S1 as an id of its own: hergy's
// ids are four random characters, and one of them (MJS1) may hold S1 inside it.
var sharedID = regexp.MustCompile(`(^|[^A-Z0-9])S1([^A-Z0-9]|$)`)

// memberEnv reads one member's env out of an --dry --json plan, by member name.
func memberEnv(t *testing.T, plan map[string]any, name string) map[string]string {
	t.Helper()
	members, _ := plan["members"].([]any)
	for _, raw := range members {
		member, _ := raw.(map[string]any)
		if member["name"] != name {
			continue
		}
		out := map[string]string{}
		env, _ := member["env"].(map[string]any)
		for key, value := range env {
			out[key], _ = value.(string)
		}
		return out
	}
	t.Fatalf("no member %q in the plan: %v", name, plan)
	return nil
}

// workersFixture writes a dev team whose lead may hire for 調査 (seeker) and
// 実装 (developer).
func workersFixture(t *testing.T) {
	t.Helper()
	f := newFixture(t)
	workersProject(t, f)
}

// workersProject lays the team definition and the profiles the hire tests use,
// in a project of its own, and says nothing about a team running.
func workersProject(t *testing.T, f *fixture) {
	t.Helper()
	mustRun(t, "new", "dev")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "dev", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n"+
			"  - name: lead\n    role: lead\n    profile: seeker\n"+
			"workers:\n"+
			"  - from: lead\n    purpose: 調査\n    profile: seeker\n"+
			"  - from: lead\n    purpose: 実装\n    profile: developer\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  seeker:\n    kind: claude\n  developer:\n    kind: codex\n")
}

// descriptionTeam writes one local team definition whose team.yaml writes the given
// description line (empty for a definition that writes none), over the starter
// team's own files, so show, up --dry and validate read a definition. The
// starter files are written the first time only; every later call rewrites
// team.yaml alone.
func descriptionTeam(t *testing.T, f *fixture, description string) {
	t.Helper()
	starter := filepath.Join(f.proj, ".hergy", "teams", "demo", "agreement.md")
	if _, err := os.Stat(starter); err != nil {
		mustRun(t, "new", "demo")
	}
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	body := "version: 1\n" + description +
		"members:\n  - name: lead\n    role: lead\n    profile: claude-default\nturns:\n  - human -> lead\n  - lead -> human\n"
	writeFile(t, path, body)
}

func fixtureDefinitionName() domainname.DefinitionName {
	n, _ := domainname.ParseDefinitionName("demo")
	return n
}

func namingStrings(ns []domainname.Naming) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.String()
	}
	return out
}

// runWithStdin runs one command with the given stdin, as a hook would call it.
func runWithStdin(t *testing.T, stdin io.Reader, argv ...string) string {
	t.Helper()
	stdout, stderr, code := runStdin(t, stdin, argv...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstderr:\n%s", argv, code, stderr)
	}
	return stdout
}
func runExpectingError(t *testing.T, stdin io.Reader, argv ...string) (string, error) {
	t.Helper()
	stdout, stderr, code := runStdin(t, stdin, argv...)
	if code == 0 {
		return stdout, nil
	}
	return stdout, errors.New(stderr)
}
func runStdin(t *testing.T, stdin io.Reader, argv ...string) (string, string, int) {
	t.Helper()
	raw, err := io.ReadAll(stdin)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	was := os.Stdin
	os.Stdin = file
	defer func() { os.Stdin = was }()
	return run(argv...)
}
