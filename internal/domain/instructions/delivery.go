// Package instructions describes the delivery of member instructions.
package instructions

// Method identifies where the full instruction body was installed. The zero
// value is the message delivery used before system instructions were supported.
type Method string

// The delivery methods identify the input that carries the full body.
const (
	Message  Method = "message"
	Argument Method = "argument"
	File     Method = "file"
)

// Value interprets a receipt without a method as message delivery.
func (m Method) Value() Method {
	if m == "" {
		return Message
	}
	return m
}

// Refresh describes when changed instructions can be picked up by the CLI.
type Refresh string

// These timings describe what a change to the delivered instructions requires.
const (
	Resend   Refresh = "resend"
	Restart  Refresh = "restart"
	NextTurn Refresh = "next_turn"
)

// Delivery is the result of preparing a member's instructions for one launch.
type Delivery struct {
	Method       Method  `json:"method"`
	Via          string  `json:"via,omitempty"`
	Body         string  `json:"body"`
	Startup      string  `json:"startup_message"`
	Refresh      Refresh `json:"refresh"`
	Reason       string  `json:"reason,omitempty"`
	ReasonDetail string  `json:"reason_detail,omitempty"`
}
