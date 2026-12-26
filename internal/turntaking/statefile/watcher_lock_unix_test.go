//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"golang.org/x/sys/unix"
)

func TestWatcherLockTracksAllWatchers(t *testing.T) {
	dir := t.TempDir()
	teamInstance, _ := name.ParseInstanceName("demo")
	hold := func() *os.File {
		t.Helper()
		f, err := HoldWatcher(dir, teamInstance)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	closeWatcher := func(f *os.File) {
		t.Helper()
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	wantWatching := func(want bool) {
		t.Helper()
		if got := Watching(dir, teamInstance); got != want {
			t.Fatalf("Watching = %v, want %v", got, want)
		}
	}
	canShare := func() {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(dir, "turns", "demo.watcher.lock"), os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		if err := unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB); err != nil {
			t.Fatalf("a watcher could not get a shared lock after the probe: %v", err)
		}
	}

	first := hold()
	wantWatching(true)
	canShare()
	second := hold()
	closeWatcher(first)
	wantWatching(true)
	closeWatcher(second)
	wantWatching(false)
	canShare()
}

func TestWatchingDoesNotCreateMissingLock(t *testing.T) {
	dir := t.TempDir()
	teamInstance, _ := name.ParseInstanceName("demo")
	if Watching(dir, teamInstance) {
		t.Fatal("reported a watcher without a lock file")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("watcher probe changed the state directory: %v, %v", entries, err)
	}
}
