package app

import (
	"context"
	"time"

	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Apply reads the drift and available operations.
func (a *Reader) Apply(ctx context.Context) ApplyList { return a.plan(ctx, a.clock()).Apply }

// ApplyCount reads the number of members with drift.
func (a *Reader) ApplyCount(ctx context.Context) int { return a.Apply(ctx).Count }
func (a *Reader) plan(ctx context.Context, now time.Time) DeliveryPlan {
	checks := make(source.FileChecks)
	return computeDelivery(ctx, deliveryInput{Views: a.projectViews(), Session: a.readActivityAt(ctx), Now: now,
		build: a.buildReader(checks), compare: func(teamInstance RunningInstance) map[string]staffing.ApplyComparison {
			return a.readDrift(teamInstance, checks)
		}})
}
