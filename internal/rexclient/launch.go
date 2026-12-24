package rexclient

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// BlockStart describes the native Rex location and working directory for run.
type BlockStart struct {
	Cwd, Label, Anchor, Window, Direction string
	Share                                 float64
}

// ErrMultipleBlocks means Rex returned no unique block for a placement.
var ErrMultipleBlocks = errors.New("rex run did not return exactly one block")

// StartBlock creates a block with a single-use environment file. Rex sees the
// file's path in the command it launches. The shell removes the file before
// executing the requested program.
func StartBlock(start BlockStart, command []string, env map[string]string,
	run func(string, string, string, string, float64, []string) ([]byte, error)) (rexid.Window, rexid.Block, error) {
	if len(command) == 0 {
		return rexid.Window{}, rexid.Block{}, errors.New("rex program is empty")
	}
	file, err := rexEnvFile(env)
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	placed := false
	defer func() {
		if !placed {
			_ = os.Remove(file)
		}
	}()
	switch start.Direction {
	case "down":
		start.Direction = "below"
	case "up":
		start.Direction = "above"
	}
	program := append([]string{"/bin/sh", "-c", readRexEnv, "hergy-rex", file}, command...)
	raw, err := run(start.Cwd, start.Label, start.Anchor, start.Direction, start.Share, program)
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	window, block, err := readPlacement(raw, start.Window)
	placed = err == nil
	return window, block, err
}

var envKey = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

func rexEnvFile(env map[string]string) (string, error) {
	file, err := os.CreateTemp("", "hergy-rex-env-*")
	if err != nil {
		return "", err
	}
	writeErr := writeRexEnv(file, env)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func writeRexEnv(file *os.File, env map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(env)) {
		if !envKey.MatchString(key) || strings.ContainsRune(env[key], 0) || key == "REX_BLOCK" {
			return fmt.Errorf("invalid Rex environment entry %q", key)
		}
		value := strings.ReplaceAll(env[key], "'", "'\"'\"'")
		if _, err := fmt.Fprintf(file, "%s='%s'\n", key, value); err != nil {
			return err
		}
	}
	return nil
}

const readRexEnv = `set -a
. "$1" || exit 125
set +a
/bin/rm -f -- "$1" || exit 125
shift
exec "$@"`

func readPlacement(raw []byte, window string) (rexid.Window, rexid.Block, error) {
	placed, err := DecodePlacement(raw)
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	if len(placed.Blocks) != 1 {
		return rexid.Window{}, rexid.Block{}, ErrMultipleBlocks
	}
	blockID, err := rexid.ParseBlock(placed.Blocks[0])
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	if placed.Window != "" {
		window = placed.Window
	}
	windowID, err := rexid.ParseWindow(window)
	return windowID, blockID, err
}
