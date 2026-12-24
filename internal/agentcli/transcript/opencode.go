package transcript

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"time"

	_ "modernc.org/sqlite" // The driver opens the native store read-only without cgo.
)

// ReadOpenCode reads a session from its native OpenCode store.
func ReadOpenCode(ctx context.Context, path, id string) (Records, error) {
	if id == "" {
		return Records{}, ErrUnsupported
	}
	if path == "" {
		return Records{}, fs.ErrNotExist
	}
	return readOpenCode(ctx, path, id)
}

func readOpenCode(ctx context.Context, path, id string) (Records, error) {
	if _, err := os.Stat(path); err != nil {
		return Records{}, err
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return Records{}, err
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Records{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var v2, legacy bool
	if err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'session_v2'),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'session')`).Scan(&v2, &legacy); err != nil {
		return Records{}, errors.Join(ErrFormat, err)
	}
	var exists bool
	if v2 {
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM session_v2 WHERE id = ?)`, id).Scan(&exists); err != nil {
			return Records{}, errors.Join(ErrFormat, err)
		}
		if exists {
			return readOpenCodeV2(ctx, tx, id)
		}
	}
	if !legacy {
		return Records{}, fs.ErrNotExist
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM session WHERE id = ?)`, id).Scan(&exists); err != nil {
		return Records{}, errors.Join(ErrFormat, err)
	}
	if !exists {
		return Records{}, fs.ErrNotExist
	}
	return readOpenCodeParts(ctx, tx, id)
}

func readOpenCodeParts(ctx context.Context, tx *sql.Tx, id string) (Records, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT p.time_created, p.data, m.data
		FROM part AS p LEFT JOIN message AS m ON m.id = p.message_id AND m.session_id = p.session_id
		WHERE p.session_id = ? ORDER BY p.time_created, p.id`, id)
	if err != nil {
		return Records{}, errors.Join(ErrFormat, err)
	}
	defer func() { _ = rows.Close() }()
	var records Records
	for rows.Next() {
		var created sql.NullInt64
		var raw, message []byte
		if err := rows.Scan(&created, &raw, &message); err != nil {
			records.Malformed++
			continue
		}
		readOpenCodePart(&records, millis(created.Int64), raw, message)
	}
	return records, rows.Err()
}

type partTime struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

type openCodePart struct {
	Type  string   `json:"type"`
	Text  *string  `json:"text"`
	Tool  string   `json:"tool"`
	Time  partTime `json:"time"`
	State struct {
		Status string          `json:"status"`
		Input  json.RawMessage `json:"input"`
		Output *string         `json:"output"`
		Error  *string         `json:"error"`
		Time   partTime        `json:"time"`
	} `json:"state"`
}

func readOpenCodePart(records *Records, created time.Time, raw, message []byte) {
	var part openCodePart
	if json.Unmarshal(raw, &part) != nil || part.Type == "" {
		records.Malformed++
		return
	}
	switch part.Type {
	case "text":
		var msg struct {
			Role string `json:"role"`
		}
		if json.Unmarshal(message, &msg) != nil || roleKind(msg.Role) == "" || part.Text == nil {
			records.Malformed++
			return
		}
		records.event(partAt(part.Time.Start, created), roleKind(msg.Role), *part.Text, true)
	case "tool":
		readOpenCodeTool(records, created, part)
	}
}

func readOpenCodeTool(records *Records, created time.Time, part openCodePart) {
	records.tool(partAt(part.State.Time.Start, created), part.Tool, part.State.Input)
	var result *string
	switch part.State.Status {
	case "completed":
		result = part.State.Output
	case "error":
		result = part.State.Error
	case "pending", "running":
		return
	default:
		records.Malformed++
		return
	}
	if result == nil {
		records.Malformed++
		return
	}
	records.event(millis(part.State.Time.End), ToolResult, *result, true)
}

func partAt(precise int64, created time.Time) time.Time {
	if precise > 0 {
		return millis(precise)
	}
	return created
}

func millis(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(value)
}
