package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/settings/environment"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	// serveEnv is the environment the screens read, built the way Run builds it.
	// fixture is one temporary project with a global config directory outside the
	// home directory, so paths inside the project go relative and paths under the
	// config directory stay absolute.
)

func serveEnv(t *testing.T) environment.Env {
	t.Helper()
	env, err := environment.NewEnv(agentcli.ProfileRules{})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

type fixture struct {
	proj  string
	cfg   string
	state string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{proj: filepath.Join(root, "proj"), cfg: filepath.Join(root, "cfg")}
	f.state = filepath.Join(root, "state")
	for _, dir := range []string{f.proj, f.cfg} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", f.proj, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(f.proj)
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte("#!/bin/sh\nprintf '%s\\n' '{\"sessions\":[]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", bin)
	t.Setenv("REX_SERVER", "unix://"+filepath.Join(root, "rex.sock"))
	t.Setenv("REX_BLOCK", "")
	t.Setenv("XDG_CONFIG_HOME", f.cfg)

	t.Setenv("XDG_STATE_HOME", f.state)
	t.Setenv("HOME", filepath.Join(root, "home"))

	t.Setenv("HERGY_GY", filepath.Join(f.cfg, "no-gy"))

	t.Setenv("CODEX_HOME", "")
	return f
}

// readFile returns a file's contents, failing the test when it is missing.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeFile writes a file, creating its directories.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// mustRun runs a command that is expected to succeed.
func mustRun(t *testing.T, argv ...string) string {
	t.Helper()
	stdout, stderr, code := run(argv...)
	if code != 0 {
		t.Fatalf("%v: exit %d\nstderr:\n%s", argv, code, stderr)
	}
	return stdout
}

// profilesYAML is one profiles.yaml with a used profile (fast, read by the dev
// template's lead) and one nobody reads (slow), each with the args given.
func profilesYAML(fast, slow string) string {
	return "version: 1\nprofiles:\n" +
		"  fast:\n    kind: claude\n    args: [" + fast + "]\n" +
		"  slow:\n    kind: codex\n    args: [" + slow + "]\n"
}
func projectPath(raw string) domainplace.Project {
	p, err := domainplace.NewProject(raw)
	if err != nil {
		panic(err)
	}
	return p
}

// initLocales loads the locales for the tests that call the pieces of a run
// rather than Run itself: a team's built-in prompt template comes from the
// locale, so without it the members read no document and count no rule.
func initLocales(t *testing.T) {
	t.Helper()
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
}

func teamState(t *testing.T, name string) staffingfile.Reading {
	t.Helper()
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	key, err := domainname.NewInstanceName(name)
	if err != nil {
		t.Fatal(err)
	}
	state, exists, err := store.Read(key)
	if err != nil || !exists {
		t.Fatalf("state %s: exists=%t err=%v", name, exists, err)
	}
	return state
}

func receiptTeam(t *testing.T, f *fixture) {
	t.Helper()
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"), `version: 1
description: receipt test
members:
  - {name: a, role: lead, profile: claude-default}
  - {name: b, role: lead, profile: claude-default}
  - {name: c, role: lead, profile: claude-default}
workers:
  - {from: a, purpose: research, profile: claude-default}
turns:
  - human -> a
  - a -> b
  - b -> c
  - c -> human
`)
}
