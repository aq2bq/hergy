package sessionlog

import (
	"path/filepath"

	"github.com/aq2bq/hergy/internal/statefile"
)

// Open reads this machine's team instance session histories.
func Open() (Log, error) {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return Log{}, err
	}
	return At(filepath.Join(dir, "sessions")), nil
}
