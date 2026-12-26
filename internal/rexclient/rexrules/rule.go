// Package rexrules describes the resume rules read by Rex.
package rexrules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Rule is a complete matcher, even when only its additions to a built-in rule
// are written down.
type Rule struct {
	Name    string `json:"Name"`
	Command []Word `json:"Command"`
	Flags   Flags  `json:"Flags"`
	Detect  bool   `json:"Detect"`
	BuiltIn bool   `json:"BuiltIn"`
	Extend  bool   `json:"Extend"`
	dirs    []string
	unknown bool
}

// UnmarshalJSON keeps an unfamiliar rule from poisoning the whole config
// check. Its executable can still identify which observation to defer.
func (r *Rule) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		r.unknown = true
		return nil
	}
	for name, value := range fields {
		var err error
		switch name {
		case "command":
			err = json.Unmarshal(value, &r.Command)
		case "flags":
			err = json.Unmarshal(value, &r.Flags)
		case "dir":
			r.dirs, err = parseDirs(value)
		case "detect":
			err = json.Unmarshal(value, &r.Detect)
		case "env", "except":
			// Kept environment and exclusions for subcommands do not affect
			// hergy's ordinary interactive launch.
		default:
			r.unknown = true
		}
		r.unknown = r.unknown || err != nil
	}
	return nil
}

func parseDirs(value json.RawMessage) ([]string, error) {
	if string(value) == "false" || string(value) == "null" {
		return nil, nil
	}
	var one string
	if err := json.Unmarshal(value, &one); err == nil {
		return []string{one}, nil
	}
	var dirs []string
	err := json.Unmarshal(value, &dirs)
	return dirs, err
}

// Reason is a Rex resume decision. Other reasons may be returned by Rex itself.
type Reason string

// These reasons can be determined by matching the current file rules.
const (
	NoRule        Reason = "no_rule"
	FlagNotListed Reason = "flag_not_listed"
	FlagValue     Reason = "flag_value"
	ExtraArgument Reason = "extra_argument"
	WrongDir      Reason = "dir_not_allowed"
)

// Mismatch contains only flag names and the reason, never argument values.
// An uncertain file decision leaves the assessment to Rex's chosen record.
type Mismatch struct {
	Reason    Reason
	Flags     []string
	Uncertain bool
}

// Fits reports that a known rule accepts the command.
func (m Mismatch) Fits() bool { return m.Reason == "" && !m.Uncertain }

// Check tests a candidate resume report against the rule.
func (r Rule) Check(argv []string, cwd string) Mismatch {
	return r.check(argv, cwd, false)
}

func (r Rule) check(argv []string, cwd string, detected bool) Mismatch {
	prefix := r.commandStart(argv, detected)
	if !prefix.Fits() {
		return prefix
	}
	if len(r.dirs) != 0 && !slices.ContainsFunc(r.dirs, func(dir string) bool {
		return within(cwd, expandHome(dir))
	}) {
		return Mismatch{Reason: WrongDir}
	}
	if detected {
		return r.checkDetected(argv[1:], cwd)
	}
	if len(argv) < len(r.Command) {
		return Mismatch{Reason: NoRule}
	}
	for i := 1; i < len(r.Command); i++ {
		if !r.Command[i].matches(argv[i], cwd, false) {
			return Mismatch{Reason: NoRule}
		}
	}
	return r.checkReportedFlags(argv[len(r.Command):])
}

func (r Rule) commandStart(argv []string, detected bool) Mismatch {
	if len(argv) == 0 {
		return Mismatch{Reason: NoRule}
	}
	if len(r.Command) == 0 {
		if r.unknown {
			return Mismatch{Uncertain: true}
		}
		return Mismatch{Reason: NoRule}
	}
	word := r.Command[0]
	if detected && !r.Detect && !r.unknown {
		return Mismatch{Reason: NoRule}
	}
	if !word.unknown && !word.matches(argv[0], "", false) && !matchesDetectedName(word, argv[0], detected) {
		return Mismatch{Reason: NoRule}
	}
	if r.unknown || slices.ContainsFunc(r.Command, func(word Word) bool { return word.unknown }) {
		return Mismatch{Uncertain: true}
	}
	for _, flag := range r.Flags {
		if flag.unknown {
			return Mismatch{Uncertain: true}
		}
	}
	return Mismatch{}
}

func matchesDetectedName(word Word, argv0 string, detected bool) bool {
	return detected && filepath.IsAbs(argv0) && word.matches(filepath.Base(argv0), "", false)
}

func (r Rule) checkDetected(args []string, cwd string) Mismatch {
	words := r.Command[1:]
	for len(args) > 0 {
		switch {
		case len(words) > 0 && words[0].matches(args[0], cwd, true):
			words, args = words[1:], args[1:]
		case strings.HasPrefix(args[0], "-"):
			next, mismatch := r.Flags.consume(args)
			if !mismatch.Fits() {
				return mismatch
			}
			args = next
		case len(words) == 0:
			return Mismatch{Reason: ExtraArgument}
		default:
			return Mismatch{Reason: NoRule}
		}
	}
	if len(words) != 0 {
		return Mismatch{Reason: NoRule}
	}
	return Mismatch{}
}

func (r Rule) checkReportedFlags(args []string) Mismatch {
	for len(args) > 0 {
		if args[0] == "--" {
			break
		}
		if !strings.HasPrefix(args[0], "-") || args[0] == "-" {
			args = args[1:]
			continue
		}
		next, mismatch := r.Flags.consume(args)
		if !mismatch.Fits() {
			return mismatch
		}
		args = next
	}
	return Mismatch{}
}

func expandHome(dir string) string {
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(dir[1:], "/"))
		}
	}
	return dir
}

func within(path, root string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// CheckAny applies the effective rules to a program's resume report.
func CheckAny(rules []Rule, argv []string, cwd string) Mismatch {
	return checkAny(rules, argv, cwd, false)
}

// CheckWatcher applies the rules Rex uses to detect a running watcher.
func CheckWatcher(rules []Rule, argv []string, cwd string) Mismatch {
	return checkAny(rules, argv, cwd, true)
}

func checkAny(rules []Rule, argv []string, cwd string, detected bool) Mismatch {
	problem := Mismatch{Reason: NoRule}
	for _, rule := range rules {
		match := rule.check(argv, cwd, detected)
		if match.Fits() {
			return match
		}
		if match.Uncertain || !problem.Uncertain && match.Reason != NoRule && (problem.Reason == NoRule || problem.Reason == WrongDir) {
			problem = match
		}
	}
	return problem
}
