package rexadapter

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRecoverySessionKeepsSelectionUntilThatInvocationReports(t *testing.T) {
	launch, original := recoverySessionLaunch(t)
	rex := &recoverySessionRex{launch: launch, read: func(out any) error {
		return json.Unmarshal([]byte(`{"records":[]}`), out)
	}}
	reader := NewPaneReader(rex)
	const selected = "original"
	const reported = "actually-started"

	first := placeRecoverySession(t, launch, original, "first", "block:01a27827-3a33-7c5c-b1d2-efc82d98023d", selected)
	rex.pane = first.Ref.Pane
	// The first replacement did not become ready or report a conversation.
	retry, err := reader.RecoverySession(first.Ref)
	if err != nil || retry != selected {
		t.Fatalf("retry session = %q, %v", retry, err)
	}

	second := placeRecoverySession(t, launch, first, "second", "block:01a27827-3a33-7c5c-b1d2-efc82d98023e", retry)
	rex.pane = second.Ref.Pane
	if _, err := launch.ReportConversation(second.Ref, second.Kind, reported); err != nil {
		t.Fatal(err)
	}
	if id, err := reader.RecoverySession(second.Ref); err != nil || id != reported {
		t.Fatalf("after report session = %q, %v", id, err)
	}
	agent, _ := launch.CurrentAgent(second.Ref)
	if agent.Conversation.Selected.Ref != selected || agent.Conversation.Reported != reported {
		t.Fatalf("selection or report lost: %+v", agent.Conversation)
	}
}

func TestRecoverySessionPrefersRexChosenOverRegisteredConversation(t *testing.T) {
	launch, agent := recoverySessionLaunch(t)
	rex := &recoverySessionRex{launch: launch, pane: agent.Ref.Pane}
	reader := NewPaneReader(rex)
	const registered = "11111111-2222-4333-8444-555555555555"
	const chosen = "22222222-3333-4444-8555-666666666666"
	if _, err := launch.ReportConversation(agent.Ref, agent.Kind, registered); err != nil {
		t.Fatal(err)
	}

	t.Run("chosen record", func(t *testing.T) {
		rex.read = func(out any) error {
			return json.Unmarshal([]byte(`{"records":[
				{"chosen":false,"command":["codex","resume","`+registered+`"]},
				{"chosen":true,"command":["codex","resume","`+chosen+`"]}
			]}`), out)
		}
		if id, err := reader.RecoverySession(agent.Ref); err != nil || id != chosen {
			t.Fatalf("session = %q, %v, want Rex's chosen session", id, err)
		}
	})

	t.Run("unreadable records", func(t *testing.T) {
		unavailable := errors.New("Rex resume history unavailable")
		rex.read = func(any) error { return unavailable }
		if id, err := reader.RecoverySession(agent.Ref); id != "" || !errors.Is(err, unavailable) {
			t.Fatalf("session = %q, %v, want a read error", id, err)
		}
	})
}

type recoverySessionRex struct {
	RegisteredPaneEffects
	launch *staffing.Launch
	pane   staffing.PaneRef
	read   func(any) error
}

func (r *recoverySessionRex) RegisteredAgent(ref staffing.AgentRef) (staffing.Agent, error) {
	agent, ok := r.launch.CurrentAgent(ref)
	if !ok {
		return staffing.Agent{}, staffing.ErrRunChanged
	}
	return agent, nil
}

func (r *recoverySessionRex) ReadBlock(block rexid.Block, method string, out any) error {
	if staffing.PaneRef(block.String()) != r.pane || method != "program_resume_records" {
		return errors.New("unexpected Rex read")
	}
	return r.read(out)
}

func recoverySessionLaunch(t *testing.T) (*staffing.Launch, staffing.Agent) {
	t.Helper()
	const label = "demo-lead"
	launch := staffing.Restore(staffing.Registration{Ref: "generation", Instance: "demo",
		Invocations: map[string]staffing.Invocation{
			label: {Label: label, ID: "original", Kind: agentkind.FromRecord("codex"),
				Window: "window", Pane: "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"},
		},
	})
	agent, ok := launch.Agent(label)
	if !ok {
		t.Fatal("missing original agent")
	}
	return launch, agent
}

func placeRecoverySession(t *testing.T, launch *staffing.Launch, previous staffing.Agent,
	id staffing.InvocationID, pane staffing.PaneRef, selected staffing.ConversationRef) staffing.Agent {
	t.Helper()
	request, requestErr := launch.RequestReplacement(previous.Ref, "")
	if requestErr != nil {
		t.Fatal("missing replacement request")
	}
	next, err := launch.BeginReplacement(request, id, previous.Kind)
	if err != nil {
		t.Fatal(err)
	}
	next.Resume = staffing.ConversationSelection{Ref: selected}
	if err := launch.Place(next, "window", pane, selected); err != nil {
		t.Fatal(err)
	}
	ref := staffing.AgentRef{Member: next.Member, ID: next.ID, Pane: pane}
	if _, err := launch.ReplacementClosed(ref, staffing.Closed); err != nil {
		t.Fatal(err)
	}
	agent, ok := launch.CurrentAgent(ref)
	if !ok {
		t.Fatal("missing replacement agent")
	}
	return agent
}
