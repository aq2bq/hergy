// Package name owns the shape and composition of hergy's names. It depends only
// on the standard library; callers translate Problem into their own sentences.
package name

import (
	"fmt"
	"regexp"
	"strings"
)

// Kind identifies which naming rule refused a value.
type Kind string

// The kinds of name whose validation can fail.
const (
	Instance    Kind = "team instance"
	Template    Kind = "team template"
	Member      Kind = "member"
	Worker      Kind = "worker"
	Role        Kind = "role"
	Profile     Kind = "profile"
	PurposeKind Kind = "purpose"
	Agent       Kind = "agent"
)

// Rule identifies a purpose error without embedding a translated sentence.
type Rule string

// The reasons a purpose can be refused.
const (
	EmptyPurpose     Rule = "empty-purpose"
	MultiplePurposes Rule = "multiple-purposes"
)

// Problem reports a refused value without choosing a language or a message.
type Problem struct {
	Kind  Kind
	Value string
	Max   int
	Rule  Rule
}

func (p *Problem) Error() string { return fmt.Sprintf("invalid %s name %q", p.Kind, p.Value) }

// IdentifierPattern is the shared ASCII spelling of names checked by plain.
const IdentifierPattern = "^[a-z][a-z0-9_-]*$"

// MaxMemberNameLength bounds a short member name.
const MaxMemberNameLength = 32

// MaxAgentNameLength bounds the composed agent name.
const MaxAgentNameLength = 32

// MaxNewTemplateOrInstanceNameLength bounds newly assigned team and template names.
const MaxNewTemplateOrInstanceNameLength = 25

var identifier = regexp.MustCompile(IdentifierPattern)

func plain(s string, limit int, kind Kind) error {
	if len(s) > limit || !identifier.MatchString(s) {
		return &Problem{Kind: kind, Value: s, Max: limit}
	}
	return nil
}

// InstanceName is a validated team name. Its zero value denotes no name.
type InstanceName struct{ s string }

// NewInstanceName checks a newly assigned name (at most 25 characters).
func NewInstanceName(s string) (InstanceName, error) {
	if err := plain(s, MaxNewTemplateOrInstanceNameLength, Instance); err != nil {
		return InstanceName{}, err
	}
	return InstanceName{s: s}, nil
}

// ParseInstanceName reads an existing name (at most 32 characters).
func ParseInstanceName(s string) (InstanceName, error) {
	if err := plain(s, 32, Instance); err != nil {
		return InstanceName{}, err
	}
	return InstanceName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n InstanceName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n InstanceName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *InstanceName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = InstanceName{}
		return nil
	}
	parsed, err := ParseInstanceName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// TemplateName identifies an existing template directory. Its zero value denotes no name.
type TemplateName struct{ s string }

// NewTemplateName checks a newly assigned name (at most 25 characters).
func NewTemplateName(s string) (TemplateName, error) {
	if err := plain(s, MaxNewTemplateOrInstanceNameLength, Template); err != nil {
		return TemplateName{}, err
	}
	return TemplateName{s: s}, nil
}

// ParseTemplateName preserves an existing directory name, without narrowing the reader's accepted names.
func ParseTemplateName(s string) (TemplateName, error) {
	return TemplateName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n TemplateName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n TemplateName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *TemplateName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = TemplateName{}
		return nil
	}
	parsed, err := ParseTemplateName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// MemberName is a validated member name. Its zero value denotes no name.
type MemberName struct{ s string }

// ParseMemberName reads an existing name (at most 32 characters).
func ParseMemberName(s string) (MemberName, error) {
	if err := plain(s, MaxMemberNameLength, Member); err != nil {
		return MemberName{}, err
	}
	return MemberName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n MemberName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n MemberName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *MemberName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = MemberName{}
		return nil
	}
	parsed, err := ParseMemberName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// WorkerName is a validated worker name. Its zero value denotes no name.
type WorkerName struct{ s string }

