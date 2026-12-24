package turntaking

// HandoffInference describes how a handoff was identified.
type HandoffInference uint8

// Handoff provenance distinguishes direct records and legacy inference.
const (
	// NoHandoffInference marks a handoff recorded directly by the new watcher.
	NoHandoffInference HandoffInference = iota
	// LegacyHandoffInference preserves a legacy relationship without claiming invocation identity.
	LegacyHandoffInference
)
