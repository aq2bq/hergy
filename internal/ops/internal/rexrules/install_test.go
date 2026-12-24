package rexrules

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const testSettings = "-- user settings\n"

var testRules = []byte(OwnershipMark + "\n-- synthetic rule\n")
var stagedModule = regexp.MustCompile(`hergy_require\("(hergy_stage_[^"]+)"\)`)

type rexInstallFixture struct {
	t          *testing.T
	dir        string
	generation uint64
	reloads    int
}

func newInstallFixture(t *testing.T) *rexInstallFixture {
	return &rexInstallFixture{t: t, dir: t.TempDir(), generation: 1}
}

func (f *rexInstallFixture) backend() Installer {
	return Installer{
		Check:      f.check,
		Generation: func(context.Context) (uint64, error) { return f.generation, nil },
		Reload: func(context.Context) error {
			f.reloads++
			f.generation++
			return nil
		},
	}
}

func (f *rexInstallFixture) write(name, contents string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(contents), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *rexInstallFixture) check(_ context.Context, path string) (Config, error) {
	if path == "" {
		path = filepath.Join(f.dir, "init.lua")
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	config := Config{Path: path}
	body := string(raw)
	if strings.Contains(body, "-- preexisting error") {
		config.diagnostics = append(config.diagnostics, diagnostic{Severity: "error", Message: "an existing binding error"})
	}
	if strings.Contains(body, "-- new error after loader") && strings.Contains(body, IncludeLine) {
		config.diagnostics = append(config.diagnostics, diagnostic{Severity: "error", Message: "a new binding error"})
	}
	if !strings.Contains(body, IncludeLine) && !strings.Contains(body, `require ( "hergy" )`) {
		return config, nil
	}
	module := "hergy.lua"
	if match := stagedModule.FindStringSubmatch(body); len(match) != 0 {
		module = match[1] + ".lua"
	}
	if _, err := os.Stat(filepath.Join(f.dir, module)); err == nil {
		config.rules = []configuredRule{{Name: "agy", Source: module + ":2"}}
	}
	return config, nil
}

func TestInstallAddsLoaderAndPreservesExistingSettings(t *testing.T) {
	for _, tc := range []struct{ name, original, want string }{
		{"init missing", "", IncludeLine + "\n"},
		{"loader missing", testSettings, IncludeLine + "\n" + testSettings},
		{"loader present", IncludeLine + "\n" + testSettings, IncludeLine + "\n" + testSettings},
		{"equivalent loader", `require ( "hergy" )` + "\n" + testSettings, `require ( "hergy" )` + "\n" + testSettings},
		{"unrelated error", testSettings + "-- preexisting error\n", IncludeLine + "\n" + testSettings + "-- preexisting error\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstallFixture(t)
			if tc.original != "" {
				f.write("init.lua", tc.original)
			}
			installer := f.backend()
			result, err := installer.Install(t.Context(), testRules, false)
			if err != nil || result.State != Installed || f.reloads != 1 {
				t.Fatalf("install = %+v, %v, reloads %d", result, err, f.reloads)
			}
			got, err := os.ReadFile(result.InitPath)
			if err != nil || string(got) != tc.want {
				t.Fatalf("init.lua = %q, %v; want %q", got, err, tc.want)
			}
			if len(result.Changes) != 1 && tc.original == tc.want {
				t.Fatal("an already-effective loader changed init.lua")
			}
			before, err := os.Stat(result.RulePath)
			if err != nil {
				t.Fatal(err)
			}
			again, err := installer.Install(t.Context(), testRules, false)
			after, statErr := os.Stat(result.RulePath)
			if err != nil || statErr != nil || len(again.Changes) != 0 || f.reloads != 1 || !os.SameFile(before, after) {
				t.Fatalf("second install = %+v, %v; reloads %d", again, err, f.reloads)
			}
		})
	}
}

func TestInstallRefusesUserFilesWithoutLeavingChanges(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		prepare    func(*rexInstallFixture)
	}{
		{"unmarked hergy.lua", "occupied", func(f *rexInstallFixture) { f.write("hergy.lua", testSettings) }},
		{"init symlink", "include", func(f *rexInstallFixture) {
			f.write("original.lua", testSettings)
			if err := os.Symlink("original.lua", filepath.Join(f.dir, "init.lua")); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"hergy symlink", "occupied", func(f *rexInstallFixture) {
			f.write("original.lua", string(testRules))
			if err := os.Symlink("original.lua", filepath.Join(f.dir, "hergy.lua")); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"new config error", "invalid", func(f *rexInstallFixture) { f.write("init.lua", "-- new error after loader\n") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstallFixture(t)
			tc.prepare(f)
			before := fixtureNames(t, f.dir)
			_, err := f.backend().Install(t.Context(), testRules, false)
			if !hasProblem(err, tc.code) || f.reloads != 0 || !slices.Equal(before, fixtureNames(t, f.dir)) {
				t.Fatalf("installation error = %v; reloads %d", err, f.reloads)
			}
		})
	}
}

func TestInstallRollsBackIfSecondRenameFails(t *testing.T) {
	f := newInstallFixture(t)
	f.write("init.lua", testSettings)
	originalRule := OwnershipMark + "\n-- older rules\n"
	f.write("hergy.lua", originalRule)
	installer := f.backend()
	installer.rename = func(from, to string) error {
		if filepath.Base(to) == "init.lua" {
			return errors.New("injected rename failure")
		}
		return os.Rename(from, to)
	}
	_, err := installer.Install(t.Context(), testRules, false)
	if !hasProblem(err, "write") || f.reloads != 0 {
		t.Fatalf("install error = %v; reloads %d", err, f.reloads)
	}
	restored, err := os.ReadFile(filepath.Join(f.dir, "hergy.lua"))
	if err != nil || string(restored) != originalRule || !slices.Equal(fixtureNames(t, f.dir), []string{"hergy.lua", "init.lua"}) {
		t.Fatalf("rollback left %q, %v", restored, err)
	}
}

func TestInstallDryAndOffline(t *testing.T) {
	f := newInstallFixture(t)
	f.generation = 0
	installer := f.backend()
	dry, err := installer.Install(t.Context(), testRules, true)
	if err != nil || len(dry.Changes) != 2 || len(fixtureNames(t, f.dir)) != 0 || f.reloads != 0 {
		t.Fatalf("dry install = %+v, %v, reloads %d", dry, err, f.reloads)
	}
	result, err := installer.Install(t.Context(), testRules, false)
	if err != nil || result.State != Installed || f.reloads != 0 {
		t.Fatalf("offline install = %+v, %v, reloads %d", result, err, f.reloads)
	}
}

func hasProblem(err error, code string) bool {
	var problem *InstallProblem
	return errors.As(err, &problem) && problem.Code == code
}

func fixtureNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
