//go:build darwin || linux

package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Lock acquires a blocking exclusive advisory lock on a stable path. Keep the
// lock file in place after closing the returned file so each writer shares its
// inode even when the protected file is replaced by rename.
func Lock(path string) (*os.File, error) {
	return openLock(path, syscall.LOCK_EX)
}

// SharedLock acquires a blocking shared advisory lock on a stable path.
func SharedLock(path string) (*os.File, error) {
	return openLock(path, syscall.LOCK_SH)
}

// TryLock acquires an exclusive lock without waiting. A nil file and nil error
// means another process holds the lock.
func TryLock(path string) (*os.File, error) {
	f, err := openLock(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, nil
	}
	return f, err
}

// Locked reports whether another process holds an advisory lock on the open
// file. On success without contention, the caller closes the file as usual.
func Locked(file *os.File) bool {
	return errors.Is(syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

func openLock(path string, mode int) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), mode); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
