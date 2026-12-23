package transcript

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	var records Records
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
