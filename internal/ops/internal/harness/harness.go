// Package harness owns what hergy adds to a member's start so its harness says
// when a turn ends (r-378e, n-9cee): the arguments and environment that wire
// Claude Code's Stop hook, Codex's notify and opencode's plugin to `hergy
// turn-done <team> <member>`. Nothing is written into the person's own
// configuration (~/.claude, ~/.codex, ~/.config/opencode) or the project: the
// hook is a start argument, the notify a start argument, and the plugin a file
// in hergy's own state directory that OPENCODE_CONFIG_DIR names.
//
// The rules, one per harness, measured on 2026-11-07:
//   - claude: `--settings '{"hooks":{"Stop":[…]}}'` runs the command once per
//     turn with the turn's last reply on stdin (last_assistant_message); the
//     person's own hooks keep running. A profile that passes --settings itself
//     is left alone.
//   - codex: `-c notify=[…]` runs the command with the turn as one JSON
//     argument (last-assistant-message); it replaces the person's notify for
//     that process, so the person's own notify is handed to hergy turn-done to
//     call after it (HERGY_NOTIFY_THEN; d-a70c). A profile that sets notify
//     itself is left alone.
//   - opencode: OPENCODE_CONFIG_CONTENT, the inline config opencode merges
//     over the person's own, names hergy's plugin directory in "plugins"; a
//     profile's own OPENCODE_CONFIG_CONTENT (the way a model is picked) is
//     kept and the entry added to it. OPENCODE_CONFIG_DIR is not used: it
//     replaces the person's global directory (measured 2026-11-07: with it,
//     neither the global plugins nor cli.json are read). The plugin reads
//     HERGY_BIN, HERGY_TEAM and HERGY_MEMBER from the pane's environment,
//     which only a --standalone opencode has (d-e511). A profile without
//     --standalone, or whose OPENCODE_CONFIG_CONTENT is not JSON, is left
//     alone.
package harness

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Here is what the wiring needs of this machine: the hergy to call back, the
// state directory the plugin lives in.
type Here struct {
	Bin      string
	StateDir string
}

// Why a member got no signal (definition.Signal.Skipped).
const (
	// SkippedKind: the harness is one hergy has no signal for.
	SkippedKind = "kind"
	// SkippedArgs: the profile passes the same argument itself (--settings,
	// -c notify=).
	SkippedArgs = "args"
	// SkippedEnv: the profile's OPENCODE_CONFIG_CONTENT is not JSON hergy can
	// add to.
	SkippedEnv = "env"
	// SkippedStandalone: an opencode profile without --standalone.
	SkippedStandalone = "standalone"
)

// Environment the opencode plugin and hergy turn-done read.
const (
	EnvBin        = "HERGY_BIN"
	EnvTeam       = "HERGY_TEAM"
	EnvMember     = "HERGY_MEMBER"
	EnvNotifyThen = "HERGY_NOTIFY_THEN"
	// EnvConfigContent is opencode's inline config, merged over the person's.
	EnvConfigContent = "OPENCODE_CONFIG_CONTENT"
)

// jsonText is v as JSON with no HTML escaping, so a path or name reads as it is.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return ""
	}
	return strings.TrimRight(b.String(), "\n")
}

// shellWords is the words as one shell command line, each quoted for sh.
func shellWords(words ...string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
