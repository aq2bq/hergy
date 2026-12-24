package host

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

// OpenTab opens a tab and returns its first pane.
func (r *Rex) OpenTab(workspace, label string, member *staffing.MemberStart, onTab func(string)) (name.PaneID, error) {
	session, err := rexid.ParseSession(workspace)
	if err != nil || session != r.session {
		return "", ErrUnbound
	}
	a, err := r.startRex(member, "", "", "", 0)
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
	anchor, err := r.placement(from)
	if err != nil {
		return "", err
	}
	a, err := r.startRex(member, anchor.BlockID, anchor.WindowID, direction, 50)
	return name.PaneID(a.BlockID), err
}

func (r *Rex) startRex(member *staffing.MemberStart, anchor, window, direction string, share float64) (runningstate.RexAttempt, error) {
	var resume staffing.ConversationSelection
	if member.Resume != nil {
		resume.Ref = staffing.ConversationRef(member.Resume.SessionValue)
	}
	a, err := r.store.StageMemberStart(r.team, r.generation, member.Name.String(), member.Kind, resume)
	if err != nil {
		return a, err
	}
	program, env, err := r.planMember(member, a)
	if err != nil {
		return a, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, runningstate.RexAttempt{}))
	}
	return r.placeBlock(a, runningstate.RexAttempt{}, anchor, window, direction, share, member.Cwd, program, env)
}

func (r *Rex) placeBlock(a, old runningstate.RexAttempt, anchor, window, direction string, share float64, cwd string, program harness.Program, env map[string]string) (runningstate.RexAttempt, error) {
	placed, err := r.runBlock(a, anchor, window, direction, share, cwd, program, env)
	if err != nil && placed.BlockID == "" {
		return placed, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, old))
	}
	return placed, err
}

func (r *Rex) planMember(member *staffing.MemberStart, a runningstate.RexAttempt) (harness.Program, map[string]string, error) {
	env := frameEnv(member.PaneEnv())
	env[harness.EnvRexGeneration], env[harness.EnvRexAttempt] = r.generation.String(), a.ID
	program, err := harness.Lookup(member.Kind).Plan(harness.Invocation{
		Member: member, Team: r.team.String(), Generation: r.generation.String(), Attempt: a.ID, Env: env,
	})
	return program, env, err
}

// Only a path to a single-use environment file is saved with a Rex block.
// The shell unlinks it before exec, so profile secrets never reach Rex's env or argv.
func frameEnv(values map[string]string) map[string]string {
	env := make(map[string]string)
	for _, key := range []string{"PATH", "LANG", "REX_SERVER", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "HERGY_RELEASE", "HERGY_BIN"} {
		if val, ok := os.LookupEnv(key); ok && (key != "REX_SERVER" || val != "") {
			env[key] = val
		}
	}
	// Members and the watcher use the launcher's server to find their team.
	for key, val := range values {
		if key != "REX_SERVER" {
			env[key] = val
		}
	}
	return env
}

var envKey = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

func rexEnvFile(env map[string]string) (string, error) {
	file, err := os.CreateTemp("", "hergy-rex-env-*")
	if err != nil {
		return "", err
	}
	writeErr := writeRexEnv(file, env)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func writeRexEnv(file *os.File, env map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(env)) {
		if !envKey.MatchString(key) || strings.ContainsRune(env[key], 0) || key == "REX_BLOCK" {
			return fmt.Errorf("invalid Rex environment entry %q", key)
		}
		value := strings.ReplaceAll(env[key], "'", "'\"'\"'")
		if _, err := fmt.Fprintf(file, "%s='%s'\n", key, value); err != nil {
			return err
		}
	}
	return nil
}

const readRexEnv = `set -a
. "$1" || exit 125
set +a
/bin/rm -f -- "$1" || exit 125
shift
exec "$@"`

func (r *Rex) runBlock(a runningstate.RexAttempt, anchor, window, direction string, share float64, cwd string, plan harness.Program, env map[string]string) (runningstate.RexAttempt, error) {
	placedOK := false
	defer func() {
		if !placedOK && plan.Discard != nil {
			_ = plan.Discard()
		}
	}()
	if len(plan.Command) == 0 {
		return a, errors.New("rex program is empty")
	}
	file, err := rexEnvFile(env)
	if err != nil {
		return a, err
	}
	defer func() {
		if !placedOK {
			_ = os.Remove(file)
		}
	}()
	if direction == "down" {
		direction = "below"
	}
	if direction == "up" {
		direction = "above"
	}
	program := append([]string{"/bin/sh", "-c", readRexEnv, "hergy-rex", file}, plan.Command...)
	raw, err := r.runPane(cwd, a.Label, anchor, direction, share, program)
	if err != nil {
		return a, err
	}
	windowID, blockID, err := readPlacement(raw, window)
	if err != nil {
		return a, err
	}
	placedOK = true
	a.BlockID, a.WindowID = blockID.String(), windowID.String()
	err = r.store.PlaceRexAttempt(r.team, r.generation, a, windowID, blockID)
	if err != nil {
		_ = r.closeAttempt(a)
	}
	return a, err
}

