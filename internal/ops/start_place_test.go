package ops

import (
	"os"
	"slices"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/herdrcli"
)

type newWorkspacePort struct {
	Port
	events []string
}

func (p *newWorkspacePort) JSON(args ...string) (map[string]any, error) {
	switch {
	case slices.Equal(args, []string{"workspace", "list"}):
		p.events = append(p.events, "list")
		return map[string]any{"workspaces": []any{map[string]any{"workspace_id": "w9", "label": "existing"}}}, nil
	case slices.Equal(args[:2], []string{"workspace", "create"}):
		p.events = append(p.events, "create")
		return map[string]any{"workspace": map[string]any{"workspace_id": "w1", "label": "trial"}}, nil
	case slices.Equal(args[:2], []string{"workspace", "close"}):
		p.events = append(p.events, "close "+args[2])
		return nil, nil
	default:
		return p.Port.JSON(args...)
	}
}

func TestStartClosesOnlyItsNewWorkspaceAfterBootFailure(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	definition, _ := domainname.NewDefinitionName("demo")
	var failure Event
	port := &newWorkspacePort{Port: &stateBootPort{Port: herdrcli.New(os.Getenv("HERGY_HERDR")), badRoot: true}}
	_, err := StartTeam(t.Context(), StartInput{Env: serveEnv(t), Definition: definition, Port: port, Timeout: 1000,
		Destination: domainplace.NewHerdrWorkspace("trial"), RequirePane: true, Observe: func(event Event) {
			if event.Failure != nil {
				failure = event
			}
		}})
	if err == nil || !slices.Equal(port.events, []string{"list", "create", "close w1"}) {
		t.Fatalf("err = %v, workspace operations = %v", err, port.events)
	}
	if failure.Failure == nil || failure.Diagnostics != "" {
		t.Fatalf("reported failure = %+v", failure)
	}
	noTeamState(t, "demo")
}
