package rexdriver

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/words"
)

// OpenTab opens a tab and returns its first pane.
func (r *Rex) OpenTab(workspace, label string, member *staffing.MemberStart, hire *staffing.Hire, onTab func(string)) (name.PaneID, error) {
	session, err := rexid.ParseSession(workspace)
	if err != nil || session != r.session {
		return "", ErrUnbound
	}
	var a staffingfile.RexAttempt
	if hire == nil {
		a, err = r.startRex(member, "", "", "", 0)
	} else {
		a, err = r.store.StageHire(r.team, r.generation, *hire, member.Kind)
		if err != nil {
			return "", words.Errorf("hire.state-unavailable", i18n.English, err)
		}
		a, err = r.startStagedRex(a, member, "", "", "", 0)
	}
	if a.WindowID != "" {
		onTab(a.WindowID)
	}
	if err != nil {
		return name.PaneID(a.BlockID), err
	}
	return name.PaneID(a.BlockID), r.renameWindow(a.WindowID, label)
}

func (r *Rex) renameWindow(window, label string) error {
	return r.api("session.set_window_label", map[string]any{"window_id": window, "label": label})
}

// SplitMember starts the member in a split beside the given pane.
func (r *Rex) SplitMember(from name.PaneID, direction string, member *staffing.MemberStart) (name.PaneID, error) {
	return r.splitMember(from, direction, member, staffing.AgentRef{})
}

// SplitApplyMember opens a new pane for a member selected for Start by apply.
func (r *Rex) SplitApplyMember(from name.PaneID, direction string, member *staffing.MemberStart) (name.PaneID, error) {
	state, err := r.current()
	if err != nil {
		return "", err
	}
	previous, _ := state.Staffing().Agent(member.Name.String())
	return r.splitMember(from, direction, member, previous.Ref)
}

func (r *Rex) splitMember(from name.PaneID, direction string, member *staffing.MemberStart, previous staffing.AgentRef) (name.PaneID, error) {
	anchor, err := r.placement(from)
	if err != nil {
		return "", err
	}
	if previous.Pane == "" {
		a, err := r.startRex(member, anchor.BlockID, anchor.WindowID, direction, 50)
		return name.PaneID(a.BlockID), err
	}
	a, err := r.stageRexAfterPaneLoss(previous, member.Kind)
	if err != nil {
		return "", err
	}
	a, err = r.startStagedRex(a, member, anchor.BlockID, anchor.WindowID, direction, 50)
	return name.PaneID(a.BlockID), err
}

func (r *Rex) startRex(member *staffing.MemberStart, anchor, window, direction string, share float64) (staffingfile.RexAttempt, error) {
	var resume staffing.ConversationSelection
	if member.Resume != nil {
		resume.Ref = staffing.ConversationRef(member.Resume.SessionValue)
	}
	a, err := r.store.StageMemberStart(r.team, r.generation, member.Name.String(), member.Kind, resume)
	if err != nil {
		return a, err
	}
	return r.startStagedRex(a, member, anchor, window, direction, share)
}

func (r *Rex) startStagedRex(a staffingfile.RexAttempt, member *staffing.MemberStart, anchor, window, direction string, share float64) (staffingfile.RexAttempt, error) {
	program, env, err := r.planMember(member, a)
	if err != nil {
		return a, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, staffingfile.RexAttempt{}))
	}
	return r.placeBlock(a, staffingfile.RexAttempt{}, anchor, window, direction, share, member.Cwd, program, env)
}

func (r *Rex) stageRexAfterPaneLoss(previous staffing.AgentRef, kind agentkind.Kind) (staffingfile.RexAttempt, error) {
	_, found, readErr := r.LocatePane(previous.Pane)
	observed := staffing.PaneClose{Pane: previous.Pane, Result: staffing.Closed}
	switch {
	case readErr != nil:
		observed.Result = staffing.CloseUnreadable
	case found:
		observed.Result = staffing.PaneStillVisible
	}
	a, err := r.store.StageMemberAfterPaneLoss(r.team, previous, observed, kind)
	if readErr != nil {
		return a, readErr
	}
	return a, err
}

