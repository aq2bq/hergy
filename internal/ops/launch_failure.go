package ops

import (
	"errors"
	"os"

	"github.com/aq2bq/hergy/internal/display"
)

// The owner of a newly created place closes it on failure. Keep the cause and
// the progress shown so far, omitting directions for a retained pane.
func startFailureObserver(observe func(Event)) func(Event) {
	if os.Getenv(envNewRexSession) != "1" {
		return observe
	}
	return func(event Event) {
		if failure, ok := errors.AsType[*display.LaunchFailure](event.Failure); ok {
			event.Failure = errors.New(display.StartFailureCause(failure.Failed))
		}
		event.Diagnostics = ""
		emit(observe, event)
	}
}
