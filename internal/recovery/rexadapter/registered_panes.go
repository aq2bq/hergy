package rexadapter

import (
	"context"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// RegisteredPaneEffects supplies the current registration and the Rex reads
// and placement effects needed by one Recovery watcher.
type RegisteredPaneEffects interface {
	Context() context.Context
	ResolveRegisteredBlock(name.PaneID) (rexid.Block, error)
	ReadBlock(rexid.Block, string, any) error
	CaptureBlock(rexid.Block, string) (string, error)
	RegisteredAgent(staffing.AgentRef) (staffing.Agent, error)
	//hergy:reference internal/recovery/rexadapter
	ReplaceApprovedPane(pane, caller name.PaneID, member *staffing.MemberStart, inheritFocus bool,
		approval staffing.RecoveryReplacement, observe func(rexid.Block) (staffing.ReplacementObservation, error)) (name.PaneID, staffing.ReplacementResult, error)
}

// PaneReader shares transcript observations across one watcher's pane reads.
type PaneReader struct {
	rex  RegisteredPaneEffects
	live LiveReader
}

// NewPaneReader connects a watcher's Recovery observations to its Rex session.
func NewPaneReader(rex RegisteredPaneEffects) *PaneReader { return &PaneReader{rex: rex} }

// ReadRecoveryPane observes the process in a registered pane.
func (r *PaneReader) ReadRecoveryPane(pane name.PaneID) (recovery.PaneObservation, error) {
	block, err := r.rex.ResolveRegisteredBlock(pane)
	if err != nil {
		return recovery.PaneObservation{}, err
	}
	return r.readPane(block)
}

func (r *PaneReader) readPane(block rexid.Block) (recovery.PaneObservation, error) {
	return ReadPane(r.rex.Context(), staffing.PaneRef(block.String()), r.readBlock(block),
		func() (string, error) { return r.rex.CaptureBlock(block, "text") })
}

// ReadLiveRecoveryPane observes the registered process, its tty and transcript.
func (r *PaneReader) ReadLiveRecoveryPane(pane name.PaneID, start staffing.MemberStart, session string) (recovery.PaneObservation, error) {
	block, err := r.rex.ResolveRegisteredBlock(pane)
	if err != nil {
		return recovery.PaneObservation{}, err
	}
	return r.readLivePane(block, start, session)
}

func (r *PaneReader) readLivePane(block rexid.Block, start staffing.MemberStart, session string) (recovery.PaneObservation, error) {
	return r.live.ReadLivePane(r.rex.Context(), staffing.PaneRef(block.String()), start, session, r.readBlock(block),
		func() (string, error) { return r.rex.CaptureBlock(block, "vt") })
}

func (r *PaneReader) readBlock(block rexid.Block) func(string, any) error {
	return func(method string, out any) error { return r.rex.ReadBlock(block, method, out) }
}

// RecoverySession asks Staffing to choose a conversation using Rex's observation.
func (r *PaneReader) RecoverySession(ref staffing.AgentRef) (staffing.ConversationRef, error) {
	agent, err := r.rex.RegisteredAgent(ref)
	if err != nil {
		return "", err
	}
	block, err := rexid.ParseBlock(string(ref.Pane))
	if err != nil {
		return "", err
	}
	observed := ChosenConversation(r.readBlock(block), agent.Kind)
	return agent.Conversation.ForRecovery(observed)
}

// ReplaceRecoveryPane supplies the fresh read for the approved replacement.
func (r *PaneReader) ReplaceRecoveryPane(p recovery.PaneObservation, member *staffing.MemberStart, inheritFocus bool,
	approval staffing.RecoveryReplacement) (name.PaneID, staffing.ReplacementResult, error) {
	return r.rex.ReplaceApprovedPane(name.PaneID(p.Pane), staffingrex.CallerPane(), member, inheritFocus, approval, func(block rexid.Block) (staffing.ReplacementObservation, error) {
		var fresh recovery.PaneObservation
		var err error
		if p.NeedsLiveReplacementRecheck() {
			fresh, err = r.readLivePane(block, *member, member.Resume.SessionValue)
		} else {
			fresh, err = r.readPane(block)
		}
		return staffing.ReplacementObservation{
			Pane: fresh.Pane, Presence: uint8(fresh.Presence), State: string(fresh.State),
			PID: fresh.PID, LastInput: fresh.LastInput, Screen: fresh.Screen, Started: fresh.Started,
		}, err
	})
}

// RecipientPresence reads the registered block when a delivery decision needs
// to distinguish a live recipient from an exited one. A missing placement is
// authoritative absence, while an unreadable placement gives no evidence.
func (r *PaneReader) RecipientPresence(ref staffing.AgentRef) (recovery.Presence, bool) {
	block, err := r.rex.ResolveRegisteredBlock(name.PaneID(ref.Pane))
	if staffingrex.Is(err, staffingrex.Gone) {
		return recovery.Exited, false
	}
	if err != nil {
		return recovery.Unavailable, false
	}
	observed, err := r.readPane(block)
	if err != nil {
		return recovery.Unavailable, false
	}
	return observed.Presence, true
}
