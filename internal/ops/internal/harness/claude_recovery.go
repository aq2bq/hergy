package harness

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

var claudeCSI = regexp.MustCompile(`\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)

func claudeScreenState(screen string, hadTurn bool) recovery.Reason {
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	body := claudeCSI.ReplaceAllString(strings.Join(lines[max(0, len(lines)-16):], "\n"), "")
	if strings.Contains(body, "Allow external CLAUDE.md file imports?") ||
		strings.Contains(body, "Trust this folder?") || strings.Contains(body, "Yes, I trust this folder") ||
		strings.Contains(body, "Enter to confirm") || strings.Contains(body, "Would you like to proceed?") {
		return recovery.Question
	}
	start, end := claudeInputBounds(lines)
	if start < 0 {
		return recovery.Unknown
	}
	if hadTurn {
		footer := claudeCSI.ReplaceAllString(strings.Join(lines[end+1:], "\n"), "")
		if strings.Contains(footer, "↓ to manage") {
			return recovery.Background
		}
		if strings.Contains(footer, "esc to interrupt") {
			return recovery.Turn
		}
	}
	_, field, _ := strings.Cut(strings.Join(lines[start:end], "\n"), "❯")
	return claudeDraft(field)
}

// claudeInputBounds locates the last framed input field, after the transcript.
func claudeInputBounds(lines []string) (int, int) {
	for i := len(lines) - 2; i > 0; i-- {
		if !strings.HasPrefix(strings.TrimSpace(claudeCSI.ReplaceAllString(lines[i], "")), "❯") {
			continue
		}
		if !claudeRule(lines[i-1]) {
			break
		}
		for j := i + 1; j < len(lines); j++ {
			if claudeRule(lines[j]) {
				return i, j
			}
		}
		break
	}
	return -1, -1
}

func claudeRule(line string) bool {
	plain := strings.TrimSpace(claudeCSI.ReplaceAllString(line, ""))
	return plain != "" && strings.Trim(plain, "─") == ""
}

func claudeDraft(field string) recovery.Reason {
	var dim, reverse bool
	var suggestion, cursor int
	for field != "" {
		part := claudeCSI.FindStringIndex(field)
		text := field
		if part != nil {
			text = field[:part[0]]
		}
		for _, r := range text {
			if unicode.IsSpace(r) {
				continue
			}
			switch {
			case r == '\x1b':
				return recovery.Unknown
			case reverse:
				cursor++
			case dim:
				suggestion++
			default:
				return recovery.Draft
			}
		}
		if part == nil {
			break
		}
		code := field[part[0]:part[1]]
		if strings.HasSuffix(code, "m") {
			dim, reverse = claudeSGR(code[2:len(code)-1], dim, reverse)
		} else if !strings.HasSuffix(code, "C") {
			return recovery.Unknown
		}
		field = field[part[1]:]
	}
	if cursor > 1 || cursor == 1 && suggestion == 0 {
		return recovery.Draft
	}
	return recovery.Resting
}

func claudeSGR(code string, dim, reverse bool) (bool, bool) {
	args := strings.Split(code, ";")
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "", "0":
			dim, reverse = false, false
		case "2":
			dim = true
		case "22":
			dim = false
		case "7":
			reverse = true
		case "27":
			reverse = false
		case "38", "48", "58":
			if i+1 < len(args) {
				switch args[i+1] {
				case "2":
					i += 4
				case "5":
					i += 2
				}
			}
		}
	}
	return dim, reverse
}

// ClaudeTurnSince checks the native message timestamps for this launch.
func ClaudeTurnSince(ctx context.Context, start definition.Start, session string, started time.Time) (bool, error) {
	projects, err := memberStorage(start, "CLAUDE_CONFIG_DIR", ".claude", "projects")
	if err != nil {
		return false, err
	}
	rows, err := transcript.ReadClaude(ctx, filepath.Dir(projects), session)
	if err != nil {
		return false, err
	}
	if rows.NoTimestamp != 0 || rows.Malformed != 0 {
		return true, nil
	}
	return slices.ContainsFunc(rows.Events, func(e transcript.Event) bool { return !e.At.Before(started) }), nil
}
