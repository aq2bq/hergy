// Package agentmodel describes a profile's model settings independently of its CLI.
package agentmodel

// Model identifies a model within an agent CLI.
type Model string

// Effort names a reasoning level within an agent CLI.
type Effort string

// Fast records an optional speed override.
type Fast uint8

// The zero value leaves the CLI default in effect.
const (
	FastUnset Fast = iota
	FastOn
	FastOff
)

// FastFromBool describes an explicit on or off choice.
func FastFromBool(value bool) Fast {
	if value {
		return FastOn
	}
	return FastOff
}

// Bool reports the chosen value and whether it was set.
func (f Fast) Bool() (value, set bool) { return f == FastOn, f != FastUnset }

// Settings contains the optional values a profile sets for its model.
type Settings struct {
	Model  Model
	Effort Effort
	Fast   Fast
}

// Problem identifies the setting and the message that describes its violation.
type Problem struct {
	Field string
	Key   string
	Args  []any
}
