//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedLockBlocksExclusiveWritersUntilAllReadersClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locks", "file")
	first, err := SharedLock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := SharedLock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })

	probe, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = probe.Close() }()
	if !Locked(probe) {
		t.Fatal("two readers did not hold the lock")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if writer, err := TryLock(path); writer != nil || err != nil {
		if writer != nil {
			_ = writer.Close()
		}
		t.Fatalf("lock acquired while another reader held it: %v, %v", writer, err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	writer, err := TryLock(path)
	if writer == nil || err != nil {
		t.Fatalf("lock after both readers closed: %v, %v", writer, err)
	}
	defer func() { _ = writer.Close() }()
	if !Locked(probe) {
		t.Fatal("writer did not hold the lock")
	}
}
