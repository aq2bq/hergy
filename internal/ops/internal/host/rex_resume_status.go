package host

import (
	"context"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/staffing"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// RexResumeStatuses observes the registered live member and watcher blocks.
// Both rule checks run inside the argv reader, so the values never leave it.
func (r *RexReader) RexResumeStatuses(ctx context.Context, state staffingfile.Reading, watchers []turnfile.WatcherPane, rules, owned []rexrules.Rule) ([]rexadapter.ResumeStatus, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) ([]rexadapter.ResumeStatus, error) {
		var checks []rexadapter.ResumeStatus
		for _, attempt := range state.RexAttempts() {
			read, ok := f.resumeStatus(ctx, state, attempt, rules, owned)
			if ok {
				checks = append(checks, read)
			}
		}
		for _, watcher := range watchers {
			read, ok := f.externalWatcherStatus(ctx, state, watcher, rules, owned)
			if ok {
				checks = append(checks, read)
			}
		}
		slices.SortFunc(checks, func(a, b rexadapter.ResumeStatus) int { return strings.Compare(a.Label, b.Label) })
		return checks, nil
	})
}

func (f *rexFeed) resumeStatus(ctx context.Context, state staffingfile.Reading, attempt staffingfile.RexAttempt, rules, owned []rexrules.Rule) (rexadapter.ResumeStatus, bool) {
	key := rexBlockKey{state.Launch().Workspace.ID, attempt.BlockID}
	block := f.blocks[key]
	if block == nil || block.attempt.ID != attempt.ID || block.run.Generation() != state.Generation() || block.err != nil {
		return rexadapter.ResumeStatus{}, false
	}
	bin := state.Launch().Executable
	process := rexadapter.ResumeProcess(rexclient.Process(block.process), attempt.Kind, bin, block.process.isWatcher(bin))
	if process.PID <= 0 {
		return rexadapter.ResumeStatus{}, false
	}
	read := rexadapter.ReadResumeStatus(attempt.Label, attempt.Kind, staffing.ConversationRef(attempt.SessionID), process, rules, owned)
	read.Label = attempt.Label
	read.Server = f.resumeReason(ctx, key)
	return read, true
}

func (f *rexFeed) externalWatcherStatus(ctx context.Context, state staffingfile.Reading, watcher turnfile.WatcherPane, rules, owned []rexrules.Rule) (rexadapter.ResumeStatus, bool) {
	session, err := rexBlockSession(watcher.Block, func(method string, args, out any) error {
		return f.call(ctx, method, args, out)
	})
	if err != nil {
		return rexadapter.ResumeStatus{}, false
	}
	key := rexBlockKey{session: session.String(), block: watcher.Block.String()}
	var observed rexProcess
	if err := f.blockCall(ctx, key, "process", struct{}{}, &observed); err != nil ||
		observed.Foreground.PID != watcher.PID || !observed.isWatcher("") {
		return rexadapter.ResumeStatus{}, false
	}
	label := state.Name().Observation().Watcher().String()
	read := rexadapter.ReadResumeStatus(label, agentkind.Kind{}, "", observed.Foreground, rules, owned)
	if read.Label == "" {
		return rexadapter.ResumeStatus{}, false
	}
	read.Server = f.resumeReason(ctx, key)
	return read, true
}

func (f *rexFeed) resumeReason(ctx context.Context, key rexBlockKey) rexrules.Reason {
	return rexadapter.ResumeReason(func(method string, out any) error {
		return f.blockCall(ctx, key, method, struct{}{}, out)
	})
}
