package harness

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/ops/internal/recovery"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

var claudeCSI = regexp.MustCompile(`\x1b\[[\x30-\x3f]*[\x20-\x2f]*[\x40-\x7e]`)

type claudeQuestionContext uint8

const (
	claudeStartupQuestion claudeQuestionContext = iota
	claudeRecoveryQuestion
)

func claudeQuestion(screen string, where claudeQuestionContext) bool {
	const imports = "Allow external CLAUDE.md file imports?"
	const trust = "Yes, I trust this folder"
	if where == claudeStartupQuestion {
		return strings.Contains(screen, imports) || strings.Contains(screen, trust+" and its repository")
	}
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	body := claudeCSI.ReplaceAllString(strings.Join(lines[max(0, len(lines)-16):], "\n"), "")
	return strings.Contains(body, imports) || strings.Contains(body, trust) ||
		strings.Contains(body, "Trust this folder?") || strings.Contains(body, "Enter to confirm") ||
		strings.Contains(body, "Would you like to proceed?")
}

func claudeScreenState(screen string, hadTurn bool) recovery.Reason {
	if claudeQuestion(screen, claudeRecoveryQuestion) {
		return recovery.Question
	}
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	start, end := claudeInputBounds(lines)
	if start < 0 {
		return recovery.Unknown
	}
	_, field, _ := strings.Cut(strings.Join(lines[start:end], "\n"), "❯")
	state := claudeDraft(field)
	if hadTurn {
		footer := claudeCSI.ReplaceAllString(strings.Join(lines[end+1:], "\n"), "")
		if strings.Contains(footer, "↓ to manage") {
			return recovery.Background
		}
		if strings.Contains(footer, "esc to interrupt") {
			return recovery.Turn
		}
		width := strings.Count(claudeCSI.ReplaceAllString(lines[end], ""), "─")
		if state == recovery.Resting && !claudeFullFooter(footer, width) {
			return recovery.Unknown
		}
	}
	return state
}

func claudeFullFooter(footer string, width int) bool {
	// At 40 columns Claude can truncate an active-task hint. The complete
	// turn and task hints were observed at 60 columns and above.
	if width < 60 || strings.TrimSpace(footer) == "" {
		return false
	}
	for line := range strings.SplitSeq(footer, "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), "…") {
			return false
		}
	}
	return true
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

type claudeTurnHistory struct {
	start   staffing.MemberStart
	session string
	started time.Time
	path    string
	last    os.FileInfo
	hadTurn bool
}

func claudeHistory(start staffing.MemberStart, session string, started time.Time) TurnHistory {
	return &claudeTurnHistory{start: start, session: session, started: started}
}

func (h *claudeTurnHistory) HadTurn(ctx context.Context) (bool, error) {
	if h.hadTurn {
		return true, nil
	}
	info, err := h.stat(ctx)
	if err != nil {
		h.path, h.last = "", nil
		return false, err
	}
	if h.last != nil && os.SameFile(h.last, info) &&
		info.Size() == h.last.Size() && info.ModTime().Equal(h.last.ModTime()) {
		return false, nil
	}
	rows, err := transcript.ReadClaudeFile(ctx, h.path, h.session)
	if err != nil {
		return false, err
	}
	h.last = info
	h.hadTurn = rows.NoTimestamp != 0 || rows.Malformed != 0 ||
		slices.ContainsFunc(rows.Events, func(e transcript.Event) bool { return !e.At.Before(h.started) })
	return h.hadTurn, nil
}

func (h *claudeTurnHistory) stat(ctx context.Context) (os.FileInfo, error) {
	if h.path == "" {
		projects, err := memberStorage(h.start, "CLAUDE_CONFIG_DIR", ".claude", "projects")
		if err != nil {
			return nil, err
		}
		h.path, err = transcript.FindClaudeFile(ctx, projects, h.session)
		if err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(h.path)
	if err == nil && !info.Mode().IsRegular() {
		err = transcript.ErrFormat
	}
	return info, err
}
