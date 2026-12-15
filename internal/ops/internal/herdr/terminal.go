package herdr

import (
	"errors"
	"syscall"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/protocol"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

var _ terminal.Driver = (*Herdr)(nil)

// TurnEnd reports the completion evidence available from herdr.
func (*Herdr) TurnEnd() terminal.TurnEnd { return terminal.HookOrObservedStop }

// Lookup reads a live agent and classifies authoritative absence.
func (h *Herdr) Lookup(target name.Target) (terminal.Agent, error) {
	agent, err := h.Agent(target)
	if protocol.ErrorCode(err) == AgentNotFound {
		err = &terminal.Failure{Kind: terminal.Gone, Cause: err}
	}
	return agent, err
}

// OpenTab opens the shell that will host the first member.
func (h *Herdr) OpenTab(workspace, label string, first *definition.Start, onTab func(string)) (name.PaneID, error) {
	return h.CreateTab(workspace, label, first.Cwd, first.PaneEnv(), onTab)
}

// SplitMember adds a shell beside the anchor.
func (h *Herdr) SplitMember(from name.PaneID, direction string, member *definition.Start) (name.PaneID, error) {
	return h.Split(from, direction, member.Cwd, member.PaneEnv())
}

// StartWatcher runs the turn watcher in a split below the members.
func (h *Herdr) StartWatcher(root name.PaneID, strip terminal.WatchStrip, placed func(name.PaneID)) error {
	pane, err := h.SplitRatio(root, "down", strip.Share, strip.Cwd, strip.Env)
	if err != nil {
		return err
	}
	placed(pane)
	if err := h.Rename(pane, strip.Name); err != nil {
		return err
	}
	return h.Run(pane, strip.Command)
}

// Begin starts a member in its prepared shell.
func (h *Herdr) Begin(member *definition.Start, pane name.PaneID, timeoutMS int) error {
	err := h.Start(member, pane, timeoutMS)
	if StartupBlocked(err) {
		return &terminal.Failure{Kind: terminal.StartupQuestion, Cause: err}
	}
	return err
}

// Bootstrap submits and confirms the initial prompt.
func (h *Herdr) Bootstrap(target name.Target, text i18n.AgentText, now func() time.Time, pause func(time.Duration) error) error {
	err := h.ConfirmShownPrompt(target, text, now, pause)
	_, unseen := errors.AsType[*Unseen](err)
	switch code := protocol.ErrorCode(err); {
	case unseen, code == "agent_prompt_stalled", code == "timeout", code == "agent_blocked":
		return &terminal.Failure{Kind: terminal.Unconfirmed, Cause: err}
	}
	return err
}

// Interrupt sends Escape to the running harness.
func (h *Herdr) Interrupt(target name.Target) error { return h.SendKeys(target, "esc") }

func (p ProcessInfo) vacant() bool { return p.Pgid == p.ShellPID }

// Vacant checks whether the foreground process group is the shell.
func (h *Herdr) Vacant(pane name.PaneID) (bool, error) {
	info, err := h.PaneProcessInfo(pane)
	return err == nil && info.vacant(), err
}

// StopGroup is the default for Release. WithStopGroup preserves the
// launcher's existing injection point without putting process groups in Rex.
func StopGroup(pgid int) error { return syscall.Kill(-pgid, syscall.SIGTERM) }

// WithStopGroup supplies the stop operation passed to refresh.
func (h Herdr) WithStopGroup(stop func(int) error) *Herdr {
	h.stopGroup = stop
	return &h
}

// Release stops the foreground harness while retaining its shell.
func (h *Herdr) Release(pane name.PaneID, member name.HerdrName) error {
	info, err := h.PaneProcessInfo(pane)
	if err != nil || info.vacant() {
		return err
	}
	if err := h.stopGroup(info.Pgid); err != nil {
		return i18n.Errorf("error.kill_failed", member.String(), err)
	}
	return nil
}

// Replacement keeps the shell and environment that survive Release.
func (h *Herdr) Replacement(pane name.PaneID, _ *definition.Start) (name.PaneID, error) {
	return pane, nil
}
