//go:build !darwin && !linux

package sessionlog

import (
	"errors"
	"os"
)

func lock(*os.File) error {
	return errors.New("session log locking is supported on macOS and Linux")
}
