package rexadapter

import (
	"fmt"
	"io"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/words"
)

// ControlTerminal supplies the observations and effects for manual turn control.
type ControlTerminal interface {
	Lookup(domainname.Target) (staffingrex.Agent, error)
	Interrupt(domainname.Target) error
	Prompt(domainname.Target, i18n.AgentText) error
}

// Nudge sends the already attributed text if the member can receive it.
func Nudge(terminal ControlTerminal, member domainname.AgentName, text i18n.AgentText, out io.Writer) error {
	agent, err := terminal.Lookup(member)
	if err != nil {
		return err
	}
	if !turntaking.CanNudge(readiness(agent.RexStatus())) {
		return words.Errorf("control.nudge-state", i18n.English, member.String(), agent.Status)
	}
	if err := terminal.Prompt(member, text); err != nil {
		return err
	}
	fmt.Fprintf(out, i18n.T("send.sent"), member.String(), text)
	return nil
}

// StopNotStopped reports that the member remained working after two Escapes.
// The caller can suggest refreshing the member in this case.
type StopNotStopped struct{ Member string }

func (e StopNotStopped) Error() string {
	return i18n.Tf("error.stop_not_stopped", e.Member)
}

// Stop carries out the interruption plan, retaining the member's conversation.
// It reports success to the caller when an Escape was followed by a reading
// that counted as no longer working.
func Stop(terminal ControlTerminal, member domainname.AgentName, selfPane domainname.PaneID, out io.Writer, now func() time.Time, pause func(time.Duration)) (turntaking.StopAction, error) {
	agent, err := terminal.Lookup(member)
	if err != nil {
		return turntaking.StopNothing, err
	}
	action := turntaking.PlanStop(readiness(agent.RexStatus()), staffing.PaneRef(selfPane), staffing.PaneRef(agent.PaneID))
	var sent int
	var sentAt time.Time
	var wait time.Duration
	for {
		switch action {
		case turntaking.StopNothing:
			fmt.Fprintf(out, i18n.T("stop.not_working"), member.String(), agent.Status)
			return action, nil
		case turntaking.StopRefuseSelf:
			return action, words.Errorf("control.stop-self", i18n.English, member.String())
		case turntaking.StopSendEscape:
			if err := terminal.Interrupt(member); err != nil {
				return turntaking.StopNothing, err
			}
			sent++
			sentAt = now()
		case turntaking.StopWait:
			pause(wait)
		case turntaking.StopNoLongerWorking:
			fmt.Fprintf(out, i18n.T("stop.stopped"), member.String())
			return action, nil
		case turntaking.StopEscapesExhausted:
			return action, StopNotStopped{Member: member.String()}
		}
		// An agent that disappeared yields an empty observation. Any other
		// lookup error still aborts the command.
		reading, _, err := staffingrex.Optional(terminal.Lookup(member))
		if err != nil {
			return turntaking.StopNothing, err
		}
		action, wait = turntaking.StopUntilNoLongerWorking(readiness(reading.RexStatus()), sent, sentAt, now)
	}
}
