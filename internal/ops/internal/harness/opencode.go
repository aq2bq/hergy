package harness

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/definition"
)

var openCode = Driver{plan: planOpenCode, forget: ForgetRexOpenCode, entry: launchEntry{legacy: RexOpenCodeLauncher, run: RunRexOpenCode}, hook: Hook{wire: opencode, decode: decodeOpenCodeHook}, transcript: readOpenCodeTranscript, ready: openCodeReady, resume: nativeResume{"--session", findOpenCodeSessions}}

// OpenCode draws this row once the composer can submit the bootstrap. A narrow
// terminal may display only the model.
var openCodeModelRow = regexp.MustCompile(`(?m)^[ 	]*┃[ 	]+\S[^\n]*\n[ 	]*╹▀`)

func openCodeReady(state string, capture func() (string, error)) (string, error) {
	if state == "idle" || state == "done" {
		screen, err := capture()
		if err != nil || !openCodeModelRow.MatchString(screen) {
			return "", err
		}
	}
	return state, nil
}

type sessionList func(context.Context, definition.Start, []string) ([]byte, error)

func findOpenCodeSessions(ctx context.Context, start definition.Start, _ []string) (map[string]bool, error) {
	return readOpenCodeSessionList(ctx, start, openCodeList)
}

func readOpenCodeSessionList(ctx context.Context, start definition.Start, list sessionList) (map[string]bool, error) {
	raw, err := list(ctx, start, []string{"session", "list", "--format", "json", "--max-count", "2147483647"})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fs.ErrInvalid
	}
	found := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.ID == "" {
			return nil, fs.ErrInvalid
		}
		found[row.ID] = true
	}
	return found, nil
}

func openCodeList(ctx context.Context, start definition.Start, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "opencode", args...) //nolint:gosec // Only the fixed session list command and flags are passed.
	cmd.Dir = start.Cwd
	cmd.Env = cmd.Environ()
	for name, value := range start.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	return cmd.Output()
}

func readOpenCodeTranscript(ctx context.Context, id string) (transcript.Records, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, _ := os.UserHomeDir()
		if home == "" {
			return transcript.Records{}, fs.ErrNotExist
		}
		data = filepath.Join(home, ".local", "share")
	}
	return transcript.ReadOpenCode(ctx, filepath.Join(data, "opencode", "opencode.db"), id)
}

func opencode(start *definition.Start, team string, here Here) definition.Signal {
	if !slices.Contains(start.Args, "--standalone") {
		return definition.Signal{Skipped: SkippedStandalone}
	}
	content, ok := withPlugin(start.Env[EnvConfigContent], PluginDir(here.StateDir))
	if !ok {
		return definition.Signal{Skipped: SkippedEnv}
	}
	return definition.Signal{Wired: true, Env: map[string]string{
		EnvConfigContent: content,
		EnvBin:           here.Bin,
		EnvTeam:          team,
		EnvMember:        start.Short.String(),
	}}
}

// withPlugin is the profile's OPENCODE_CONFIG_CONTENT (empty: none) with
// hergy's plugin directory added to its "plugins"; false when the profile's is
// not a JSON object hergy can add to.
func withPlugin(content, dir string) (string, bool) {
	config := map[string]any{}
	if strings.TrimSpace(content) != "" {
		if err := json.Unmarshal([]byte(content), &config); err != nil || config == nil {
			return "", false
		}
	}
	var plugins []any
	switch have := config["plugins"].(type) {
	case nil:
	case []any:
		plugins = have
	default:
		return "", false
	}
	if !slices.Contains(plugins, any(dir)) {
		plugins = append(plugins, dir)
	}
	config["plugins"] = plugins
	return jsonText(config), true
}

//go:embed plugin.js
var plugin []byte

// pluginPackage names the plugin directory as a package, which is how opencode
// loads a local directory named in "plugins".
const pluginPackage = `{"name":"hergy-turns","version":"1.0.0","type":"module","main":"index.js"}` + "\n"

// PluginDir is the directory hergy's opencode plugin lives in, named in a
// wired member's OPENCODE_CONFIG_CONTENT: <stateDir>/opencode/hergy-turns.
func PluginDir(stateDir string) string {
	return filepath.Join(stateDir, "opencode", "hergy-turns")
}

// WritePlugin puts hergy's opencode plugin in PluginDir, as this hergy has it:
// index.js and its package.json. A file is written again whenever its text
// differs, so a newer hergy's plugin replaces an older one's and an unchanged
// one is left alone.
func WritePlugin(stateDir string) error {
	dir := PluginDir(stateDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, text := range map[string][]byte{"index.js": plugin, "package.json": []byte(pluginPackage)} {
		if err := writeIfChanged(filepath.Join(dir, name), text); err != nil {
			return err
		}
	}
	return nil
}

func writeIfChanged(path string, text []byte) error {
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, text) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".hergy-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(text); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var openCodeID = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]{1,124}$`)

func decodeOpenCodeHook(_ context.Context, fields hookFields) (string, string, error) {
	id := fields.text("session_id")
	if !openCodeID.MatchString(id) {
		id = ""
	}
	return fields.text("last_assistant_message"), id, nil
}

func planOpenCode(in Invocation) (Program, error) {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return Program{}, err
	}
	if err := PrepareRexOpenCode(dir, in.Attempt); err != nil {
		return Program{}, err
	}
	return Program{
		Command: RexOpenCodeProgram(launcherExecutable(), dir, in.Attempt, in.Member, in.Env),
		Discard: func() error { return ForgetRexOpenCode(dir, in.Attempt) },
	}, nil
}
