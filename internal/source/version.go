package source

import "os"

// SameVersion identifies the same file contents across two observations.
// Checking identity also detects a replacement with the same size and mtime.
func SameVersion(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Size() == b.Size() &&
		a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode() && os.SameFile(a, b)
}
