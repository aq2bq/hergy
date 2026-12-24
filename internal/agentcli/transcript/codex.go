package transcript

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"time"
)

// ReadCodex reads a session from its native Codex store.
func ReadCodex(ctx context.Context, root, id string) (Records, error) {
	if id == "" {
		return Records{}, ErrUnsupported
	}
	if root == "" {
		return Records{}, fs.ErrNotExist
	}
	if !IsUUID(id) {
		return Records{}, ErrUnsupported
	}
	return readCodex(ctx, root, id)
}

func readCodex(ctx context.Context, root, id string) (Records, error) {
	path, err := codexPath(ctx, root, id)
	if err != nil {
		return Records{}, err
	}
	var records Records
	matched := false
	err = readLines(ctx, path, func(raw []byte) (bool, error) {
		var line codexLine
		parseErr := json.Unmarshal(raw, &line)
		if !matched {
			var meta struct {
				ID string `json:"id"`
			}
			if parseErr != nil || line.Type != "session_meta" || json.Unmarshal(line.Payload, &meta) != nil || meta.ID != id {
				return false, ErrFormat
			}
			matched = true
			return true, nil
		}
		if parseErr != nil || line.Type == "" {
			records.Malformed++
			return true, nil
		}
		if line.Type == "response_item" {
			readCodexItem(&records, timestamp(line.Timestamp), line.Payload)
		}
		return true, nil
	})
	return records, err
}

func codexPath(ctx context.Context, root, id string) (string, error) {
	var path string
	for _, dir := range []string{"sessions", "archived_sessions"} {
		base := filepath.Join(root, dir)
		err := filepath.WalkDir(base, func(candidate string, entry fs.DirEntry, err error) error {
			if cancelled := ctx.Err(); cancelled != nil {
				return cancelled
			}
			if errors.Is(err, fs.ErrNotExist) && candidate == base {
				return nil
			}
			if err != nil {
				return err
			}
			if !entry.Type().IsRegular() || !CodexRolloutMatches(entry.Name(), id) {
				return nil
			}
			if path != "" {
				return ErrFormat
			}
			path = candidate
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	if path == "" {
		return "", fs.ErrNotExist
	}
	return path, nil
}

// CodexRolloutMatches identifies a Codex rollout filename for this session.
func CodexRolloutMatches(filename, id string) bool {
	return strings.HasPrefix(filename, "rollout-") && strings.HasSuffix(filename, "-"+id+".jsonl")
}

type codexLine struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

type codexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	Content   json.RawMessage `json:"content"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	Output    json.RawMessage `json:"output"`
	Action    json.RawMessage `json:"action"`
	Tools     json.RawMessage `json:"tools"`
	Prompt    *string         `json:"revised_prompt"`
	Result    *string         `json:"result"`
}

func readCodexItem(records *Records, at time.Time, raw json.RawMessage) {
	var item codexItem
	if json.Unmarshal(raw, &item) != nil || item.Type == "" {
		records.Malformed++
		return
	}
	switch item.Type {
	case "message":
		readCodexMessage(records, at, roleKind(item.Role), item.Content)
	case "function_call":
		records.tool(at, item.Name, item.Arguments)
	case "custom_tool_call", "mcp_tool_call":
		records.tool(at, item.Name, item.Input)
	case "local_shell_call", "web_search_call":
		records.tool(at, item.Type, item.Action)
	case "tool_search_call":
		records.tool(at, item.Type, item.Arguments)
	case "function_call_output", "custom_tool_call_output", "mcp_tool_call_output":
		body, ok := jsonBody(item.Output)
		records.event(at, ToolResult, body, ok)
	case "tool_search_output":
		body, ok := jsonBody(item.Tools)
		records.event(at, ToolResult, body, ok)
	case "image_generation_call":
		if item.Prompt != nil {
			records.event(at, ToolCall, item.Type+" "+*item.Prompt, true)
		}
		if item.Result != nil {
			records.event(at, ToolResult, *item.Result, true)
		}
	}
}

func readCodexMessage(records *Records, at time.Time, kind Kind, raw json.RawMessage) {
	if kind == "" {
		return
	}
	var content []struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	if json.Unmarshal(raw, &content) != nil || content == nil {
		records.Malformed++
		return
	}
	for _, part := range content {
		switch part.Type {
		case "input_text", "output_text":
			if part.Text == nil {
				records.Malformed++
				continue
			}
			records.event(at, kind, *part.Text, true)
		case "":
			records.Malformed++
		}
	}
}
