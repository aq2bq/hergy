package settings

import (
	"strings"
	"time"
)

// RuleDocument is the legacy YAML form of an agreement or a role document.
type RuleDocument struct {
	Version  int
	Title    string
	Revision *int // written for a person; never sent
	Sections []RuleSection
	Path     string // where it was read from, for errors and provenance
}

// RuleSection is one heading with the rules under it. A section with no heading
// continues the one before it.
type RuleSection struct {
	Heading string
	Level   int // 0 means the default level, 2
	Intro   string
	Rules   []Rule
}

// Rule is one rule of a document: its id and body, whether it goes into a
// member's prompt (in_prompt, nil meaning yes), the day it was switched off,
// and a human memo that is never sent (d-85dc).
type Rule struct {
	ID   string
	Text string
	// InPrompt is whether the rule goes into a member's prompt: nil means true,
	// a file that writes in_prompt: false keeps the rule in the document and
	// out of the prompt (d-f187).
	InPrompt *bool
	// OffSince is the day the rule was switched off, YYYY-MM-DD. It is only
	// meaningful while InPrompt is false; a file that says in_prompt: true and
	// still carries one is read as if it had none, and hergy drops it when it
	// next writes the rule (d-9f30).
	OffSince string
	// Note is the human memo: why the rule was written and what was seen. It is
	// never sent to a member.
	Note string
}

// Included reports whether a rule goes into a member's prompt. A file that
// leaves in_prompt unsaid hands the rule over.
func (r Rule) Included() bool { return r.InPrompt == nil || *r.InPrompt }

// SetHeadingLevel sets an explicit heading level or returns the rule it violates.
func (s *RuleSection) SetHeadingLevel(level int) string {
	switch {
	case s.Heading == "":
		return "error.rules_level_without_heading"
	case level < 2 || level > 4:
		return "error.rules_level_range"
	default:
		s.Level = level
		return ""
	}
}

// HasText reports whether the rule contains text beyond whitespace.
func (r Rule) HasText() bool { return strings.TrimSpace(r.Text) != "" }

// SetOffSince checks the date of exclusion and records it for an excluded rule.
func (r *Rule) SetOffSince(value string) bool {
	const layout = "2006-01-02"
	date, err := time.Parse(layout, value)
	if err != nil || date.Format(layout) != value {
		return false
	}
	if r.Included() {
		r.OffSince = ""
	} else {
		r.OffSince = value
	}
	return true
}
