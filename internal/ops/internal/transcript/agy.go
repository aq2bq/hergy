package transcript

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type agyLine struct {
	Type      string `json:"type"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	Content   string `json:"content"`
	ToolCalls []struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"tool_calls"`
}

// ReadAgy reads the native JSONL transcript of exactly one conversation.
func ReadAgy(ctx context.Context, brain, id string) (Records, error) {
	records := Records{Precision: time.Second}
	err := scanAgy(ctx, brain, id, func(row agyLine, valid bool) bool {
		if !valid {
			records.Malformed++
			return false
		}
		return row.record(&records)
	})
	return records, err
}

func (row agyLine) record(records *Records) bool {
	at := timestamp(row.CreatedAt)
	switch row.Type {
	case "USER_INPUT":
		_, body, start := strings.Cut(row.Content, "<USER_REQUEST>\n")
		request, _, end := strings.Cut(body, "\n</USER_REQUEST>")
		records.event(at, Received, request, start && end)
	case "PLANNER_RESPONSE":
		if row.Content != "" {
			records.event(at, Sent, row.Content, true)
		}
		for _, call := range row.ToolCalls {
			records.tool(at, call.Name, call.Args)
		}
	case "GENERIC":
		if row.Status == "DONE" && row.Content != "" {
			records.event(at, ToolResult, row.Content, true)
		}
	case "SYSTEM_MESSAGE":
	default:
		return false
	}
	return true
}

func scanAgy(ctx context.Context, brain, id string, visit func(agyLine, bool) bool) error {
	if !IsUUID(id) {
		return ErrUnsupported
	}
	if brain == "" {
		return fs.ErrNotExist
	}
	root, err := os.OpenRoot(brain)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	path := filepath.Join(id, ".system_generated", "logs", "transcript_full.jsonl")
	info, err := root.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrFormat
	}
	file, err := root.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return scanLines(ctx, file, func(raw []byte) (bool, error) {
		var row agyLine
		err := json.Unmarshal(raw, &row)
		return visit(row, err == nil), nil
	})
}

// LastAgyReply reads the last planner response following the last user input.
// An unreadable line can hide a newer input, so it invalidates the reply until
// another input is seen.
func LastAgyReply(ctx context.Context, brain, id string) (string, error) {
	var reply string
	var hasInput bool
	err := scanAgy(ctx, brain, id, func(row agyLine, valid bool) bool {
		switch {
		case !valid:
			hasInput, reply = false, ""
		case row.Type == "USER_INPUT":
			hasInput, reply = true, ""
		case row.Type == "PLANNER_RESPONSE" && hasInput:
			reply = row.Content
		}
		return valid
	})
	return reply, err
}
