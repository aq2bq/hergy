package rexadapter

import (
	"errors"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/statefile"
)

// ForgetDown removes remembered resume credentials for the closed invocations.
func ForgetDown(launch *staffing.Launch, member string) error {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	for _, attempt := range launch.Invocations() {
		if member == "" || attempt.Label == member {
			err = errors.Join(err, harness.Lookup(attempt.Kind).Forget(dir, string(attempt.ID)))
		}
	}
	return err
}
