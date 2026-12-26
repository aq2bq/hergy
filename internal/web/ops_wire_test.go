package web

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/turntaking"
	"github.com/aq2bq/hergy/internal/words"
)

type operationResponse struct {
	Name   string          `json:"name"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

func TestOperationResponsesKeepExistingJSON(t *testing.T) {
	raw, err := os.ReadFile("testdata/ops_wire.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	got := operationResponses(t)
	if len(got) != len(want) {
		t.Fatalf("response cases = %d, want %d", len(got), len(want))
	}
	for i, response := range got {
		t.Run(response.Name, func(t *testing.T) {
			var fixture operationResponse
			if err := json.Unmarshal(want[i], &fixture); err != nil {
				t.Fatal(err)
			}
			if fixture.Name != response.Name || fixture.Status != response.Status || !bytes.Equal(fixture.Body, response.Body) {
				t.Fatalf("response = %s %d %s\nwant %s %d %s", response.Name, response.Status, response.Body,
					fixture.Name, fixture.Status, fixture.Body)
			}
		})
	}
}

func operationResponses(t *testing.T) []operationResponse {
	t.Helper()
	project, err := domainplace.NewProject("/fixture/<project>")
	if err != nil {
		t.Fatal(err)
	}
	team, err := domainname.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	observed := time.Unix(13, 123456789)
	at := observed.UnixMilli()
	since := display.ActivityItemOf(display.ActivityRow{Instance: activity.Instance{
		State: turntaking.WaitingAnswer, Last: "lead", Stalled: 1500 * time.Millisecond, At: observed, Lower: true,
	}}).Summary.Since
	workspace := hqprogress.Workspace{ID: "ws-1", Label: "作業", Focused: true, Instance: "demo", InstanceProject: project, LastInstance: "old"}
	tab := hqprogress.Tab{ID: "tab-1", Label: "demo"}
	member := display.HQMember{Name: "lead", Agent: "demo-lead", Live: true, State: "working"}
	current := display.HQProject{
		Path: project, Name: "one", Display: "one directory", Listed: true, Current: true, Exists: true, HasHergy: true,
		Templates: 3, Roles: 2, Profiles: 1, Running: 1, LastLaunch: "2026-01-01T00:00:00Z", LastWorkspace: &workspace, Source: "launch",
	}
	rex := display.ActivityNote{OK: true, Text: "Rex & ready"}
	turn := &display.ActivityTurn{Holder: "human", From: "lead", Why: "silent", Text: "the human <from lead>"}
	return []operationResponse{
		recordOperationResponse("projects nil", display.HQProjects{}, nil),
		recordOperationResponse("projects", display.HQProjects{
			RemovedAt: &removed, Config: "/config.yaml", Mode: "listed", Current: current, Projects: []display.HQProject{current, {}},
			Global: display.HQGlobal{Path: "/global", Display: "global", Templates: 4, Roles: 5, Profiles: 6},
		}, nil),
		recordOperationResponse("running", display.HQRunning{Rex: rex, Instances: []display.HQRunningInstance{{
			Instance: team.Ref(), Template: "configured", Place: "project", Project: project, ProjectName: "one",
			Workspace: workspace, Tab: tab, Starting: true, Launch: "l-1", Members: []display.HQMember{member},
			Workers: []display.HQWorker{{Name: "helper", Tab: "worker-tab", Live: true}}, Waiting: []string{"lead"},
			NotUp: []string{}, Error: "one warning",
		}, {}}}, nil),
		recordOperationResponse("workspaces", display.HQWorkspaces{Workspaces: []hqprogress.Workspace{workspace, {}}}, nil),
		recordOperationResponse("launch options nil", display.HQLaunchOptions{}, nil),
		recordOperationResponse("launch options", display.HQLaunchOptions{
			Template: "demo", Description: "start <this>", Place: "global",
			Project: &display.HQRef{Path: project, Name: "one", Display: "one directory"}, Members: []display.HQMember{member},
			Projects: []display.HQLaunchProject{{Path: project, Name: "one", Reason: "name is taken"}},
			Clash:    []display.HQClash{{Instance: "demo", Project: project}}, SuggestedName: "demo-alt",
			LastWorkspace: &workspace, NewWorkspaceName: "new", Workspaces: []display.HQWorkspaceChoice{
				{Workspace: workspace, Selectable: true, Why: "suggested"}, {},
			},
		}, nil),
		recordOperationResponse("launch nil", hqprogress.Launch{}, nil),
		recordOperationResponse("launch", hqprogress.Launch{
			ID: "l-1", Action: "apply", Instance: "demo", Template: "configured", Place: "project", Project: project, ProjectName: "one",
			Workspace: workspace, Tab: tab, Phase: "awaiting",
			Steps:   []hqprogress.Step{{At: "now", Kind: "stage", Text: "working"}},
			Waiting: &hqprogress.Waiting{Member: "lead", Agent: "demo-lead", Workspace: "ws-1", Tab: "tab-1", Pane: "pane-1", Command: "hergy up demo"},
			Error:   "wait & answer", Members: []string{"lead"},
		}, nil),
		recordOperationResponse("stop", display.HQDown{
			Instance: "demo", Template: "configured", Project: project, Workspace: workspace,
			Closed: display.HQClosed{Members: 2, Workers: 1}, StoppedAt: "now",
			Leftovers: display.HQLeftovers{Stashes: 1, Worktrees: []display.HQWorktree{
				{Path: project, Branch: "feature", Dirty: true, Ahead: 3, Base: "base", PaneCwd: true},
			}},
		}, nil),
		recordOperationResponse("activity nil", display.ActivityList{}, nil),
		recordOperationResponse("activity empty", display.ActivityList{Items: []display.ActivityItem{}, Rex: rex}, nil),
		recordOperationResponse("activity", display.ActivityList{
			Running: 2, Waiting: 1, Rex: rex, Items: []display.ActivityItem{{
				Name: "demo", Summary: display.ActivitySummary{
					Template: "configured", State: string(words.TermWaitingForPermission),
					Since: since, Turn: turn,
				},
				Error: "broken", Place: "project", Project: project, ProjectName: "one", Workspace: display.ActivitySpace{ID: "ws-1", Label: "作業"},
			}, {Name: "second"}},
		}, nil),
		recordOperationResponse("activity detail", display.ActivityDoc{
			Nodes: []display.ActivityNode{{
				Question: "Yes?", Name: "lead", Agent: domainname.Observe("demo-lead"), State: string(words.TermWaitingForPermission),
				At: &at, Lower: true, Doing: "running", From: "owner",
			}, {Name: "second"}},
			Hired: []display.ActivityNode{}, Question: "Can I?",
		}, nil),
		recordOperationResponse("refusal", nil, dtoReadError(&display.HQError{Status: 409, Text: "name <taken>", At: "team", SuggestedName: "demo-alt"})),
	}
}

func recordOperationResponse(name string, value any, err error) operationResponse {
	recorder := httptest.NewRecorder()
	answerHQ(recorder, value, err)
	return operationResponse{Name: name, Status: recorder.Code, Body: recorder.Body.Bytes()}
}