func (r *Rex) placeBlock(a, old staffingfile.RexAttempt, anchor, window, direction string, share float64, cwd string, program harness.Program, env map[string]string) (staffingfile.RexAttempt, error) {
	placed, err := r.runBlock(a, anchor, window, direction, share, cwd, program, env)
	if err != nil && placed.BlockID == "" {
		return placed, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, old))
	}
	return placed, err
}

func (r *Rex) planMember(member *staffing.MemberStart, a staffingfile.RexAttempt) (harness.Program, map[string]string, error) {
	env := rexadapter.PlacementEnv(member.PaneEnv())
	env[harness.EnvRexGeneration], env[harness.EnvRexAttempt] = r.generation.String(), a.ID
	program, err := harness.Lookup(member.Kind).Plan(harness.Invocation{
		Member: rexadapter.LaunchInput(member), Instance: r.team.String(), Generation: r.generation.String(), Attempt: a.ID, Env: env,
	})
	return program, env, err
}

func (r *Rex) runBlock(a staffingfile.RexAttempt, anchor, window, direction string, share float64, cwd string, plan harness.Program, env map[string]string) (staffingfile.RexAttempt, error) {
	start := rexclient.BlockStart{Cwd: cwd, Label: a.Label, Anchor: anchor, Window: window, Direction: direction, Share: share}
	windowID, blockID, err := rexclient.StartBlock(start, plan.Command, env, r.runPane)
	if err != nil {
		if plan.Discard != nil {
			_ = plan.Discard()
		}
		if errors.Is(err, rexclient.ErrMultipleBlocks) {
			err = errRexLayout
		}
		return a, err
	}
	a.BlockID, a.WindowID = blockID.String(), windowID.String()
	err = r.store.PlaceRexAttempt(r.team, r.generation, a, windowID, blockID)
	if err != nil {
		closeErr := r.closeAttempt(a)
		if closeErr == nil && a.InitialHire != (staffing.HireRef{}) {
			err = errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, staffingfile.RexAttempt{}))
		}
	}
	return a, err
}

// Rename sets the Rex pane label.
func (r *Rex) Rename(pane name.PaneID, label name.PaneLabel) error {
	a, err := r.placement(pane)
	if err != nil {
		return err
	}
	if a.Label != label.String() {
		return errRexLayout
	}
	return nil
}

// StartWatcher opens a split for the turn watcher.
func (r *Rex) StartWatcher(root name.PaneID, strip rexadapter.WatchStrip, placed func(name.PaneID)) error {
	anchor, err := r.placement(root)
	if err != nil {
		return err
	}
	a, err := r.store.StageWatcher(r.team, r.generation, strip.Name.String())
	if err != nil {
		return err
	}
	a, err = r.placeBlock(a, staffingfile.RexAttempt{}, anchor.BlockID, anchor.WindowID, "down", 100*(1-strip.Share), strip.Cwd, harness.Program{Command: strip.Command}, rexadapter.PlacementEnv(strip.Env))
	if a.BlockID != "" {
		placed(name.PaneID(a.BlockID))
	}
	return err
}

// PaneRows reads the pane height in terminal rows.
func (r *Rex) PaneRows(pane name.PaneID) (int, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return 0, err
	}
	size, err := rexBlockRead[struct{ Rows int }](r, block, "size")
	return size.Rows, err
}

// Resize moves the split boundary for a pane.
func (r *Rex) Resize(pane name.PaneID, direction string, move float64) (bool, error) {
	a, err := r.placement(pane)
	if err != nil {
		return false, err
	}
	view, err := r.readView(r.session)
	if err != nil {
		return false, err
	}
	for _, w := range view.Windows {
		if w.ID != a.WindowID {
			continue
		}
		for _, layer := range w.Layers {
			split := layer.Layout.Border(a.BlockID, direction)
			if split == nil {
				continue
			}
			ratio := split.Ratio + move
			if ratio <= 0 || ratio >= 1 {
				return false, nil
			}
			err := r.api("session.resize_pane", map[string]any{
				"direction": split.Direction, "before_block_id": split.Before.First(), "after_block_id": split.After.First(), "ratio": ratio})
			return err == nil, err
		}
	}
	return false, nil
}

func (r *Rex) closeBlock(block rexid.Block) error {
	return r.api("block.close", map[string]any{"block_id": block.String()})
}

func forgetRexAttempt(a staffingfile.RexAttempt) error {
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	return harness.Lookup(a.Kind).Forget(dir, a.ID)
}

