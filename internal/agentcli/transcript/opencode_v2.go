package transcript

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func readOpenCodeV2(ctx context.Context, tx *sql.Tx, id string) (Records, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH messages AS (
			SELECT id, seq, type, time_created, data FROM session_message WHERE session_id = ?
		)
		SELECT 1 AS message, m.seq, -1 AS ordinal, m.type, m.time_created, m.data
		FROM messages AS m
		WHERE m.type = 'user' OR (m.type = 'assistant' AND NOT EXISTS (
			SELECT 1 FROM session_part AS p WHERE p.session_id = ? AND p.message_id = m.id
		))
		UNION ALL
		SELECT 0, m.seq, p.ordinal, p.type, p.time_created, p.data
		FROM session_part AS p JOIN messages AS m ON p.message_id = m.id
		WHERE p.session_id = ? AND m.type = 'assistant' AND p.type IN ('text', 'tool')
		ORDER BY seq, ordinal`, id, id, id)
	if err != nil {
		return Records{}, errors.Join(ErrFormat, err)
	}
	defer func() { _ = rows.Close() }()
	var records Records
	for rows.Next() {
		var message bool
		var seq, ordinal int
		var kind string
		var created sql.NullInt64
		var raw []byte
		if err := rows.Scan(&message, &seq, &ordinal, &kind, &created, &raw); err != nil || kind == "" {
			records.Malformed++
			continue
		}
		at := millis(created.Int64)
		if message {
			readOpenCodeV2Message(&records, kind, at, raw)
		} else {
			readOpenCodeV2Part(&records, kind, at, raw)
		}
	}
	return records, rows.Err()
}

func readOpenCodeV2Message(records *Records, kind string, at time.Time, raw []byte) {
	var message *struct {
		Text    *string           `json:"text"`
		Files   json.RawMessage   `json:"files"`
		Content []json.RawMessage `json:"content"`
		Time    struct {
			Created int64 `json:"created"`
		} `json:"time"`
	}
	if json.Unmarshal(raw, &message) != nil || message == nil {
		records.Malformed++
		return
	}
	if at.IsZero() {
		at = millis(message.Time.Created)
	}
	if kind == "user" {
		if message.Text == nil {
			records.Malformed++
			return
		}
		body := *message.Text
		if message.Files == nil {
			// The V1 import stores the serialized string inside text and
			// omits files. New user messages have files, even when empty.
			var imported string
			if strings.HasPrefix(body, `"`) && json.Unmarshal([]byte(body), &imported) == nil {
				body = imported
			}
		}
		records.event(at, Received, body, true)
		return
	}
	// Imported assistant parts are inline; new messages keep them in session_part.
	for _, part := range message.Content {
		readOpenCodeV2Part(records, "", at, part)
	}
}

type openCodeV2Part struct {
	Type string  `json:"type"`
	Text *string `json:"text"`
	Name string  `json:"name"`
	Time struct {
		Created   int64 `json:"created"`
		Ran       int64 `json:"ran"`
		Completed int64 `json:"completed"`
	} `json:"time"`
	State struct {
		Status  string           `json:"status"`
		Input   json.RawMessage  `json:"input"`
		Content []openCodeV2Text `json:"content"`
		Error   struct {
			Message *string `json:"message"`
		} `json:"error"`
	} `json:"state"`
}

type openCodeV2Text struct {
	Type string  `json:"type"`
	Text *string `json:"text"`
}

func readOpenCodeV2Part(records *Records, expected string, at time.Time, raw []byte) {
	var part openCodeV2Part
	if json.Unmarshal(raw, &part) != nil || part.Type == "" || (expected != "" && part.Type != expected) {
		records.Malformed++
		return
	}
	at = partAt(part.Time.Created, at)
	switch part.Type {
	case "text":
		if part.Text == nil {
			records.Malformed++
			return
		}
		records.event(at, Sent, *part.Text, true)
	case "tool":
		readOpenCodeV2Tool(records, at, part)
	}
}

func readOpenCodeV2Tool(records *Records, at time.Time, part openCodeV2Part) {
	if part.State.Status == "streaming" {
		return // The native tool arguments are still being assembled.
	}
	records.tool(partAt(part.Time.Ran, at), part.Name, part.State.Input)
	end := millis(part.Time.Completed)
	switch part.State.Status {
	case "completed":
		var text []string
		for _, block := range part.State.Content {
			if block.Type == "file" {
				continue
			}
			if block.Type != "text" || block.Text == nil {
				records.Malformed++
				return
			}
			text = append(text, *block.Text)
		}
		records.event(end, ToolResult, strings.Join(text, "\n"), len(part.State.Content) != 0)
	case "error":
		if part.State.Error.Message == nil {
			records.Malformed++
			return
		}
		records.event(end, ToolResult, *part.State.Error.Message, true)
	case "running":
	default:
		records.Malformed++
	}
}
