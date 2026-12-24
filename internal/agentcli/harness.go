// Package agentcli owns launch, turn notifications, resume and transcript
// support for the harnesses hergy starts. It keeps per-attempt launch files
// in hergy's state directory.
package agentcli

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

// Why a member got no signal (staffing.Signal.Skipped).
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
