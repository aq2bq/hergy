// Package gycli runs the gy binary and decodes responses from the project's
// ledger. HERGY_GY can select another executable.
package gycli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// configName is the file that marks a project as using gy.
const configName = "gy.toml"

// CLI calls one gy binary against one project's ledger.
type CLI struct {
	// Dir is the project root: gy reads the gy.toml there.
	Dir string
	// Bin is the executable, gy, or the HERGY_GY override.
	Bin string
}

// open is the gy binary of one project, and whether this project uses gy at all:
// the HERGY_GY override or gy on PATH, and a gy.toml at dir. ok is false when
// either is missing, which is no gy here rather than an error.
//
// A HERGY_GY that is not a file is no gy either: a binary that is not there
// cannot have been read, so it is the same as a machine with no gy.
func open(dir string) (CLI, bool) {
	bin := os.Getenv("HERGY_GY")
	if bin == "" {
		found, err := exec.LookPath("gy")
		if err != nil {
			return CLI{}, false
		}
		bin = found
	} else if !isFile(bin) {
		return CLI{}, false
	}
	if !isFile(filepath.Join(dir, configName)) {
		return CLI{}, false
	}
	return CLI{Dir: dir, Bin: bin}, true
}

// Write is one write the ledger holds, as `gy list --since` writes it: who
// wrote, about which node, and why. The first two words of why name the write
// ("req approve r-1c42"), which is what a team template's ledger: rules speak
// of (spec-ledger).
type Write struct {
	Actor string
	Node  string
	Why   string
}

// Ledger reads one project's ledger, the whole of it. It is the one place the
// ledger check goes through the gy binary, so the tests can substitute a fake gy
// with HERGY_GY (spec-ledger: テストでは gycli を差し替える).
type Ledger struct{ cli CLI }

// OpenLedger is the ledger of one project, and whether this project has one: a
// project with no gy.toml, a machine with no gy on PATH, or a HERGY_GY that is
// not a file, is no ledger here, told apart from a gy that is there and cannot be
// read (whose reads return the error).
func OpenLedger(dir string) (Ledger, bool) {
	cli, ok := open(dir)
	if !ok {
		return Ledger{}, false
	}
	return Ledger{cli: cli}, true
}

// Writes reads every write of the ledger, oldest first (`gy list --since 0`). A
// write with no writer or no why is not one the rules can judge, so it is
// skipped.
func (l Ledger) Writes() ([]Write, error) {
	var rows []writeRow
	out, err := l.cli.capture("list", "--since", "0", "--json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, err
	}
	writes := make([]Write, 0, len(rows))
	for _, row := range rows {
		if row.Actor == "" || row.Why == "" {
			continue
		}
		writes = append(writes, Write(row))
	}
	return writes, nil
}

// Decider reads one question's decider (`gy show <id>`).
func (l Ledger) Decider(node string) (string, error) {
	var rows []struct {
		Data struct {
			Question struct {
				Decider string `json:"decider"`
			} `json:"Question"`
		} `json:"data"`
	}
	out, err := l.cli.capture("show", node, "--json")
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", nil
	}
	return rows[0].Data.Question.Decider, nil
}

// writeRow is one write as `gy list --since` writes it: who wrote, about which
// node, and why.
type writeRow struct {
	Actor string `json:"actor"`
	Node  string `json:"node"`
	Why   string `json:"why"`
}

// capture runs one gy command in the project's directory and returns its stdout.
func (c CLI) capture(args ...string) (string, error) {
	cmd := exec.Command(c.Bin, args...) //nolint:gosec // G204: c.Bin is gy and args are the fixed subcommands this package builds
	cmd.Dir = c.Dir
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		reason := strings.TrimSpace(errBuf.String())
		if reason == "" {
			reason = err.Error()
		}
		return "", gyError{args: args, reason: reason}
	}
	return out.String(), nil
}

// gyError is one failed gy call: the subcommand and what gy said.
type gyError struct {
	args   []string
	reason string
}

func (e gyError) Error() string {
	return "gy " + strings.Join(e.args, " ") + ": " + e.reason
}

// isFile reports whether a path is a regular file.
func isFile(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // G703: path is HERGY_GY or the gy hergy found, not a path the request chose
	return err == nil && !info.IsDir()
}
