// Package agentmodel describes a profile's model settings independently of its CLI.
package agentmodel

type Model string
type Effort string

type Fast uint8

const (
	FastUnset Fast = iota
	FastOn
	FastOff
)

func FastFromBool(value bool) Fast {
	if value {
		return FastOn
	}
	return FastOff
}

func (f Fast) Bool() (value, set bool) { return f == FastOn, f != FastUnset }

func (f Fast) String() string {
	switch f {
	case FastOn:
		return "on"
	case FastOff:
		return "off"
	default:
		return ""
	}
}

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
