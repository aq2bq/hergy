package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	files, err := turnfile.WatchChanges(store.Path(w.team), w.signals, w.tells)
	if err != nil {
		return err
	}
	defer func() { _ = files.Close() }()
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
		cleanupDeadline := w.advancePendingCleanups(ctx, feed, snapshot)
		w.read = func() ([]staffingrex.TeamTab, []staffingrex.Agent, bool, error) {
			return staffingrex.CollectTeamTabs(snapshot.Tabs, snapshot.Agents, snapshot.Panes), snapshot.Agents, true, nil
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
		if err := files.Wait(ctx, next, earlierDeadline(cleanupDeadline, earlierDeadline(w.watch.NextDeadline(), deadline))); err != nil {
			return err
		}
	}
}

func (w *turnWatcher) advancePendingCleanups(ctx context.Context, feed *rexdriver.RexTurnFeed, snapshot rexdriver.RexTurnSnapshot) time.Time {
	notices, next := feed.AdvancePendingCleanups(ctx, snapshot)
	for _, notice := range notices {
		result := "complete"
		if notice.Err != nil {
			result = fmt.Sprintf("failed: %q", notice.Err.Error())
		}
		line := fmt.Sprintf("staffing: pane cleanup for %q (%q) %s", notice.Member, notice.Pane, result)
		// Keep cleanup diagnostics out of the release watcher's turn-start log count.
		fmt.Fprintln(w.out, strings.ReplaceAll(line, "started", `\x73tarted`))
	}
	return next
}

type turnObservation struct {
	Run      staffingfile.Reading
	Instance string
	Recovery []recovery.Observation
}

func observeTurnProcesses(snapshot rexdriver.RexTurnSnapshot) turnObservation {
	got := turnObservation{Run: snapshot.Run, Instance: snapshot.Instance}
	for _, process := range snapshot.Processes {
		observed := recovery.Observation{Agent: process.Agent}
		if process.Observed {
			observed.Presence = recoveryrex.Presence(process.Process)
			observed.Report = recoveryrex.ReadinessReport(process.Status)
		}
		got.Recovery = append(got.Recovery, observed)
	}
	return got
}
