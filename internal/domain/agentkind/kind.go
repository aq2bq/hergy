// Package agentkind distinguishes a configured agent kind from a Rex app name.
package agentkind

// Kind is the executable name selected for a member. Its zero value is empty.
type Kind struct{ name string }

// FromProfile reads a kind selected by a profile, including unintegrated kinds.
func FromProfile(name string) Kind { return Kind{name: name} }

// FromRecord restores a previously recorded kind.
func FromRecord(name string) Kind { return Kind{name: name} }

func (k Kind) String() string { return k.name }

// IsZero reports whether the kind is empty.
func (k Kind) IsZero() bool { return k.name == "" }

// MarshalText preserves the string representation and the encoder's escaping.
func (k Kind) MarshalText() ([]byte, error) { return []byte(k.name), nil }

// UnmarshalText restores the text of a recorded kind.
func (k *Kind) UnmarshalText(data []byte) error {
	*k = FromRecord(string(data))
	return nil
}

// RexName is an app name used in Rex's program status and prompt protocols.
type RexName string
