package sessionlog

import "encoding/json"

// Reason accounts for an observation without a native session reference.
type Reason uint8

// Reasons distinguish missing or unusable references from failed operations.
const (
	NoReason Reason = iota
	Missing
	Outdated
	AgentGone
	AgentReadError
	InvalidReference
	Undelivered
	StartFailed
	unknownReason
	reasonCount
)

var reasonCodes = [reasonCount]string{
	NoReason:         "",
	Missing:          "missing_reference",
	Outdated:         "outdated_integration",
	AgentGone:        "agent_gone",
	AgentReadError:   "agent_read_error",
	InvalidReference: "invalid_reference",
	Undelivered:      "bootstrap_unreceived",
	StartFailed:      "start_failed",
}

// ReasonCode projects a known observation reason to its saved and displayed spelling.
func ReasonCode(reason Reason) string {
	if reason >= reasonCount {
		return ""
	}
	return reasonCodes[reason]
}

func reasonFromCode(code string) Reason {
	for reason := NoReason; reason < unknownReason; reason++ {
		if reasonCodes[reason] == code {
			return reason
		}
	}
	return unknownReason
}

func (r Record) reasonCode() string {
	if r.Reason == unknownReason {
		return r.unknownReason
	}
	return ReasonCode(r.Reason)
}

type recordFields Record

type recordJSON struct {
	*recordFields
	Reason string `json:"reason,omitempty"`
}

// MarshalJSON projects the reason while preserving unknown legacy values.
func (r Record) MarshalJSON() ([]byte, error) {
	return json.Marshal(recordJSON{recordFields: (*recordFields)(&r), Reason: r.reasonCode()})
}

// UnmarshalJSON reads the recorded reason, retaining unrecognized spellings for round trips.
func (r *Record) UnmarshalJSON(data []byte) error {
	fields := recordJSON{recordFields: (*recordFields)(r), Reason: r.reasonCode()}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	r.Reason = reasonFromCode(fields.Reason)
	r.unknownReason = ""
	if r.Reason == unknownReason {
		r.unknownReason = fields.Reason
	}
	return nil
}
