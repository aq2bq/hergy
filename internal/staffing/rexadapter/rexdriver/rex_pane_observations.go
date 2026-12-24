package rexdriver

import (
	"context"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// ObservePanes supplies observations on the same connection for one read callback.
func (r *RexReader) ObservePanes(ctx context.Context, observe func(staffingrex.PaneObservations) error) error {
	return r.ask(ctx, func(ctx context.Context, f *rexFeed) error {
		return observe(paneObservations{ctx: ctx, feed: f})
	})
}

type paneObservations struct {
	ctx  context.Context
	feed *rexFeed
}

func (o paneObservations) CachedProcess(workspace string, agent staffing.AgentRef) (rexclient.Process, bool) {
	block := o.feed.blocks[rexBlockKey{workspace, string(agent.Pane)}]
	if block == nil || block.err != nil || block.attempt.ID != string(agent.ID) || block.run.Generation() != agent.Member.Launch {
		return rexclient.Process{}, false
	}
	return rexclient.Process(block.process), true
}

func (o paneObservations) ResolveBlockSession(block rexid.Block) (rexid.Session, error) {
	return rexBlockSession(block, func(method string, args, out any) error {
		return o.feed.call(o.ctx, method, args, out)
	})
}

func (o paneObservations) ReadBlock(workspace, block, method string, out any) error {
	return o.feed.blockCall(o.ctx, rexBlockKey{workspace, block}, method, struct{}{}, out)
}
