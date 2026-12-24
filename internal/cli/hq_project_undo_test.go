package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/aq2bq/hergy/internal/display"
)

func TestHQProjectUndoPreservesAnInlineComment(t *testing.T) {
	for _, tc := range []struct {
		name   string
		dir    string
		quoted bool
	}{
		{name: "plain path", dir: "another-project"},
		{name: "quoted path", dir: "another # project", quoted: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			project := filepath.Join(filepath.Dir(f.proj), tc.dir)
			marker := filepath.Join(project, "keep.txt")
			writeFile(t, marker, "project contents\n")
			entry := project
			if tc.quoted {
				entry = strconv.Quote(project)
			}
			config := filepath.Join(f.cfg, "hergy", "config.yaml")
			withoutProject := "version: 1\nlang: en\nprojects:\n  - " + f.proj + "\n"
			original := withoutProject + "  - " + entry + " # keep the reason\n"
			writeFile(t, config, original)
			base, stop := startServe(t, f)
			defer stop()
			token := canvasToken(t, base, "/activity")

			status, raw := hqProjectRequest(t, base, token, http.MethodDelete, "/api/hq/projects?path="+url.QueryEscape(project), nil)
			var removed display.HQProjects
			if status != http.StatusOK || json.Unmarshal(raw, &removed) != nil || removed.RemovedAt == nil || *removed.RemovedAt != 1 {
				t.Fatalf("remove = HTTP %d %s, want position 1", status, raw)
			}
			if len(removed.Projects) != 1 || removed.Projects[0].Path.String() != f.proj {
				t.Fatalf("remove did not unlist the project: %s", raw)
			}
			if got := readFile(t, config); got != withoutProject {
				t.Fatalf("config after remove = %q, want %q", got, withoutProject)
			}
			body, err := json.Marshal(map[string]any{"path": project, "at": *removed.RemovedAt})
			if err != nil {
				t.Fatal(err)
			}
			status, raw = hqProjectRequest(t, base, token, http.MethodPost, "/api/hq/projects", body)
			if got := readFile(t, marker); got != "project contents\n" {
				t.Fatalf("project file after remove and undo = %q", got)
			}
			restoredConfig := readFile(t, config)
			if status != http.StatusOK || restoredConfig != original {
				t.Fatalf("undo = HTTP %d %s; config = %q, want HTTP 200 and %q", status, raw, restoredConfig, original)
			}
			var restored display.HQProjects
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			if len(restored.Projects) != 2 || restored.Projects[1].Path.String() != project || !restored.Projects[1].Listed {
				t.Fatalf("undo did not list the restored project at position 1: %s", raw)
			}
		})
	}
}

func TestHQProjectUndoOfOnlyListedProjectKeepsEmptyListOnRefusal(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	config := filepath.Join(f.cfg, "hergy", "config.yaml")
	writeFile(t, config, "version: 1\nlang: en\nprojects:\n  - "+f.proj+"\n")
	base, stop := startServe(t, f)
	defer stop()
	token := canvasToken(t, base, "/activity")
	const empty = "version: 1\nlang: en\nprojects: []\n"

	status, raw := hqProjectRequest(t, base, token, http.MethodDelete, "/api/hq/projects?path="+url.QueryEscape(f.proj), nil)
	var removed display.HQProjects
	if status != http.StatusOK || json.Unmarshal(raw, &removed) != nil || removed.RemovedAt == nil ||
		*removed.RemovedAt != 0 || len(removed.Projects) != 0 {
		t.Fatalf("remove = HTTP %d %s, want an empty list and removed_at 0", status, raw)
	}
	if got := readFile(t, config); got != empty {
		t.Fatalf("config after remove = %q, want %q", got, empty)
	}
	body, err := json.Marshal(map[string]any{"path": f.proj, "at": *removed.RemovedAt})
	if err != nil {
		t.Fatal(err)
	}
	status, raw = hqProjectRequest(t, base, token, http.MethodPost, "/api/hq/projects", body)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("undo = HTTP %d %s, want HTTP 422", status, raw)
	}
	if got := readFile(t, config); got != empty {
		t.Fatalf("config after refused undo = %q, want %q", got, empty)
	}
}

func hqProjectRequest(t *testing.T, base, token, method, path string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, base+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Hergy-Token", token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}
