package app

import (
	"bytes"
	"strings"
	"testing"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// TestPrintTurnsLogPrintsTheFileOrSaysThereIsNone covers hergy turns --log.
func TestPrintTurnsLogPrintsTheFileOrSaysThereIsNone(t *testing.T) {
	inJapanese(t)
	path := t.TempDir() + "/demo.log"
	var out bytes.Buffer
	if err := printTurnsLog("demo", path, &out); err != nil || !strings.Contains(out.String(), "has no watcher log yet") {
		t.Fatalf("missing log: %q, %v", out.String(), err)
	}
	out.Reset()
	f, err := turnfile.OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("21:29:11 dev → 人間\n")
	_ = f.Close()
	if err := printTurnsLog("demo", path, &out); err != nil || out.String() != "21:29:11 dev → 人間\n" {
		t.Fatalf("log = %q, %v", out.String(), err)
	}
}
