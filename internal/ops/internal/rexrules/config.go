package rexrules

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
)

// Config holds the parts of Rex's config check needed by install and status.
// Diagnostic text is only compared internally because it can contain values.
type Config struct {
	Path string

	incomplete  bool
	diagnostics []diagnostic
	rules       []configuredRule
}

var sourceLine = regexp.MustCompile(`:[0-9]+:`)

type diagnostic struct {
	Severity string
	Message  string
}

type configuredRule struct {
	Name    string
	Source  string
	Changes []struct{ Source string }
	Rule    Rule
}

// ReadConfig decodes a Rex config check, including checks with diagnostics.
func ReadConfig(raw []byte) (Config, error) {
	var reply struct {
		Path        string
		Incomplete  bool `json:"settings_incomplete"`
		Diagnostics []diagnostic
		Rules       []configuredRule `json:"resume_rules"`
	}
	err := json.Unmarshal(raw, &reply)
	return Config{Path: reply.Path, incomplete: reply.Incomplete, diagnostics: reply.Diagnostics, rules: reply.Rules}, err
}

func (f Config) Invalid() bool { return f.incomplete || len(f.errors()) != 0 }

// AddsErrors distinguishes errors the proposed edit introduced from errors that
// were already in the user's configuration.
func (f Config) AddsErrors(original Config) bool {
	if f.incomplete && !original.incomplete {
		return true
	}
	before := original.errors()
	for message, count := range f.errors() {
		if count > before[message] {
			return true
		}
	}
	return false
}

func (f Config) errors() map[string]int {
	errs := make(map[string]int)
	for _, problem := range f.diagnostics {
		if problem.Severity == "error" {
			message := strings.ReplaceAll(problem.Message, filepath.Base(f.Path), "init.lua")
			message = sourceLine.ReplaceAllString(message, ":line:")
			errs[message]++
		}
	}
	return errs
}

// Loaded tests the source of an effective resume rule and any of its patches.
func (f Config) Loaded(file string) bool {
	base := filepath.Base(file)
	for _, rule := range f.rules {
		if sourceFile(rule.Source, base) {
			return true
		}
		for _, change := range rule.Changes {
			if sourceFile(change.Source, base) {
				return true
			}
		}
	}
	return false
}

func sourceFile(source, base string) bool {
	path, _, _ := strings.Cut(source, ":")
	return filepath.Base(path) == base || strings.HasPrefix(strings.TrimSpace(source), base+":")
}

// EffectiveRules returns rule definitions without user configuration metadata.
func (f Config) EffectiveRules() []Rule {
	rules := make([]Rule, 0, len(f.rules))
	for _, entry := range f.rules {
		rule := entry.Rule
		rule.Name = entry.Name
		rules = append(rules, rule)
	}
	return rules
}

func (f *Flag) UnmarshalJSON(raw []byte) error {
	var action string
	if err := json.Unmarshal(raw, &action); err == nil {
		*f = Flag{Deny: action != "keep" && action != "drop"}
		return nil
	}
	var spec struct {
		Action string `json:"1"`
		Values int
	}
	if err := json.Unmarshal(raw, &spec); err == nil {
		*f = Flag{Values: spec.Values, Deny: spec.Action != "keep" && spec.Action != "drop"}
		return nil
	}
	*f = Flag{Deny: true}
	return nil
}