func readPlacement(raw []byte, window string) (rexid.Window, rexid.Block, error) {
	placed, err := rexclient.DecodePlacement(raw)
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	if len(placed.Blocks) != 1 {
		return rexid.Window{}, rexid.Block{}, errRexLayout
	}
	blockID, err := rexid.ParseBlock(placed.Blocks[0])
	if err != nil {
		return rexid.Window{}, rexid.Block{}, err
	}
	if placed.Window != "" {
		window = placed.Window
	}
	windowID, err := rexid.ParseWindow(window)
	return windowID, blockID, err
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
func (r *Rex) StartWatcher(root name.PaneID, strip terminal.WatchStrip, placed func(name.PaneID)) error {
	anchor, err := r.placement(root)
	if err != nil {
		return err
	}
	a, err := r.store.NewRexAttempt(r.team, r.generation, strip.Name.String(), agentkind.Kind{})
	if err != nil {
		return err
	}
	a, err = r.placeBlock(a, runningstate.RexAttempt{}, anchor.BlockID, anchor.WindowID, "down", 100*(1-strip.Share), strip.Cwd, harness.Program{Command: strip.Command}, frameEnv(strip.Env))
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
			split := layer.Layout.border(a.BlockID, direction)
			if split == nil {
				continue
			}
			ratio := split.Ratio + move
			if ratio <= 0 || ratio >= 1 {
				return false, nil
			}
			err := r.api("session.resize_pane", map[string]any{
				"direction": split.Direction, "before_block_id": split.Before.first(), "after_block_id": split.After.first(), "ratio": ratio})
			return err == nil, err
		}
	}
	return false, nil
}

type rexNode struct {
	Block string `json:"block_id"`
	Split *rexSplit
}
type rexSplit struct {
	Direction     string
	Ratio         float64
	Before, After *rexNode
}

func (n *rexNode) first() string {
	if n == nil {
		return ""
	}
	if n.Split == nil {
		return n.Block
	}
	return n.Split.Before.first()
}
func (n *rexNode) contains(block string) bool {
	return n != nil && (n.Block == block || (n.Split != nil && (n.Split.Before.contains(block) || n.Split.After.contains(block))))
}
func (n *rexNode) border(block, direction string) *rexSplit {
	if n == nil || n.Split == nil || !n.contains(block) {
		return nil
	}
	if split := n.Split.Before.border(block, direction); split != nil {
		return split
	}
	if split := n.Split.After.border(block, direction); split != nil {
		return split
	}
	if direction == "down" && n.Split.Direction == "vertical" && n.Split.Before.contains(block) {
		return n.Split
	}
	return nil
}

func (r *Rex) closeBlock(block rexid.Block) error {
	return r.api("block.close", map[string]any{"block_id": block.String()})
}

func forgetRexAttempt(a runningstate.RexAttempt) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	return harness.Lookup(a.Kind).Forget(dir, a.ID)
}

func (r *Rex) closeAttempt(a runningstate.RexAttempt) error {
	block, err := rexid.ParseBlock(a.BlockID)
	if err != nil {
		return err
	}
	if err := r.closeBlock(block); err != nil {
		return err
	}
	// Once the block is gone, a cleanup error cannot roll a replacement
	// back to it. Team and worker down also clean their recorded attempts.
	_ = forgetRexAttempt(a)
	return nil
}

// ClosePane closes a Rex pane.
func (r *Rex) ClosePane(pane name.PaneID) error {
	checked := false
	err := r.store.WithGeneration(r.team, r.generation, func(state runningstate.State) error {
		checked = true
		view, err := r.readView(r.session)
		if err != nil {
			return err
		}
		for _, owned := range state.OwnedRexPanes() {
			if owned.BlockID == pane.String() && view.owns(owned) {
				return r.closeAttempt(owned)
			}
		}
		return nil
	})
	if err == nil && !checked {
		return runningstate.ErrRunChanged
	}
	return err
}

// CloseWorkerDownPane rechecks the saved hire under the same lock used to close
// its pane. A stale down must not follow a rehire or a replacement.
func (r *Rex) CloseWorkerDownPane(pane name.PaneID, plan staffing.Down) error {
	return r.closeWorkerDown(plan, func(a runningstate.RexAttempt) bool { return a.BlockID == pane.String() })
}

