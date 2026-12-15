package harness

import (
	"encoding/json"
	"regexp"
)

// These variables tie one running hook to its Rex launch attempt.
const (
	EnvRexGeneration = "HERGY_REX_GENERATION"
	EnvRexAttempt    = "HERGY_REX_ATTEMPT"
)

var nativeUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var openCodeID = regexp.MustCompile(`^ses_[a-zA-Z0-9_-]{1,124}$`)

// NativeSessionID extracts a native reference from an already classified hook.
func NativeSessionID(kind, arg string, stdin []byte) string {
	data := stdin
	if arg != "" {
		data = []byte(arg)
	}
	var session struct {
		ID     string `json:"session_id"`
		Thread string `json:"thread-id"`
	}
	if json.Unmarshal(data, &session) != nil {
		return ""
	}
	switch kind {
	case "claude":
		if nativeUUID.MatchString(session.ID) {
			return session.ID
		}
	case "codex":
		if nativeUUID.MatchString(session.Thread) {
			return session.Thread
		}
	case "opencode":
		if openCodeID.MatchString(session.ID) {
			return session.ID
		}
	}
	return ""
}
