package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// These limits may decrease as the corresponding code is retired.
// A package outside this list has a limit of zero.
var productionDeadcodeLimits = map[string]int{
	// B1: Remove each frozen writer after every live state file has the
	// model fields and rollback to a v0.17 writer is no longer needed.
	"internal/recovery/statefile/internal/v017":       23,
	"internal/staffing/statefile/internal/v017":       49,
	"internal/staffing/statefile/internal/legacyname": 2,
	"internal/turntaking/statefile/internal/v017":     42,

	// Test fixtures.
	"internal/app/teststate":        13,
	"internal/rexclient/rexfixture": 3,

	// Packages outside the S4 refactor.
	"internal/apicontract": 6,
	"internal/gycli":       7,
	"internal/options":     9,
	"internal/prose":       1,
	"internal/words":       4,
	"internal/yamledit":    4,
}

func (r *runner) deadcodeGate() error {
	dead, err := r.tool("deadcode")
	if err != nil {
		return err
	}
	out, err := r.output(dead, "-test", "./...")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		fmt.Print(out)
		return errors.New("deadcode found unreachable code")
	}
	out, err = r.output(dead, "-json", "./...")
	if err != nil {
		return err
	}
	return checkProductionDeadcode(out)
}

func checkProductionDeadcode(out string) error {
	var packages []struct {
		Path  string
		Funcs []json.RawMessage
	}
	if err := json.Unmarshal([]byte(out), &packages); err != nil {
		return fmt.Errorf("read deadcode report: %w", err)
	}
	var excess []string
	for _, pkg := range packages {
		path := strings.TrimPrefix(pkg.Path, "github.com/aq2bq/hergy/")
		if count, limit := len(pkg.Funcs), productionDeadcodeLimits[path]; count > limit {
			excess = append(excess, fmt.Sprintf("%s: %d (limit %d)", path, count, limit))
		}
	}
	if len(excess) > 0 {
		slices.Sort(excess)
		return fmt.Errorf("production unreachable functions:\n%s", strings.Join(excess, "\n"))
	}
	return nil
}
