package host

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient"
)

type rexServerStatus struct {
	Instance string `json:"instance_id"`
}

func rexInstance(call func(string, any, any) error) (string, error) {
	var status rexServerStatus
	if err := call("server.status", struct{}{}, &status); err != nil {
		return "", err
	}
	if status.Instance == "" {
		return "", errors.New("Rex server.status did not report an instance_id")
	}
	return status.Instance, nil
}

// Instance identifies the running Rex server.
func (r *Rex) Instance() (string, error) {
	return rexFromControl(r, rexInstance)
}

// Keep the existing feed on the shared shell classification during migration.
func (p rexProcess) shellCandidate() bool {
	return rexadapter.ShellCandidate(rexclient.Process(p))
}

func (r *Rex) readRecoveryBlock(block rexid.Block) func(string, any) error {
	return func(method string, out any) error {
		return rexclient.BlockCall(r.call, r.session.String(), block.String(), method, struct{}{}, out)
	}
}

// ReadRecoveryPane reads a registered block while its member is in recovery.
func (r *Rex) ReadRecoveryPane(pane name.PaneID) (recovery.PaneObservation, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return recovery.PaneObservation{}, err
	}
	return r.readRecoveryPane(block)
}

func (r *Rex) readRecoveryPane(block rexid.Block) (recovery.PaneObservation, error) {
	return rexadapter.ReadPane(r.ctx, staffing.PaneRef(block.String()), r.readRecoveryBlock(block),
		func() (string, error) { return r.capture(block) })
}

// ReadLiveRecoveryPane checks the live agent and its own tty and transcript.
func (r *Rex) ReadLiveRecoveryPane(pane name.PaneID, start staffing.MemberStart, session string) (recovery.PaneObservation, error) {
	block, err := r.blockFor(pane)
	if err != nil {
		return recovery.PaneObservation{}, err
	}
	return r.readLiveRecoveryPane(block, start, session)
}

type liveTurnHistory = *rexadapter.LiveHistory

func (r *Rex) readLiveRecoveryPane(block rexid.Block, start staffing.MemberStart, session string) (recovery.PaneObservation, error) {
	key := start.Name.String()
	history := r.liveTurns[key]
	if history == nil {
		history = &rexadapter.LiveHistory{}
		if r.liveTurns == nil {
			r.liveTurns = make(map[string]liveTurnHistory)
		}
		r.liveTurns[key] = history
	}
	return history.ReadLivePane(r.ctx, staffing.PaneRef(block.String()), start, session, r.readRecoveryBlock(block),
		func() (string, error) { return r.captureLiveRecovery(block) })
}

func (r *Rex) captureLiveRecovery(block rexid.Block) (string, error) {
	return rexFromControl(r, func(call func(string, any, any) error) (string, error) {
		return formatRexAs(func(method string, args, out any) error {
			return call(terminalMethod+method, map[string]any{"session_id": r.session.String(), "block_id": block.String(), "args": args}, out)
		}, func() bool { return true }, "vt")
	})
}

// RecoverySession asks Staffing which observed conversation to resume.
func (r *Rex) RecoverySession(ref staffing.AgentRef) (staffing.ConversationRef, error) {
	state, err := r.current()
	if err != nil {
		return "", err
	}
	agent, exists := state.Staffing().AgentAt(ref.Member.Name, ref.ID, ref.Pane)
	if !exists || agent.Ref != ref {
		return "", staffing.ErrRunChanged
	}
	block, err := rexid.ParseBlock(string(ref.Pane))
	if err != nil {
		return "", err
	}
	observed := rexadapter.ChosenConversation(r.readRecoveryBlock(block), agent.Kind)
	return agent.Conversation.ForRecovery(observed)
}

// ReplaceRecoveryPane resumes the approved conversation and closes the old pane.
func (r *Rex) ReplaceRecoveryPane(p recovery.PaneObservation, member *staffing.MemberStart, inheritFocus bool,
	authorize func(staffing.Agent, staffing.ReplacementRequest) recovery.ReplacementApproval) (name.PaneID, staffing.ReplacementResult, error) {
	view, run, err := r.observation()
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	block, err := rexid.ParseBlock(string(p.Pane))
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	old, err := rexPlacement(view, run, name.PaneID(p.Pane))
	if err != nil {
		return "", staffing.ReplacementResult{}, err
	}
	if member.Resume == nil || member.Resume.SessionValue == "" || old.Label != member.Name.String() || authorize == nil {
		return "", staffing.ReplacementResult{}, errRexLayout
	}
	var approval recovery.ReplacementApproval
	return r.replaceBlock(old, member, inheritFocus && view.focuses(old.BlockID), func() (runningstate.RexAttempt, error) {
		return r.store.ReplaceAttempt(r.team, r.generation, old, member.Kind,
			func(launch *staffing.Launch, current staffing.Agent, request staffing.ReplacementRequest, id staffing.InvocationID, kind agentkind.Kind) error {
				approval = authorize(current, request)
				_, err := approval.Begin(launch, id, kind)
				return err
			})
	}, func() error {
		var fresh recovery.PaneObservation
		var readErr error
		if p.Presence == recovery.Live {
			fresh, readErr = r.readLiveRecoveryPane(block, *member, member.Resume.SessionValue)
		} else {
			fresh, readErr = r.readRecoveryPane(block)
		}
		if readErr != nil {
			return readErr
		}
		return approval.ConfirmPane(fresh, time.Now())
	})
}
