package rexcmd

import (
	"context"
	"encoding/json"
	"errors"
)

var ErrConfigCheck = errors.New("Rex config check unavailable")

// CheckResumeConfig returns the structured result only. Rex stderr may quote
// commands or settings and must not escape into a hergy error.
func CheckResumeConfig(ctx context.Context, path string) ([]byte, error) {
	args := []string{"config", "check", "--json"}
	if path != "" {
		args = append(args, path)
	}
	raw, _ := run(ctx, nil, args...)
	if !json.Valid(raw) {
		return nil, ErrConfigCheck
	}
	return raw, nil
}
