package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ReadClaude reads a session from its native Claude store.
func ReadClaude(ctx context.Context, root, id string) (Records, error) {
	if id == "" {
		return Records{}, ErrUnsupported
	}
	if root == "" {
		return Records{}, fs.ErrNotExist
	}
	if !IsUUID(id) {
		return Records{}, ErrUnsupported
	}
	return readClaude(ctx, filepath.Join(root, "projects"), id)
}

func readClaude(ctx context.Context, projects, id string) (Records, error) {
	dirs, err := os.ReadDir(projects)
	if err != nil {
		return Records{}, err
	}
	var path string
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return Records{}, err
		}
		if !dir.IsDir() {
			continue
		}
		candidate := filepath.Join(projects, dir.Name(), id+".jsonl")
		info, err := os.Lstat(candidate)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return Records{}, err
		case !info.Mode().IsRegular():
			continue
		case path != "":
			return Records{}, ErrFormat
		}
		path = candidate
	}
	if path == "" {
		return Records{}, fs.ErrNotExist
	}
	var records Records
	err = readLines(ctx, path, func(raw []byte) (bool, error) { return readClaudeLine(&records, id, raw), nil })
	return records, err
}

type claudeLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	SessionID string `json:"sessionId"`
	Message   struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type    string          `json:"type"`
	Text    *string         `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
}

func readClaudeLine(records *Records, id string, raw []byte) bool {
	var line claudeLine
	if json.Unmarshal(raw, &line) != nil || line.Type == "" {
		records.Malformed++
		return false
	}
	kind := roleKind(line.Type)
	if kind == "" {
		// Metadata and api-request-blob may repeat content. The user and
		// assistant records are the only source of conversation events.
		return line.SessionID == id
	}
	if line.SessionID != id {
		records.Malformed++
		return false
	}
	at := timestamp(line.Timestamp)
	var text string
	var blocks []claudeBlock
	switch {
	case len(line.Message.Content) == 0 || string(line.Message.Content) == "null":
		records.Malformed++
	case json.Unmarshal(line.Message.Content, &text) == nil:
		records.event(at, kind, text, true)
	case json.Unmarshal(line.Message.Content, &blocks) == nil:
		for _, block := range blocks {
			readClaudeBlock(records, kind, at, block)
		}
	default:
		records.Malformed++
	}
	return true
}

func readClaudeBlock(records *Records, kind Kind, at time.Time, block claudeBlock) {
	switch block.Type {
	case "text":
		if block.Text == nil {
			records.Malformed++
			return
		}
		records.event(at, kind, *block.Text, true)
	case "tool_use", "server_tool_use":
		records.tool(at, block.Name, block.Input)
	case "tool_result", "web_search_tool_result", "web_fetch_tool_result":
		body, ok := jsonBody(block.Content)
		records.event(at, ToolResult, body, ok)
	case "":
		records.Malformed++
	}
}
