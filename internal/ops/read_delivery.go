package ops

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/source"
)

type deliveryPlan = DeliveryPlan
type plannedMember = PlannedMember

// Apply reads the drift and available operations.
func (a *Reader) Apply(ctx context.Context) ApplyList { return a.plan(ctx, a.clock()).Apply }

// ApplyCount reads the number of members with drift.
func (a *Reader) ApplyCount(ctx context.Context) int { return a.Apply(ctx).Count }
func (a *Reader) plan(ctx context.Context, now time.Time) deliveryPlan {
	checks := make(source.FileChecks)
	return computeDelivery(deliveryInput{Views: a.projectViews(), Session: a.readActivityAt(ctx), Now: now,
		build: a.buildReader(checks), compare: func(team RunningTeam) deliveryDrift { return a.readDrift(team, checks) }})
}
