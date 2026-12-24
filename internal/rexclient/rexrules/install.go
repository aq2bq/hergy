package rexrules

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// InstallState reports which managed configuration is on disk and loaded.
type InstallState string

// These states describe the managed rules file at its configured location.
const (
	Missing   InstallState = "missing"
	Unmanaged InstallState = "unmanaged"
	Broken    InstallState = "broken"
	Outdated  InstallState = "outdated"
	Unloaded  InstallState = "unloaded"
	Installed InstallState = "installed"
)

// Installation contains only paths, state, and the paths an installation changes.
type Installation struct {
	RulePath string
	InitPath string
	State    InstallState
	Changes  []string
}

// InstallProblem names the failed stage without including a configuration value.
type InstallProblem struct {
	Code string
	Path string
}

func (e *InstallProblem) Error() string { return e.Code }

func fail(code, path string) error { return &InstallProblem{Code: code, Path: path} }

// Installer reads Rex's verdicts and controls the on-disk installation.
type Installer struct {
	Check      func(context.Context, string) (Config, error)
	Generation func(context.Context) (uint64, error)
	Reload     func(context.Context) error
	rename     func(string, string) error
}

// Inspect reads the installation, without setting up the configuration directory.
func (i Installer) Inspect(ctx context.Context, desired []byte) (Installation, error) {
	before, installation, owned, err := i.read(ctx)
	if err != nil {
		return Installation{}, err
	}
	installation.State = i.state(ctx, before, owned, desired)
	return installation, nil
}

// InspectChecked reuses an effective configuration already read by status.
func (i Installer) InspectChecked(ctx context.Context, config Config, desired []byte) InstallState {
	if !filepath.IsAbs(config.Path) {
		return ""
	}
	owned, err := readFile(filepath.Join(filepath.Dir(config.Path), "hergy.lua"))
	if err != nil {
		return ""
	}
	return i.state(ctx, config, owned, desired)
}

// Install validates both staged files, commits the pair and reloads a running Rex.
func (i Installer) Install(ctx context.Context, desired []byte, dry bool) (Installation, error) {
	before, installation, owned, err := i.read(ctx)
	if err != nil {
		return installation, err
	}
	installation.State = i.state(ctx, before, owned, desired)
	if installation.State == Installed {
		return installation, nil
	}
	if installation.State == Unmanaged {
		return installation, fail("occupied", installation.RulePath)
	}
	if dry {
		return preview(before, installation, owned, desired)
	}
	dir := filepath.Dir(installation.InitPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return installation, fail("write", dir)
	}
	unlock, err := lockDirectory(dir)
	if err != nil {
		return installation, fail("write", dir)
	}
	defer unlock()
	before, installation, owned, err = i.read(ctx)
	if err != nil {
		return installation, err
	}
	if filepath.Dir(installation.InitPath) != dir {
		return installation, fail("changed", installation.InitPath)
	}
	installation.State = i.state(ctx, before, owned, desired)
	if installation.State == Installed {
		return installation, nil
	}
	if installation.State == Unmanaged {
		return installation, fail("occupied", installation.RulePath)
	}
	return i.apply(ctx, before, installation, owned, desired)
}

func (i Installer) read(ctx context.Context) (Config, Installation, file, error) {
	config, err := i.Check(ctx, "")
	if err != nil || !filepath.IsAbs(config.Path) {
		return Config{}, Installation{}, file{}, fail("check", "")
	}
	installation := Installation{InitPath: config.Path, RulePath: filepath.Join(filepath.Dir(config.Path), "hergy.lua")}
	owned, err := readFile(installation.RulePath)
	return config, installation, owned, err
}

func (i Installer) state(ctx context.Context, config Config, owned file, desired []byte) InstallState {
	switch {
	case owned.info == nil:
		return Missing
	case !owned.info.Mode().IsRegular() || !bytes.HasPrefix(owned.data, []byte(OwnershipMark+"\n")):
		return Unmanaged
	case !bytes.Equal(owned.data, desired):
		check, err := i.Check(ctx, owned.path)
		if err != nil || check.Invalid() {
			return Broken
		}
		return Outdated
	case !config.Loaded(owned.path):
		return Unloaded
	}
	return Installed
}

func preview(before Config, installation Installation, owned file, desired []byte) (Installation, error) {
	if !bytes.Equal(owned.data, desired) {
		installation.Changes = append(installation.Changes, owned.path)
	}
	init, err := readFile(installation.InitPath)
	if err != nil {
		return installation, err
	}
	// Without a module, the real write will test the loader against a staged copy.
	if !before.Loaded(owned.path) && !hasIncludeLine(init.data) {
		installation.Changes = append(installation.Changes, init.path)
	}
	return installation, nil
}

func hasIncludeLine(body []byte) bool {
	for value := range strings.SplitSeq(string(body), "\n") {
		if strings.TrimSpace(value) == IncludeLine {
			return true
		}
	}
	return false
}

func (i Installer) apply(ctx context.Context, before Config, result Installation, owned file, desired []byte) (Installation, error) {
	init, err := readFile(result.InitPath)
	if err != nil {
		return result, err
	}
	module, err := stageFile(owned, "hergy_stage_*.lua", desired)
	if err != nil {
		return result, err
	}
	defer removeStage(module)
	moduleCheck, err := i.Check(ctx, module)
	if err != nil || moduleCheck.Invalid() {
		return result, fail("invalid", owned.path)
	}
	newInit, changeInit, err := i.planInit(ctx, before, init, module)
	if err != nil {
		return result, err
	}
	var updates []update
	if !bytes.Equal(owned.data, desired) {
		updates = append(updates, update{old: owned, staged: module})
	}
	if changeInit {
		staged, err := stageFile(init, "hergy_init_*.lua", newInit)
		if err != nil {
			return result, err
		}
		defer removeStage(staged)
		updates = append(updates, update{old: init, staged: staged})
	}
	if len(updates) == 0 {
		return result, nil
	}
	paths, err := i.commit(ctx, before, owned.path, updates)
	if err != nil {
		return result, err
	}
	result.State, result.Changes = Installed, paths
	return result, nil
}

