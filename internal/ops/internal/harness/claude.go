package harness

import "strings"

var claudeDriver = Driver{app: "claude-code", ready: claudeReady}

func claudeReady(state string, capture func() (string, error)) (string, error) {
	if state != "" {
		return state, nil
	}
	screen, err := capture()
	if err != nil {
		return "", err
	}
	if strings.Contains(screen, "Allow external CLAUDE.md file imports?") ||
		strings.Contains(screen, "Yes, I trust this folder and its repository") {
		return "blocked", nil
	}
	return "", nil
}
