package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The v0.17 packages keep their frozen writers until live state files have the
// model fields and rollback to a v0.17 writer is no longer needed.
var productionDeadcodeFrozenPackages = map[string]bool{
	"internal/recovery/statefile/internal/v017":   true,
	"internal/staffing/statefile/internal/v017":   true,
	"internal/turntaking/statefile/internal/v017": true,
}

// These functions are reachable from tests or retained for compatibility.
var productionDeadcodeAllowlist = map[string][]string{
	"internal/apicontract": {
		"Checker.Failures",
		"Checker.Report",
		"Checker.Wrap",
		"Checker.fail",
		"NewChecker",
		"Spec",
	},
	"internal/app/teststate": {
		"Hire",
		"LaunchStatus",
		"PlaceRex",
		"RexLaunch",
		"Write",
		"launchBlockReply",
		"launchFile",
		"launchReply",
		"launchView",
		"launchWindowSession",
		"requireStateHome",
		"sessionID",
		"traceLaunchCapture",
	},
	"internal/options": {
		"Commands",
		"Flags",
		"Help.kind",
		"Invocation.ParsedLanguage",
		"OwnFlags",
	},
	"internal/rexclient/rexfixture": {
		"RexRequest.Args",
		"RexRequest.Result",
		"RexSocket",
	},
	"internal/staffing/statefile/internal/legacyname": {
		"ParseDefinitionName",
		"ParseTeamName",
	},
	"internal/words": {
		"GeneratedLocaleKey",
		"Labels",
		"Rules",
		"Terms",
	},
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
	return checkProductionDeadcode(out, productionDeadcodeAllowlist)
}

func checkProductionDeadcode(out string, allowlist map[string][]string) error {
	var packages []struct {
		Path  string
		Funcs []struct{ Name string }
	}
	if err := json.Unmarshal([]byte(out), &packages); err != nil {
		return fmt.Errorf("read deadcode report: %w", err)
	}
	var problems []string
	found := make(map[string][]string)
	for _, pkg := range packages {
		path := strings.TrimPrefix(pkg.Path, "github.com/aq2bq/hergy/")
		if productionDeadcodeFrozenPackages[path] {
			continue
		}
		for _, fn := range pkg.Funcs {
			found[path] = append(found[path], fn.Name)
			if !slices.Contains(allowlist[path], fn.Name) {
				problems = append(problems, fmt.Sprintf("unlisted function: %s: %s", path, fn.Name))
			}
		}
	}
	for path, names := range allowlist {
		for _, name := range names {
			if !slices.Contains(found[path], name) {
				problems = append(problems, fmt.Sprintf("remove stale allowlist entry: %s: %s", path, name))
			}
		}
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return fmt.Errorf("production deadcode:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}
