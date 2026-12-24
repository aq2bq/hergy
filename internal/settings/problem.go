package settings

// Severity says whether a problem prevents using a setting.
type Severity string

// The severities reported by Settings checks.
const (
	Error   Severity = "err"
	Warning Severity = "warn"
)

// Word is the severity used by the command and screen projections.
func (s Severity) Word() string {
	if s == Warning {
		return "warn"
	}
	return "err"
}

// Problem identifies a problem with a setting. Field follows the setting's
// input keys, and Line is one-based when the source supplies it. A check can
// supply the message to translate via Key and Args, or use already rendered
// Text when reporting a decoder error.
type Problem struct {
	Sev        Severity `json:"sev"`
	Field      string   `json:"field"`
	Definition string   `json:"definition"`
	Line       int      `json:"line"`
	Text       string   `json:"text"`
	Key        string   `json:"-"`
	Args       []any    `json:"-"`
}
