// Package transcript reads native session records into timestamped events.
package transcript

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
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
	// Precision is one tick of a truncated timestamp. Zero means exact.
	Precision time.Duration
}

// Errors distinguish unsupported references and unreadable storage formats.
var (
	ErrUnsupported = errors.New("unsupported native session reference")
	ErrFormat      = errors.New("unrecognized native session format")
)

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// IsUUID checks a native identifier before it can be used as a file name.
func IsUUID(id string) bool { return uuid.MatchString(id) }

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
	return scanLines(ctx, file, read)
}

func scanLines(ctx context.Context, source io.Reader, read func([]byte) (bool, error)) error {
	input := bufio.NewReader(source)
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
