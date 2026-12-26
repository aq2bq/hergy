package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func (w *turnWatcher) watchRex(ctx context.Context, bound *rexdriver.Rex) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	dirs := []string{w.signals, w.tells}
	if w.inbox != "" {
		dirs = append(dirs, w.inbox)
	}
	files, err := turnfile.WatchChanges(store.Path(w.team), dirs...)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()
	if err := files.WatchRelations(store.RelationsPath()); err != nil {
		return err
	}
	endpoint, err := rexclient.Endpoint(ctx)
	if err != nil {
		return err
	}
	return w.reconnectRex(ctx, files, func(ctx context.Context) (*rexdriver.RexTurnFeed, error) {
		return bound.TurnFeed(ctx, endpoint)
	})
}

// Reconnect leaves the notes on disk while Rex is unavailable. Each new feed
// reads the roster and notes from scratch before advancing the turn.
func (w *turnWatcher) reconnectRex(ctx context.Context, files *turnfile.Changes, open func(context.Context) (*rexdriver.RexTurnFeed, error)) error {
	for {
		feed, err := open(ctx)
		if err == nil {
			err = w.runRexFeed(ctx, files, feed)
			feed.Close()
		}
		if ctx.Err() != nil || errors.Is(err, staffingfile.ErrRunChanged) {
			return nil
		}
		if _, ok := errors.AsType[*turnfile.WatchError](err); ok {
			return err
		}
		if w.recovery != nil {
			err = errors.Join(err, w.recovery.interrupted(w.team, w.generation))
		}
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		w.band.Failed(err.Error())
		w.draw()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

func (w *turnWatcher) runRexFeed(ctx context.Context, files *turnfile.Changes, feed *rexdriver.RexTurnFeed) error {
	for {
		snapshot, next, err := feed.CurrentWithProcesses(ctx)
		if err != nil {
			return err
		}
		w.advancePendingCleanups(ctx, feed, snapshot)
		w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
			return staffingrex.CollectInstanceTabs(snapshot.Tabs, snapshot.Agents, snapshot.Panes), snapshot.Agents, true, nil
		}
		observed := observeTurnProcesses(snapshot)
		deadline := time.Time{}
		if w.recovery != nil {
			deadline, err = w.recovery.step(ctx, observed, w.clock(), w.sessions)
			if err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
			}
		}
		w.tick(witnessedTurnExits(observed)...)
		if err := files.Wait(ctx, next, earlierDeadline(earlierDeadline(w.watch.NextDeadline(), deadline), w.inboxRetry)); err != nil {
			return err
		}
	}
}

func (w *turnWatcher) advancePendingCleanups(ctx context.Context, feed *rexdriver.RexTurnFeed, snapshot rexdriver.RexTurnSnapshot) {
	for _, notice := range feed.AdvancePendingCleanups(ctx, snapshot) {
		result := "complete"
		if notice.Err != nil {
			result = fmt.Sprintf("failed: %q", notice.Err.Error())
		}
		fmt.Fprintf(w.out, "staffing: pane cleanup for %q (%q) %s\n", notice.Member, notice.Pane, result)
	}
}

type turnObservation struct {
	Run      staffingfile.Reading
	Instance recovery.ServerInstance
	Recovery recovery.Observations
}

func observeTurnProcesses(snapshot rexdriver.RexTurnSnapshot) turnObservation {
	got := turnObservation{Run: snapshot.Run, Instance: recovery.ServerInstance(snapshot.Instance)}
	for _, process := range snapshot.Processes {
		observation := (recovery.Observation{Agent: process.Agent}).WithFeedEvidence(
			recoveryrex.Presence(process.Process), recoveryrex.ReadinessReport(process.Status), process.ProcessRead, process.StatusRead)
		got.Recovery = append(got.Recovery, observation)
	}
	got.Recovery = got.Recovery.InReviewOrder()
	return got
}
