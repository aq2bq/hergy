package runningstate

import (
	"encoding/json"
	"fmt"
)

// Backend is fixed for a generation. A file written before the field existed
// decodes to the zero value, Herdr. Only an absent field gets this default.
type Backend struct{ rex bool }

// Herdr is the backend used by old registrations without a backend field.
func Herdr() Backend { return Backend{} }

// Rex is the backend for registrations with a complete Rex session ID.
func Rex() Backend { return Backend{rex: true} }

// MarshalJSON writes the explicit backend for new registrations.
func (b Backend) MarshalJSON() ([]byte, error) {
	if b == Rex() {
		return json.Marshal("rex")
	}
	return json.Marshal("herdr")
}

// UnmarshalJSON rejects explicit unknown values, including null.
func (b *Backend) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err != nil {
		return err
	}
	switch name {
	case "herdr":
		*b = Herdr()
	case "rex":
		*b = Rex()
	default:
		return fmt.Errorf("runningstate: unknown backend %q", name)
	}
	return nil
}