func (r *Rex) closeAttempt(a staffingfile.RexAttempt) error {
	_, err := r.closeAttemptResult(a)
	return err
}

func (r *Rex) closeAttemptResult(a staffingfile.RexAttempt) (staffing.PaneCloseResult, error) {
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return staffing.CloseUnreadable, err
	}
	if err := r.closeBlock(block); err != nil {
		// The command can time out without a subsequent observation of the pane.
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return staffing.CloseUnreadable, err
		}
		return staffing.CloseRefused, err
	}
	// Once the block is gone, a cleanup error cannot roll a replacement
	// back to it. Team instance and worker down also clean their recorded attempts.
	_ = forgetRexAttempt(a)
	return staffing.Closed, nil
}

// ClosePane closes a registered Rex pane in its current session.
func (r *Rex) ClosePane(pane name.PaneID) error {
	return r.closeOwnedPane(pane, rexid.Window{})
}

func (r *Rex) closeOwnedPane(pane name.PaneID, window rexid.Window) error {
	checked := false
	err := r.store.WithGeneration(r.team, r.generation, func(state staffingfile.Reading) error {
		checked = true
		for _, owned := range state.OwnedRexPanes() {
			if owned.BlockID != pane.String() {
				continue
			}
			view, err := r.readDownView()
			if err != nil {
				return err
			}
			at, found, err := locateObservedPane(view, staffing.PaneRef(pane), r.call)
			if err != nil || !found || (window.String() != "" && at.Window != window) {
				return err
			}
			return r.closeAttemptIn(at.Session, owned)
		}
		return nil
	})
	if err == nil && !checked {
		return staffingfile.ErrRunChanged
	}
	return err
}

func (r *Rex) closeAttemptIn(session rexid.Session, attempt staffingfile.RexAttempt) error {
	current := *r
	current.session = session
	return current.closeAttempt(attempt)
}

// CloseWorkerDownPane rechecks the saved hire under the same lock used to close
// its pane. A stale down must not follow a rehire or a replacement.
func (r *Rex) CloseWorkerDownPane(pane name.PaneID, plan staffing.Down) error {
	return r.closeWorkerDown(plan, workerDownLocation{pane: pane})
}

// CloseWorkerDownTab applies the original pane list even if the tab gained a
// new pane after planning. Rex removes the tab when its last pane closes.
func (r *Rex) CloseWorkerDownTab(tab string, plan staffing.Down) error {
	window, err := rexid.ParseWindow(tab)
	if err != nil {
		return err
	}
	return r.closeWorkerDown(plan, workerDownLocation{window: window})
}

type workerDownLocation struct {
	pane   name.PaneID
	window rexid.Window
}

func (l workerDownLocation) matches(pane staffing.PaneRef, observedWindow rexid.Window) bool {
	if l.window.String() != "" {
		return observedWindow == l.window
	}
	return string(pane) == l.pane.String()
}

