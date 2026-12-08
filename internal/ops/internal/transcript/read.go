// Package transcript reads native session records into timestamped events.
package transcript

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Kind is one of the events displayed to a person reading a session.
type Kind string

// Event kinds distinguish messages from tool calls and their results.
const (
	Received   Kind = "received"
	Sent       Kind = "sent"
	ToolCall   Kind = "tool_call"
	ToolResult Kind = "tool_result"
)

// Event is one native event with an explicit timestamp and allowed content.
type Event struct {
	At   time.Time
	Kind Kind
	Body string
}

// Records holds the events and the number of unreadable rows in one session.
type Records struct {
	Events      []Event
	Malformed   int
	NoTimestamp int
}

// Locations are the roots of the three native stores.
type Locations struct {
	Claude   string
	Codex    string
	OpenCode string
}

// Errors distinguish unsupported references and unreadable storage formats.
var (
	ErrUnsupported = errors.New("unsupported native session reference")
	ErrFormat      = errors.New("unrecognized native session format")
)

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// Read reads only the native session with this exact identifier.
func (l Locations) Read(ctx context.Context, agent, kind, id string) (Records, error) {
	if kind != "id" || id == "" {
		return Records{}, ErrUnsupported
	}
	switch agent {
	case "claude":
		if l.Claude == "" {
			return Records{}, fs.ErrNotExist
		}
		if !uuid.MatchString(id) {
			return Records{}, ErrUnsupported
		}
		return readClaude(ctx, filepath.Join(l.Claude, "projects"), id)
	case "codex":
		if l.Codex == "" {
			return Records{}, fs.ErrNotExist
		}
		if !uuid.MatchString(id) {
			return Records{}, ErrUnsupported
		}
		return readCodex(ctx, l.Codex, id)
	case "opencode":
		if l.OpenCode == "" {
			return Records{}, fs.ErrNotExist
		}
		return readOpenCode(ctx, l.OpenCode, id)
	default:
		return Records{}, ErrUnsupported
	}
}

func (r *Records) event(at time.Time, kind Kind, body string, ok bool) {
	switch {
	case !ok:
		r.Malformed++
	case at.IsZero():
		r.NoTimestamp++
	default:
		r.Events = append(r.Events, Event{At: at, Kind: kind, Body: body})
	}
}

func roleKind(role string) Kind {
	switch role {
	case "user":
		return Received
	case "assistant":
		return Sent
	default:
		return ""
	}
}

func jsonBody(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, true
	}
	return string(raw), true
}

func (r *Records) tool(at time.Time, name string, input json.RawMessage) {
	body, ok := jsonBody(input)
	r.event(at, ToolCall, name+" "+body, name != "" && ok)
}

func timestamp(raw string) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, raw)
	return at
}

// readLines keeps one malformed record from erasing the readable records on
// either side. A session is readable only after its format has been recognized.
func readLines(ctx context.Context, path string, read func([]byte) (bool, error)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	input := bufio.NewReader(file)
	recognized := false
	for ctx.Err() == nil {
		line, err := input.ReadBytes('\n')
		if len(line) != 0 && strings.TrimSpace(string(line)) != "" {
			match, parseErr := read(line)
			if parseErr != nil {
				return parseErr
			}
			recognized = recognized || match
		}
		if errors.Is(err, io.EOF) {
			if !recognized {
				return ErrFormat
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
	return ctx.Err()
}
