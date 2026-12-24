// Package rexclient translates the external Rex protocol without domain facts.
package rexclient

import "encoding/json"

// Placement is the result of Rex run.
type Placement struct {
	Window string   `json:"window_id"`
	Blocks []string `json:"block_ids"`
}

// DecodePlacement reads the window and blocks returned by a Rex run.
func DecodePlacement(raw []byte) (Placement, error) {
	var placed Placement
	err := json.Unmarshal(raw, &placed)
	return placed, err
}