// CloseWorkerDownTab applies the original pane list even if the tab gained a
// new pane after planning. Rex removes the tab when its last pane closes.
func (r *Rex) CloseWorkerDownTab(tab string, plan staffing.Down) error {
	window, err := rexid.ParseWindow(tab)
	if err != nil {
		return err
	}
	return r.closeWorkerDown(plan, func(a runningstate.RexAttempt) bool { return a.WindowID == window.String() })
}

func (r *Rex) closeWorkerDown(plan staffing.Down, match func(runningstate.RexAttempt) bool) error {
	confirmed := false
	err := r.store.WithGeneration(r.team, r.generation, func(state runningstate.State) error {
		if !state.OwnsWorkerDown(plan) {
			return staffing.ErrRunChanged
		}
		confirmed = true
		view, err := r.readView(r.session)
		if err != nil {
			return err
		}
		panes := plan.Panes()
		for _, a := range state.OwnedRexPanes() {
			if slices.Contains(panes, staffing.PaneRef(a.BlockID)) && match(a) && view.owns(a) {
				if err := r.closeAttempt(a); err != nil {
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
	if err == nil && !vacant {
		return errRexLayout
	}
	return err
}

// ReplaceBlock starts the member in the existing layout and retires the old pane.
func (r *Rex) ReplaceBlock(pane name.PaneID, member *staffing.MemberStart, live bool) (name.PaneID, error) {
	previous, err := r.placement(pane)
	if err != nil {
		return "", err
	}
	if err := r.validateReplace(pane, member.Name, live); err != nil {
		return "", err
	}
	pane, _, err = r.replaceBlock(previous, member, false, func() (runningstate.RexAttempt, error) {
		return r.store.ReplaceRexAttempt(r.team, r.generation, previous, member.Kind)
	}, nil)
	return pane, err
}

func (r *Rex) replaceBlock(previous runningstate.RexAttempt, member *staffing.MemberStart, focus bool,
	reserve func() (runningstate.RexAttempt, error), check func() error) (name.PaneID, staffing.ReplacementResult, error) {
	a, err := reserve()
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	program, env, err := r.planMember(member, a)
	if err != nil {
		return "", staffing.ReplacementResult{}, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, previous))
	}
	if check != nil {
		if err := check(); err != nil {
			if program.Discard != nil {
				_ = program.Discard()
			}
			return "", staffing.ReplacementResult{}, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, previous))
		}
		a.SessionID = member.Resume.SessionValue
	}
	// Split the old leaf, then close it so the new leaf inherits the same space.
	next, err := r.runBlock(a, previous.BlockID, previous.WindowID, "right", 50, member.Cwd, program, env)
	if err != nil {
		return "", staffing.ReplacementResult{}, errors.Join(err, r.store.CancelRexAttempt(r.team, r.generation, a, previous))
	}
	if focus {
		if err := r.api("session.focus_block", map[string]any{"block_id": next.BlockID}); err != nil {
			result, rollbackErr := r.rollbackReplacement(next, previous)
			return "", result, errors.Join(err, rollbackErr)
		}
	}
	if err := r.closeAttempt(previous); err != nil {
		if focus {
			err = errors.Join(err, r.api("session.focus_block", map[string]any{"block_id": previous.BlockID}))
		}
		result, rollbackErr := r.rollbackReplacement(next, previous)
		return "", result, errors.Join(err, rollbackErr)
	}
	result, err := r.store.ReplacementClosed(r.team, r.generation, next, true)
	return name.PaneID(next.BlockID), result, err
}

func (r *Rex) rollbackReplacement(next, old runningstate.RexAttempt) (staffing.ReplacementResult, error) {
	if err := r.closeAttempt(next); err != nil {
		result, recordErr := r.store.ReplacementClosed(r.team, r.generation, next, false)
		return result, errors.Join(err, recordErr)
	}
	return staffing.ReplacementResult{}, r.store.RestoreRexAttempt(r.team, r.generation, next, old)
}

func (r *Rex) runPane(cwd, label, anchor, direction string, share float64, program []string) ([]byte, error) {
	if r.run == nil {
		return rexcmd.RunPane(r.ctx, r.session.String(), cwd, label, anchor, direction, share, program)
	}
	args := []string{"run", "-s", r.session.String(), "-c", cwd, "--label", label, "--keep-open", "--focus=false", "--shell=none", "--json"}
	if anchor != "" {
		args = append(args, "-b", anchor, "--split", direction, "--ratio", strconv.FormatFloat(share, 'f', 0, 64))
	}
	return r.run(r.ctx, nil, append(append(args, "--"), program...)...)
}
