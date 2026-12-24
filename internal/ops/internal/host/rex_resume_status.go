package host

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

// RexResumeStatus carries the two independent resume checks for a live pane.
type RexResumeStatus struct {
	Label   string
	File    rexrules.Mismatch
	Managed bool
	Server  rexrules.Reason
}

// RexResumeStatuses observes the registered live member and watcher blocks.
// Both rule checks run inside the argv reader, so the values never leave it.
func (r *RexReader) RexResumeStatuses(ctx context.Context, state runningstate.State, watchers []turns.WatcherPane, rules, owned []rexrules.Rule) ([]RexResumeStatus, error) {
	return rexRead(ctx, r, func(ctx context.Context, f *rexFeed) ([]RexResumeStatus, error) {
		var checks []RexResumeStatus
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
		slices.SortFunc(checks, func(a, b RexResumeStatus) int { return strings.Compare(a.Label, b.Label) })
		return checks, nil
	})
}

func (f *rexFeed) resumeStatus(ctx context.Context, state runningstate.State, attempt runningstate.RexAttempt, rules, owned []rexrules.Rule) (RexResumeStatus, bool) {
	key := rexBlockKey{state.Launch().Workspace.ID, attempt.BlockID}
	block := f.blocks[key]
	if block == nil || block.attempt.ID != attempt.ID || block.run.Generation() != state.Generation() || block.err != nil {
		return RexResumeStatus{}, false
	}
	process := resumeProcess(block.process, attempt.Kind, state.Launch().Executable)
	if process.PID <= 0 {
		return RexResumeStatus{}, false
	}
	read := resumeFileStatus(attempt, process, rules, owned)
	read.Label = attempt.Label
	read.Server = f.resumeReason(ctx, key)
	return read, true
}

func (f *rexFeed) externalWatcherStatus(ctx context.Context, state runningstate.State, watcher turns.WatcherPane, rules, owned []rexrules.Rule) (RexResumeStatus, bool) {
	session, err := rexBlockSession(watcher.Block, func(method string, args, out any) error {
		return f.call(ctx, method, args, out)
	})
	if err != nil {
		return RexResumeStatus{}, false
	}
	key := rexBlockKey{session: session.String(), block: watcher.Block.String()}
	var observed rexProcess
	if err := f.blockCall(ctx, key, "process", struct{}{}, &observed); err != nil ||
		observed.Foreground.PID != watcher.PID || !observed.isWatcher("") {
		return RexResumeStatus{}, false
	}
	attempt := runningstate.RexAttempt{Label: state.Name().Observation().Watcher().String()}
	read := resumeFileStatus(attempt, observed.Foreground, rules, owned)
	if read.Label == "" {
		return RexResumeStatus{}, false
	}
	read.Server = f.resumeReason(ctx, key)
	return read, true
}

func resumeFileStatus(attempt runningstate.RexAttempt, process rexProcessIdentity, rules, owned []rexrules.Rule) RexResumeStatus {
	var read RexResumeStatus
	read.File, _ = rexcmd.CheckLocalArgs(process.PID, func(argv []string) rexrules.Mismatch {
		if attempt.Kind == "" && (len(argv) < 2 || argv[1] != "turns") {
			return rexrules.Mismatch{}
		}
		read.Label = attempt.Label
		read.Managed = checkPlacedResume(attempt, owned, argv, process).Fits()
		return checkPlacedResume(attempt, rules, argv, process)
	})
	return read
}

func resumeProcess(p rexProcess, kind, bin string) rexProcessIdentity {
	if p.LastExit != nil || p.Foreground.PID <= 0 {
		return rexProcessIdentity{}
	}
	switch kind {
	case "":
		if p.isWatcher(bin) {
			return p.Foreground
		}
	case "opencode":
		for _, possible := range slices.Concat([]rexProcessIdentity{p.Foreground, p.Child}, p.Ancestors) {
			if possible.PID > 0 && (possible.Path == bin || possible.Name == "hergy") {
				return possible
			}
		}
	default:
		for _, candidate := range []rexProcessIdentity{p.Foreground, p.Child} {
			if candidate.PID > 0 && (candidate.Name == kind || filepath.Base(candidate.Argv0) == kind) {
				return candidate
			}
		}
	}
	return rexProcessIdentity{}
}

func checkPlacedResume(attempt runningstate.RexAttempt, rules []rexrules.Rule, argv []string, process rexProcessIdentity) rexrules.Mismatch {
	if attempt.Kind != "" {
		return harness.Lookup(attempt.Kind).CheckRexResume(rules, argv, process.Cwd, attempt.SessionID)
	}
	if len(argv) != 0 && argv[0] == filepath.Base(process.Path) && filepath.IsAbs(process.Path) {
		argv = slices.Clone(argv)
		argv[0] = process.Path
	}
	return rexrules.CheckWatcher(rules, argv, process.Cwd)
}

var rexReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func (f *rexFeed) resumeReason(ctx context.Context, key rexBlockKey) rexrules.Reason {
	var records struct {
		Records []struct {
			Chosen, Trusted bool
			Reason          string `json:"untrusted_reason"`
		}
	}
	if err := f.blockCall(ctx, key, "program_resume_records", struct{}{}, &records); err != nil {
		return ""
	}
	for _, record := range records.Records {
		if record.Chosen && !record.Trusted {
			if rexReason.MatchString(record.Reason) {
				return rexrules.Reason(record.Reason)
			}
			return "untrusted"
		}
	}
	return ""
}