func (r *Rex) closeWorkerDown(plan staffing.Down, location workerDownLocation) error {
	confirmed := false
	err := r.store.WithGeneration(r.team, r.generation, func(state staffingfile.Reading) error {
		if !state.OwnsWorkerDown(plan) {
			return staffing.ErrRunChanged
		}
		confirmed = true
		view, err := r.readDownView()
		if err != nil {
			return err
		}
		panes := plan.Panes()
		for _, a := range state.OwnedRexPanes() {
			pane := staffing.PaneRef(a.BlockID)
			if !slices.Contains(panes, pane) {
				continue
			}
			at, found, err := locateObservedPane(view, pane, r.call)
			if err != nil {
				return err
			}
			if found && location.matches(pane, at.Window) {
				if err := r.closeAttemptIn(at.Session, a); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil && !confirmed {
		return staffing.ErrRunChanged
	}
	return err
}

// CloseTab closes a Rex tab.
func (r *Rex) CloseTab(raw string) error {
	window, err := rexid.ParseWindow(raw)
	if err != nil {
		return err
	}
	panes, err := r.Panes()
	if err != nil {
		return err
	}
	for _, p := range panes {
		if p.TabID == window.String() {
			if err := r.ClosePane(p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Rex) validateReplace(pane name.PaneID, member name.AgentName, live bool) error {
	if live {
		agent, err := r.Lookup(pane)
		if err != nil {
			return err
		}
		return agent.CheckLive(member.String())
	}
	vacant, err := r.Vacant(pane)
	if err == nil && staffing.CheckReplacementPane(staffing.PaneRef(pane), "", !vacant) == staffing.ReplacementBusyPane {
		return errRexLayout
	}
	return err
}

// ReplaceBlock starts the member in the existing layout and retires the old pane.
func (r *Rex) ReplaceBlock(pane, caller name.PaneID, member *staffing.MemberStart, live bool) (name.PaneID, error) {
	previous, err := r.placement(pane)
	if err != nil {
		return "", err
	}
	if err := r.validateReplace(pane, member.Name, live); err != nil {
		return "", err
	}
	if resume := member.Resume; resume != nil && resume.Replaces != (staffing.AgentRef{}) {
		if err := r.checkApplyResume(previous, resume); err != nil {
			return "", err
		}
	}
	attempt, err := r.store.ReplaceRexAttempt(r.team, r.generation, previous, staffing.PaneRef(caller), member.Kind)
	if err != nil {
		return "", err
	}
	program, env, err := r.planReplacement(previous, member, attempt)
	if err != nil {
		return "", err
	}
	if member.Resume != nil {
		attempt.SessionID = member.Resume.SessionValue
	}
	pane, _, err = r.placeReplacement(previous, member, attempt, false, program, env)
	return pane, err
}

func (r *Rex) planReplacement(previous staffingfile.RexAttempt, member *staffing.MemberStart, attempt staffingfile.RexAttempt) (harness.Program, map[string]string, error) {
	program, env, err := r.planMember(member, attempt)
	if err != nil {
		return program, env, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, attempt, previous))
	}
	return program, env, nil
}

func (r *Rex) placeReplacement(previous staffingfile.RexAttempt, member *staffing.MemberStart, a staffingfile.RexAttempt,
	focus bool, program harness.Program, env map[string]string) (name.PaneID, staffing.ReplacementResult, error) {
	// Split the old leaf, then close it so the new leaf inherits the same space.
	next, err := r.runBlock(a, previous.BlockID, previous.WindowID, "right", 50, member.Cwd, program, env)
	if err != nil {
		return "", staffing.ReplacementResult{}, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, previous))
	}
	if focus {
		if err := r.api("session.focus_block", map[string]any{"block_id": next.BlockID}); err != nil {
			// Focus failed before there was any old-pane close result.
			result, rollbackErr := r.rollbackReplacement(next, previous, staffing.CloseUnreadable)
			return "", result, errors.Join(err, rollbackErr)
		}
	}
	oldClose, err := r.closeAttemptResult(previous)
	if err != nil {
		if focus {
			err = errors.Join(err, r.api("session.focus_block", map[string]any{"block_id": previous.BlockID}))
		}
		result, rollbackErr := r.rollbackReplacement(next, previous, oldClose)
		return "", result, errors.Join(err, rollbackErr)
	}
	result, err := r.store.ReplacementClosed(r.team, r.generation, next, oldClose)
	return name.PaneID(next.BlockID), result, err
}

func (r *Rex) rollbackReplacement(next, old staffingfile.RexAttempt, oldClose staffing.PaneCloseResult) (staffing.ReplacementResult, error) {
	newClose, closeErr := r.closeAttemptResult(next)
	result, recordErr := r.store.RollBackReplacement(r.team, r.generation, next, old, oldClose, newClose)
	if closeErr != nil {
		return result, errors.Join(closeErr, recordErr)
	}
	return result, recordErr
}

func (r *Rex) runPane(cwd, label, anchor, direction string, share float64, program []string) ([]byte, error) {
	if r.run == nil {
		return rexclient.RunPane(r.ctx, r.session.String(), cwd, label, anchor, direction, share, program)
	}
	args := []string{"run", "-s", r.session.String(), "-c", cwd, "--label", label, "--keep-open", "--focus=false", "--shell=none", "--json"}
	if anchor != "" {
		args = append(args, "-b", anchor, "--split", direction, "--ratio", strconv.FormatFloat(share, 'f', 0, 64))
	}
	return r.run(r.ctx, nil, append(append(args, "--"), program...)...)
}
