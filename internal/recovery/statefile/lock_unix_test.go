//go:build darwin || linux

package statefile

import "testing"

func TestRecoveryLockAcrossWatchers(t *testing.T) {
	dir := t.TempDir()
	first, err := TryLock(dir)
	if err != nil || first == nil {
		t.Fatalf("first watcher: %v, %v", first, err)
	}
	defer func() { _ = first.Close() }()
	if second, err := TryLock(dir); err != nil || second != nil {
		t.Fatalf("second watcher acquired an occupied lock: %v, %v", second, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := TryLock(dir)
	if err != nil || second == nil {
		t.Fatalf("second watcher after release: %v, %v", second, err)
	}
	defer func() { _ = second.Close() }()
}