// ParseWorkerName reads an existing name (at most 32 characters).
func ParseWorkerName(s string) (WorkerName, error) {
	if err := plain(s, 32, Worker); err != nil {
		return WorkerName{}, err
	}
	return WorkerName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n WorkerName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n WorkerName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *WorkerName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = WorkerName{}
		return nil
	}
	parsed, err := ParseWorkerName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// RoleName is a validated role name. Its zero value denotes no name.
type RoleName struct{ s string }

// ParseRoleName reads an existing name (at most 32 characters).
func ParseRoleName(s string) (RoleName, error) {
	if err := plain(s, 32, Role); err != nil {
		return RoleName{}, err
	}
	return RoleName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n RoleName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n RoleName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *RoleName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = RoleName{}
		return nil
	}
	parsed, err := ParseRoleName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// ProfileName is a validated profile name. Its zero value denotes no name.
type ProfileName struct{ s string }

// ParseProfileName reads an existing name (at most 32 characters).
func ParseProfileName(s string) (ProfileName, error) {
	if err := plain(s, 32, Profile); err != nil {
		return ProfileName{}, err
	}
	return ProfileName{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n ProfileName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n ProfileName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *ProfileName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = ProfileName{}
		return nil
	}
	parsed, err := ParseProfileName(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// Purpose is a validated purposekind name. Its zero value denotes no name.
type Purpose struct{ s string }

// ParsePurpose reads an existing name.
func ParsePurpose(s string) (Purpose, error) {
	if err := purposeProblem(s); err != nil {
		return Purpose{}, err
	}
	return Purpose{s: s}, nil
}

// String returns the unchanged stored spelling.
func (n Purpose) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n Purpose) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *Purpose) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = Purpose{}
		return nil
	}
	parsed, err := ParsePurpose(s)
	if err != nil {
		return err
	}
	*n = parsed
	return nil
}

// AgentName is a validated agent name. Its zero value denotes no name.
type AgentName struct{ s string }

// String returns the unchanged stored spelling.
func (n AgentName) String() string { return n.s }

// MarshalText preserves the string representation in saved records and JSON.
func (n AgentName) MarshalText() ([]byte, error) { return []byte(n.s), nil }

// UnmarshalText reads the stored spelling. An empty stored value denotes absence.
func (n *AgentName) UnmarshalText(text []byte) error {
	s := string(text)
	if s == "" {
		*n = AgentName{}
		return nil
	}
	if err := plain(s, MaxAgentNameLength, Agent); err != nil {
		return err
	}
	*n = AgentName{s: s}
	return nil
}

// A purpose keeps its spelling, including spaces. Commas mean more than one
// purpose (d-37ac, n-b7de); the template reader has always refused those.
func purposeProblem(s string) error {
	if strings.TrimSpace(s) == "" {
		return &Problem{Kind: PurposeKind, Value: s, Rule: EmptyPurpose}
	}
	if strings.ContainsAny(s, ",、") {
		return &Problem{Kind: PurposeKind, Value: s, Rule: MultiplePurposes}
	}
	return nil
}

// Member constructs the agent name of a member, checking the composed length.
func (n InstanceName) Member(member MemberName) (AgentName, error) {
	return n.compose(member.s)
}

// Worker constructs the agent name of a hired worker.
func (n InstanceName) Worker(worker WorkerName) (AgentName, error) {
	return n.compose(worker.s)
}

// Watcher constructs the name of the team's turn watcher.
func (n InstanceName) Watcher() PaneName { return PaneName{s: targetSpelling(n.s, "turns")} }

func (n InstanceName) compose(short string) (AgentName, error) {
	s := targetSpelling(n.s, short)
	if err := plain(s, MaxAgentNameLength, Agent); err != nil {
		return AgentName{}, err
	}
	if n.s == "" || short == "" {
		return AgentName{}, &Problem{Kind: Agent, Value: s, Max: 32}
	}
	return AgentName{s: s}, nil
}

// WorkerTab labels the separate tab of one hired worker.
func (n InstanceName) WorkerTab(worker WorkerName) Seen { return Seen{s: workerLabel(n.s, worker.s)} }
