//go:build darwin || linux

package statefile

import (
	"path/filepath"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	atomicfile "github.com/aq2bq/hergy/internal/statefile"
)

// The lock inode survives End and Begin. Locking the JSON inode would lose the
// lock on rename; unlinking a lock file would let a second writer pass it.
func (s Store) locked(name domainname.InstanceName, change func() error) error {
	if _, err := domainname.ParseInstanceName(name.String()); err != nil {
		return err
	}
	file, err := atomicfile.Lock(filepath.Join(s.dir, ".locks", name.String()))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return change()
}
