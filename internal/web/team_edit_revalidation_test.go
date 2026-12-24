package web

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/source"
)

func TestTeamFigureSaveReplaysOrderedOpsAgainstCurrentSettings(t *testing.T) {
	f := newFixture(t)
	server := f.server(t)
	before := readFile(t, f.teamYAML())
	profiles := readFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"))
	withReviewProfile := profiles + "  review-profile:\n    kind: codex\n"
	f.write(t, "profiles.yaml", withReviewProfile)

	ops := []map[string]any{
		{"kind": "renameMember", "member": "builder", "new": "reviewer"},
		{"kind": "memberProfile", "member": "reviewer", "profile": "review-profile"},
	}
	edit := map[string]any{
		"place": "project", "name": "demo", "part": "team", "hash": source.Hash(before),
		"doc": map[string]any{"ops": ops},
	}
	resp, body := f.api(t, server, http.MethodPost, "/api/team/check", edit)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("check answers %d: %s", resp.StatusCode, body)
	}
	check := teamsCheck(t, body)
	if len(check.Problems) != 0 {
		t.Fatalf("ordered draft has problems: %+v", check.Problems)
	}
	if got := readFile(t, f.teamYAML()); got != before {
		t.Fatalf("check wrote the saved figure:\n%s", got)
	}

	f.write(t, "profiles.yaml", profiles)
	resp, body = f.api(t, server, http.MethodPut, "/api/team/demo", edit)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "review-profile") {
		t.Fatalf("save after the profile disappeared answers %d: %s", resp.StatusCode, body)
	}
	if got := readFile(t, f.teamYAML()); got != before {
		t.Fatalf("refused save wrote part of the draft:\n%s", got)
	}

	f.write(t, "profiles.yaml", withReviewProfile)
	changed := before + "# edited elsewhere\n"
	f.write(t, "teams/demo/team.yaml", changed)
	resp, body = f.api(t, server, http.MethodPut, "/api/team/demo", edit)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("save with the stale figure hash answers %d: %s", resp.StatusCode, body)
	}
	if got := readFile(t, f.teamYAML()); got != changed {
		t.Fatalf("save with a stale hash overwrote the figure:\n%s", got)
	}

	edit["hash"] = source.Hash(changed)
	resp, body = f.api(t, server, http.MethodPut, "/api/team/demo", edit)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save of the ordered draft answers %d: %s", resp.StatusCode, body)
	}
	want := strings.NewReplacer(
		"name: builder\n    role: builder\n    profile: coder", "name: reviewer\n    role: builder\n    profile: review-profile",
		"lead -> builder", "lead -> reviewer",
		"builder -> human", "reviewer -> human",
	).Replace(changed)
	if got := readFile(t, f.teamYAML()); got != want {
		t.Fatalf("saved figure differs from the ordered edits:\n%s\nwant:\n%s", got, want)
	}
}
