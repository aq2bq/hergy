package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

func waitTurnFile(t *testing.T, files *turnFiles, path string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("no notification for %s", path)
		case err := <-files.Errors:
			t.Fatal(err)
		case event := <-files.Events:
			if files.changed(event) && (event.Name == path || filepath.Dir(event.Name) == path) {
				return
			}
		}
	}
}

func TestRexTurnRecordWithSignalBeforeOrAfterStatus(t *testing.T) {
	var want string
	for _, signalFirst := range []bool{false, true} {
		f := newTurnsFixture(t)
		a := f.register(t)
		registration := filepath.Join(t.TempDir(), "demo.json")
		files, err := watchTurnFiles(registration, f.w.signals, f.w.tells)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = files.Close() })
		f.set("demo-lead", "working", 0)
		f.w.tick()
		f.tell(t, turns.Human)
		waitTurnFile(t, files, f.w.tells)
		f.w.tick()
		stop := func() {
			f.set("demo-lead", "done", 0)
			f.w.tick()
		}
		if !signalFirst {
			stop()
		}
		if err := turns.WriteSignal(f.w.signals, turns.Signal{Member: "lead", At: f.now, Text: "done", Source: "codex", Generation: f.w.generation.String(), Attempt: a.ID, Block: a.BlockID}); err != nil {
			t.Fatal(err)
		}
		waitTurnFile(t, files, f.w.signals)
		f.w.tick()
		if signalFirst {
			stop()
		}
		if f.w.display().Holder != turns.Human || !strings.Contains(f.out.String(), "codex") {
			t.Fatalf("turn not handed to human: %+v\n%s", f.w.display(), f.out)
		}
		if signalFirst && f.out.String() != want {
			t.Fatalf("signal-first log = %q, status-first log = %q", f.out, want)
		}
		want = f.out.String()
	}
}

func TestRexTurnFilesDetectAtomicPlacement(t *testing.T) {
	root := t.TempDir()
	registration := filepath.Join(root, "demo.json")
	files, err := watchTurnFiles(registration)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = files.Close() }()
	temp := filepath.Join(root, ".registration")
	if err := os.WriteFile(temp, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(temp, registration); err != nil {
		t.Fatal(err)
	}
	waitTurnFile(t, files, registration)
}