func (i Installer) planInit(ctx context.Context, before Config, init file, module string) ([]byte, bool, error) {
	// Redirect only require("hergy") to a staged sibling while evaluating the
	// complete proposed init. Other modules resolve in the original directory.
	name := strings.TrimSuffix(filepath.Base(module), ".lua")
	prefix := []byte("local hergy_require = require\nrequire = function(name)\n" +
		"  if name == \"hergy\" then return hergy_require(" + quote(name) + ") end\n" +
		"  return hergy_require(name)\nend\n")
	candidate := init.data
	for _, change := range []bool{false, true} {
		if change {
			if init.info != nil && (!init.info.Mode().IsRegular() || init.info.Mode().Perm()&0o222 == 0) {
				return nil, false, fail("include", init.path)
			}
			candidate = append([]byte(IncludeLine+"\n"), init.data...)
		}
		content := append(bytes.Clone(prefix), candidate...)
		staged, err := stageFile(init, "hergy_check_*.lua", content)
		if err != nil {
			return nil, false, err
		}
		check, err := i.Check(ctx, staged)
		_ = os.Remove(staged)
		if err != nil || check.AddsErrors(before) {
			return nil, false, fail("invalid", init.path)
		}
		if check.Loaded(module) {
			return candidate, change, nil
		}
	}
	return nil, false, fail("include", init.path)
}

type update struct {
	old    file
	staged string
	backup string
}

func (i Installer) commit(ctx context.Context, before Config, module string, updates []update) ([]string, error) {
	for index := range updates {
		edit := &updates[index]
		if edit.old.info != nil {
			backup, err := stageFile(edit.old, "hergy_backup_*.lua", edit.old.data)
			if err != nil {
				return nil, err
			}
			edit.backup = backup
			defer removeStage(backup)
		}
	}
	gen, err := i.Generation(ctx)
	if err != nil {
		return nil, fail("reload", "")
	}
	rename := i.rename
	if rename == nil {
		rename = os.Rename
	}
	var changed []string
	for _, edit := range updates {
		if !edit.old.unchanged() {
			return nil, rollback(updates[:len(changed)], fail("changed", edit.old.path))
		}
		if err := rename(edit.staged, edit.old.path); err != nil {
			return nil, rollback(updates[:len(changed)], fail("write", edit.old.path))
		}
		changed = append(changed, edit.old.path)
	}
	check, err := i.Check(ctx, "")
	if err != nil || !check.Loaded(module) || check.AddsErrors(before) {
		return nil, rollback(updates, fail("invalid", before.Path))
	}
	if gen != 0 {
		if err := i.reload(ctx, gen); err != nil {
			problem := rollback(updates, err)
			_ = i.Reload(ctx)
			return nil, problem
		}
	}
	return changed, nil
}

func (i Installer) reload(ctx context.Context, gen uint64) error {
	if err := i.Reload(ctx); err != nil {
		return fail("reload", "")
	}
	after, err := i.Generation(ctx)
	if err != nil || after <= gen {
		return fail("reload", "")
	}
	return nil
}

func rollback(updates []update, cause error) error {
	for _, edit := range slices.Backward(updates) {
		var err error
		if edit.backup == "" {
			err = os.Remove(edit.old.path)
		} else {
			err = os.Rename(edit.backup, edit.old.path)
		}
		if err != nil {
			cause = errors.Join(fail("rollback", edit.old.path), cause)
		}
	}
	return cause
}

type file struct {
	path string
	info fs.FileInfo
	data []byte
}

func readFile(path string) (file, error) {
	f := file{path: path}
	var err error
	f.info, err = os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, fail("read", path)
	}
	if !f.info.Mode().IsRegular() && f.info.Mode()&os.ModeSymlink == 0 {
		return f, nil
	}
	if f.info.Mode()&os.ModeSymlink != 0 && filepath.Base(path) == "hergy.lua" {
		return f, nil
	}
	f.data, err = os.ReadFile(path)
	if err != nil {
		return f, fail("read", path)
	}
	return f, nil
}

func (f file) unchanged() bool {
	got, err := readFile(f.path)
	if err != nil {
		return false
	}
	if f.info == nil || got.info == nil {
		return f.info == nil && got.info == nil
	}
	return os.SameFile(got.info, f.info) && got.info.Mode() == f.info.Mode() && bytes.Equal(got.data, f.data)
}

func stageFile(old file, pattern string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(old.path), pattern)
	if err != nil {
		return "", fail("write", old.path)
	}
	var chmodErr error
	if old.info != nil && old.info.Mode().IsRegular() {
		chmodErr = tmp.Chmod(old.info.Mode().Perm())
	}
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if errors.Join(chmodErr, writeErr, closeErr) != nil {
		_ = os.Remove(tmp.Name())
		return "", fail("write", old.path)
	}
	return tmp.Name(), nil
}

func removeStage(path string) { _ = os.Remove(path) }

func lockDirectory(dir string) (func(), error) {
	fd, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(fd.Fd()), unix.LOCK_EX); err != nil {
		_ = fd.Close()
		return nil, fmt.Errorf("lock Rex config directory")
	}
	return func() { _ = fd.Close() }, nil
}
