package rexrules

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ValueCount is the arity of a flag in a Rex resume rule.
type ValueCount int

const (
	noValue ValueCount = iota
	oneValue
	optionalValue
	manyValues
)

// Flag describes how many argv words a Rex flag consumes.
type Flag struct {
	Values  ValueCount
	Deny    bool
	unknown bool
}

// Flags lists supported flags by their declared names.
type Flags map[string]Flag

// Keep builds the arity table for flags hergy asks Rex to preserve.
func Keep(withValue, switches string) Flags {
	out := make(Flags)
	for name := range strings.FieldsSeq(withValue) {
		out[name] = Flag{Values: oneValue}
	}
	for name := range strings.FieldsSeq(switches) {
		out[name] = Flag{}
	}
	return out
}

// UnmarshalJSON accepts the flag forms in a Rex config check.
func (f *Flag) UnmarshalJSON(raw []byte) error {
	var action string
	if string(raw) == "false" {
		f.Deny = true
		return nil
	}
	if json.Unmarshal(raw, &action) == nil {
		f.readAction(action)
		return nil
	}
	f.readTable(raw)
	return nil
}

func (f *Flag) readTable(raw []byte) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		f.unknown = true
		return
	}
	for key, value := range fields {
		switch key {
		case "1", "action":
			var action string
			if json.Unmarshal(value, &action) != nil {
				f.unknown = true
			} else {
				f.readAction(action)
			}
		case "values":
			f.readValues(value)
		default:
			f.unknown = true
		}
	}
}

func (f *Flag) readAction(action string) {
	switch action {
	case "refuse":
		f.Deny = true
	case "keep", "drop":
	default:
		f.unknown = true
	}
}

func (f *Flag) readValues(raw json.RawMessage) {
	switch string(raw) {
	case "0", `"none"`:
		f.Values = noValue
	case "1":
		f.Values = oneValue
	case `"optional"`:
		f.Values = optionalValue
	case `"many"`:
		f.Values = manyValues
	default:
		f.unknown = true
	}
}

func (flags Flags) consume(args []string) ([]string, Mismatch) {
	key, rest := args[0], args[1:]
	inline := false
	if strings.HasPrefix(key, "--") {
		key, _, inline = strings.Cut(key, "=")
	}
	flag, found := flags[key]
	if !found || flag.Deny {
		return nil, flagMismatch(FlagNotListed, key)
	}
	switch flag.Values {
	case noValue:
		if inline {
			return nil, flagMismatch(FlagValue, key)
		}
	case oneValue:
		if !inline && len(rest) == 0 {
			return nil, flagMismatch(FlagValue, key)
		}
		if !inline {
			rest = rest[1:]
		}
	case optionalValue:
		if !inline && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			rest = rest[1:]
		}
	case manyValues:
		for len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
			rest = rest[1:]
		}
	}
	return rest, Mismatch{}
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
