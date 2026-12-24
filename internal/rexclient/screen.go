package rexclient

import (
	"errors"
	"strings"
)

// ErrScreenChanged means the captured text could not be read as one observation.
var ErrScreenChanged = errors.New("rex placement changed")

// Format reads the native screen as text.
func Format(call func(string, any, any) error, current func() bool) (string, error) {
	return FormatAs(call, current, "text")
}

// FormatAs reads all chunks of one screen in the requested native format.
func FormatAs(call func(string, any, any) error, current func() bool, format string) (string, error) {
	const maxBytes = 960 * 1024
	var first struct {
		Content string
		ID      *uint64
	}
	err := call("format", map[string]any{"format": format, "trim": true, "unwrap": format == "text", "max_bytes": maxBytes}, &first)
	if err != nil {
		return "", err
	}
	if !current() {
		return "", ErrScreenChanged
	}
	if first.ID == nil {
		return captureLineEnding(first.Content), nil
	}
	var text strings.Builder
	text.WriteString(first.Content)
	id := *first.ID
	for {
		var chunk struct {
			Data string
			ID   uint64
			EOF  bool
		}
		err := call("blob_read", map[string]any{"id": id, "offset": text.Len(), "max_bytes": maxBytes}, &chunk)
		if err != nil {
			return "", err
		}
		if !current() || chunk.ID != id || (chunk.Data == "" && !chunk.EOF) {
			return "", ErrScreenChanged
		}
		text.WriteString(chunk.Data)
		if chunk.EOF {
			return captureLineEnding(text.String()), nil
		}
	}
}

// The legacy rex capture command ensures a final newline in its stdout.
func captureLineEnding(text string) string {
	if strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}
