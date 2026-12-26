package web

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/display"
)

func TestTeamTopologyAPI(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newFixture(t)
	s := f.server(t)
	s.act = promptReaderFixture{runs: []display.PromptRun{{Instance: fixtureTeam("alpha"), Project: s.cat.Base()}}}
	if err := teststate.Write(teststate.Instance{Name: "alpha", Template: "demo", Project: f.proj}); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, f.teamYAML())
	resp, opened := f.apiJSON(t, s, "GET", "/api/team/demo?place=project&run=alpha", nil)
	if resp.StatusCode != 200 || opened["hash"] == "" || opened["text"] != before {
		t.Fatalf("read %d: %v", resp.StatusCode, opened)
	}
	payload := map[string]any{"name": "demo", "run": "alpha", "place": "project", "hash": opened["hash"], "part": "topology",
		"doc": map[string]any{"ops": []any{map[string]string{"kind": "addWorker", "from": "lead", "purpose": "review", "profile": "coder"}}}}
	response, body := f.api(t, s, "POST", "/api/team/check", payload)
	if response.StatusCode != 200 || !strings.Contains(body, "review") {
		t.Fatalf("check %d: %s", response.StatusCode, body)
	}
	payload["member"] = "lead"
	response, body = f.api(t, s, "POST", "/api/team/prompt-comparison", payload)
	if response.StatusCode != 200 || !strings.Contains(body, "alpha-lead") || !strings.Contains(body, "review") {
		t.Fatalf("preview %d: %.500s", response.StatusCode, body)
	}
	delete(payload, "member")
	resp, saved := f.apiJSON(t, s, "PUT", "/api/team/demo", payload)
	if resp.StatusCode != 200 || saved["modified"] != true || opened["hash"] == saved["hash"] {
		t.Fatalf("save %d: %v", resp.StatusCode, saved)
	}
	if resp, _ = f.api(t, s, "PUT", "/api/team/demo", payload); resp.StatusCode != 409 {
		t.Fatalf("stale save returned %d", resp.StatusCode)
	}
	payload["hash"] = saved["hash"]
	payload["part"] = "worker"
	payload["doc"] = map[string]any{"from": "lead", "name": "reader", "purpose": "review", "task": "inspect"}
	response, body = f.api(t, s, "POST", "/api/team/check", payload)
	if response.StatusCode != 200 || !strings.Contains(body, "alpha-reader") {
		t.Fatalf("worker %d: %.500s", response.StatusCode, body)
	}
	payload["part"], payload["doc"], payload["reset"] = "topology", map[string]any{"ops": []any{}}, true
	resp, reset := f.apiJSON(t, s, "PUT", "/api/team/demo", payload)
	if resp.StatusCode != 200 || reset["modified"] == true || reset["text"] != before || readFile(t, f.teamYAML()) != before {
		t.Fatalf("reset %d: %v", resp.StatusCode, reset)
	}
	if resp, _ = f.api(t, s, "GET", "/api/team/demo?place=project&run=absent", nil); resp.StatusCode != 404 {
		t.Fatalf("absent run returned %d", resp.StatusCode)
	}
}
