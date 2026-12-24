package statefile

import (
	"bytes"
	"testing"
	"time"
)

// TestStampWriterDatesEachLine: the log gets the time a line began, once per
// line, whatever the writes were cut into.
func TestStampWriterDatesEachLine(t *testing.T) {
	var out bytes.Buffer
	at := time.Date(2026, 11, 9, 21, 29, 11, 0, time.Local)
	w := StampLog(&out, func() time.Time { return at })
	_, _ = w.Write([]byte("dev → "))
	at = at.Add(time.Second)
	_, _ = w.Write([]byte("人間: 渡りました\nlead は"))
	at = at.Add(time.Second)
	_, _ = w.Write([]byte("止まりました\n"))
	if want := "21:29:11 dev → 人間: 渡りました\n21:29:12 lead は止まりました\n"; out.String() != want {
		t.Errorf("log = %q, want %q", out.String(), want)
	}
}
