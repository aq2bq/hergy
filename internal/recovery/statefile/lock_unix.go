//go:build darwin || linux

package statefile

import (
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/statefile"
)

// TryLock returns a file that holds the machine's restart lock until closed.
// A nil file with no error means another watcher owns the lock.
func TryLock(dir string) (*os.File, error) {
	return statefile.TryLock(filepath.Join(dir, "restart.lock"))
}
