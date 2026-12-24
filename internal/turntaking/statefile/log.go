package statefile

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// OpenLog opens the watcher's log for appending.
func OpenLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// CopyLog writes the recorded log, reporting whether there was a file.
func CopyLog(path string, out io.Writer) (bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = out.Write(raw)
	return true, err
}

// StampLog prefixes each line with the time the line starts.
func StampLog(out io.Writer, clock func() time.Time) io.Writer {
	return &stampWriter{out: out, clock: clock}
}

// stampWriter writes the watcher's sentences to the log with the time each
// line began.
type stampWriter struct {
	out     io.Writer
	clock   func() time.Time
	midline bool
}

func (s *stampWriter) Write(p []byte) (int, error) {
	text := string(p)
	var sb strings.Builder
	for len(text) > 0 {
		if !s.midline {
			sb.WriteString(s.clock().Format("15:04:05") + " ")
			s.midline = true
		}
		i := strings.IndexByte(text, '\n')
		if i < 0 {
			sb.WriteString(text)
			break
		}
		sb.WriteString(text[:i+1])
		s.midline = false
		text = text[i+1:]
	}
	if _, err := io.WriteString(s.out, sb.String()); err != nil {
		return 0, err
	}
	return len(p), nil
}
