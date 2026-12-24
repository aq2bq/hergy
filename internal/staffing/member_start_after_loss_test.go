package staffing

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestStageAfterPaneLossRequiresAbsenceOfTheExactInvocation(t *testing.T) {
	const label = "demo-lead"
	kind := agentkind.FromProfile("claude")
	old := Invocation{
		ID: "former", Label: label, Kind: kind, Pane: "former-pane", Window: "window",
		Conversation: Conversation{SeenPane: "former-pane", Reported: "former-conversation"},
	}
	for _, test := range []struct {
		name      string
		edit      func(*AgentRef, *PaneClose, *Registration)
		wantError bool
	}{
		{name: "confirmed missing"},
		{name: "unreadable", edit: func(_ *AgentRef, read *PaneClose, _ *Registration) { read.Result = CloseUnreadable }, wantError: true},
		{name: "visible", edit: func(_ *AgentRef, read *PaneClose, _ *Registration) { read.Result = PaneStillVisible }, wantError: true},
		{name: "different observed pane", edit: func(_ *AgentRef, read *PaneClose, _ *Registration) { read.Pane = "other-pane" }, wantError: true},
		{name: "changed invocation", edit: func(ref *AgentRef, _ *PaneClose, _ *Registration) { ref.ID = "stale" }, wantError: true},
		{name: "in-flight request", edit: func(_ *AgentRef, _ *PaneClose, reg *Registration) {
			reg.Invocations[label] = Invocation{ID: "pending", Label: label, Kind: kind}
		}, wantError: true},
		{name: "replacement cleanup pending", edit: func(_ *AgentRef, _ *PaneClose, reg *Registration) {
			reg.Replacements = map[string]Replacement{label: {Request: old.ID, Stage: CleanupPending}}
		}, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reg := Registration{Ref: "launch", Invocations: map[string]Invocation{label: old}}
			prior := AgentRef{Member: MemberRef{Launch: reg.Ref, Name: label}, ID: old.ID, Pane: old.Pane}
			read := PaneClose{Pane: old.Pane, Result: Closed}
			if test.edit != nil {
				test.edit(&prior, &read, &reg)
			}
			launch := Restore(reg)
			request, err := launch.StageAfterPaneLoss(prior, read, "fresh", kind)
			if test.wantError {
				if !errors.Is(err, ErrRunChanged) {
					t.Fatalf("staging error = %v", err)
				}
				if got, ok := launch.Invocation(label); !ok || got != reg.Invocations[label] {
					t.Fatalf("refused start modified the registration: %+v", got)
				}
				return
			}
			if err != nil || request.Member != prior.Member || request.Resume.Ref != "" {
				t.Fatalf("start request = %+v, %v", request, err)
			}
			if err := launch.Cancel(request, Invocation{}); err != nil {
				t.Fatal(err)
			}
			if retained, ok := launch.Invocation(label); !ok || retained != old {
				t.Fatalf("canceled apply dropped the previous participation: %+v", retained)
			}
			request, err = launch.StageAfterPaneLoss(prior, read, "retry", kind)
			if err != nil {
				t.Fatal(err)
			}
			if err := launch.Place(request, "window", "fresh-pane", ""); err != nil {
				t.Fatal(err)
			}
			agent, ok := launch.Agent(label)
			if !ok || agent.Ref.Member != prior.Member || agent.Ref.ID != "retry" || agent.Ref.Pane != "fresh-pane" || agent.Conversation.Active() != "" {
				t.Fatalf("fresh agent = %+v", agent)
			}
			if len(launch.Registration().Replacements) != 0 {
				t.Fatal("successful apply left the already absent pane registered for cleanup")
			}
		})
	}
}
