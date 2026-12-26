//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

func TestWatcherPanesUsesOnlyLiveMarkersWithoutReplacingOtherWatchers(t *testing.T) {
	dir := t.TempDir()
	teamInstance, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := HoldWatcher(dir, teamInstance)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = shared.Close() }()
	if got := WatcherPanes(dir, teamInstance); len(got) != 0 {
		t.Fatalf("a watcher from an older version acquired a location: %v", got)
	}
	first := watcherTestBlock(t, "block:11111111-1111-4111-8111-111111111111")
	second := watcherTestBlock(t, "block:22222222-2222-4222-8222-222222222222")
	stale := watcherTestBlock(t, "block:33333333-3333-4333-8333-333333333333")
	firstClose := HoldWatcherPane(dir, teamInstance, first)
	t.Cleanup(firstClose)
	secondClose := HoldWatcherPane(dir, teamInstance, second)
	t.Cleanup(secondClose)

	pid := os.Getpid()
	dirOnDisk := filepath.Join(dir, "turns", "demo.watcher-panes")
	marker := filepath.Join(dirOnDisk, strconv.Itoa(pid)+"."+first.String())
	if info, err := os.Stat(marker); err != nil || info.Size() != 0 {
		t.Fatalf("empty watcher marker at %s: %+v, %v", marker, info, err)
	}
	stalePath := filepath.Join(dirOnDisk, strconv.Itoa(pid)+"."+stale.String())
	if err := os.WriteFile(stalePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	want := []WatcherPane{{PID: pid, Block: first}, {PID: pid, Block: second}}
	if got := WatcherPanes(dir, teamInstance); !slices.Equal(got, want) {
		t.Fatalf("watcher panes = %v, want %v", got, want)
	}
	firstClose()
	if got := WatcherPanes(dir, teamInstance); !slices.Equal(got, want[1:]) {
		t.Fatalf("closing one watcher changed the other: %v", got)
	}
}

func watcherTestBlock(t *testing.T, text string) rexid.Block {
	t.Helper()
	block, err := rexid.ParseBlock(text)
	if err != nil {
		t.Fatal(err)
	}
	return block
}
