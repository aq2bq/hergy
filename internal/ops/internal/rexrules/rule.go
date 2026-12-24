// Package rexrules describes the resume rules read by Rex.
package rexrules

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Word is either a literal argument or one of Rex's argument matchers.
type Word struct {
	literal string
	match   string
}

func Literal(value string) Word { return Word{literal: value} }
func Name() Word                { return Word{match: "name"} }
func UUID() Word                { return Word{match: "uuid"} }

func (w *Word) UnmarshalJSON(data []byte) error {
	var literal string
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &literal); err != nil {
			return err
		}
		*w = Literal(literal)
		return nil
	}
	var match struct{ Match string }
	if err := json.Unmarshal(data, &match); err != nil {
		return err
	}
	*w = Word{match: match.Match}
	return nil
}

var (
	nameWord = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	uuidWord = regexp.MustCompile(`(?i)^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)
)

func (w Word) matches(value string) bool {
	switch w.match {
	case "name":
		return nameWord.MatchString(value)
	case "uuid":
		return uuidWord.MatchString(value)
	case "":
		return value == w.literal
	}
	return false
}

// Flag describes how many argv words a Rex flag consumes.
type Flag struct {
	Values int
	Deny   bool
}

// Flags lists supported flags by their declared names.
type Flags map[string]Flag

func Keep(withValue, switches string) Flags {
	out := make(Flags)
	for _, name := range strings.Fields(withValue) {
		out[name] = Flag{Values: 1}
	}
	for _, name := range strings.Fields(switches) {
		out[name] = Flag{}
	}
	return out
}

// Rule is a complete matcher, even when only its additions to a built-in rule
// are written down.
type Rule struct {
	Name    string
	Command []Word
	Flags   Flags
	Detect  bool
	BuiltIn bool
	Extend  bool
	Dir     string
	Except  []string
}

// Reason is a Rex resume decision. Other reasons may be returned by Rex itself.
type Reason string

const (
	NoRule        Reason = "no_rule"
	FlagNotListed Reason = "flag_not_listed"
	FlagValue     Reason = "flag_value"
	ExtraArgument Reason = "extra_argument"
	WrongDir      Reason = "dir_mismatch"
)

// Mismatch contains only flag names and the reason, never argument values.
type Mismatch struct {
	Reason Reason
	Flags  []string
}

// Check tests a candidate resume command against the rule.
func (r Rule) Check(argv []string, cwd string) Mismatch {
	if len(r.Command) == 0 || len(argv) < len(r.Command) {
		return Mismatch{Reason: NoRule}
	}
	for i, word := range r.Command {
		if !word.matches(argv[i]) {
			return Mismatch{Reason: NoRule}
		}
	}
	if !r.permitsDir(cwd) {
		return Mismatch{Reason: WrongDir}
	}
	return r.checkFlags(argv[len(r.Command):])
}

func (r Rule) permitsDir(cwd string) bool {
	if r.Dir != "" && !within(cwd, r.Dir) {
		return false
	}
	return !slices.ContainsFunc(r.Except, func(excluded string) bool { return within(cwd, excluded) })
}

func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (r Rule) checkFlags(args []string) Mismatch {
	for len(args) != 0 {
		arg := args[0]
		args = args[1:]
		key, _, inline := strings.Cut(arg, "=")
		if key == "--" && len(args) == 0 {
			continue
		}
		if !strings.HasPrefix(key, "-") || key == "-" || key == "--" {
			return Mismatch{Reason: ExtraArgument}
		}
		flag, found := r.Flags[key]
		if !found || flag.Deny {
			// Without this flag's arity the next word could be its private value.
			return flagMismatch(FlagNotListed, key)
		}
		need := flag.Values
		if inline {
			need--
		}
		if need < 0 || need > len(args) {
			return flagMismatch(FlagValue, key)
		}
		args = args[need:]
	}
	return Mismatch{}
}

var longFlagName = regexp.MustCompile(`^--[a-zA-Z0-9][a-zA-Z0-9-]*$`)

func flagName(key string) string {
	if longFlagName.MatchString(key) {
		return key
	}
	if len(key) >= 2 && key[0] == '-' && key[1] != '-' && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", rune(key[1])) {
		return key[:2]
	}
	return ""
}

func flagMismatch(reason Reason, key string) Mismatch {
	problem := Mismatch{Reason: reason}
	if name := flagName(key); name != "" {
		problem.Flags = []string{name}
	}
	return problem
}

// CheckAny applies the effective file rules. A hand-written rule can make a
// command restorable even when hergy's own rule is missing.
func CheckAny(rules []Rule, argv []string, cwd string) Mismatch {
	problem := Mismatch{Reason: NoRule}
	for _, rule := range rules {
		match := rule.Check(argv, cwd)
		if match.Reason == "" {
			return match
		}
		if match.Reason != NoRule && (problem.Reason == NoRule || problem.Reason == WrongDir) {
			problem = match
		}
	}
	return problem
}
