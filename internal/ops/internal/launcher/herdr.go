package launcher

import (
	"io"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/herdr"
)

// New keeps existing Herdr callers and the injected process-group stop.
// New code with a selected terminal uses On.
func New(starts []definition.Start, team name.Seen, project place.Project, h *herdr.Herdr, timeoutMS int, out io.Writer) *Launcher {
	l := On(starts, team, project, h, timeoutMS, out)
	l.kill = herdr.StopGroup
	l.driver = h.WithStopGroup(func(pgid int) error { return l.kill(pgid) })
	return l
}
