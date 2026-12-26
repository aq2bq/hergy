package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/display"
)

func TestRexActivityListsOnlyRegisteredTeamsAndReadsTileData(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	work := cliWindow(1, "working", cliBlock(1, "working-lead", "working"))
	stall := cliWindow(2, "stalled", cliBlock(2, "stalled-lead", "idle"), cliBlock(3, "stalled-builder", "idle"))
	block := cliWindow(3, "blocked", cliBlock(4, "blocked-lead", "blocked"))
	unregistered := cliWindow(4, "scratch", cliBlock(5, "scratch-lead", "working"))
	for _, window := range []cliRexWindow{work, stall, block} {
		registerCLIRun(t, f.proj, window.Label, "demo", window)
	}
	placeCLIWindows(t, root, work, stall, block, unregistered)
	clock := serveClock
	t.Cleanup(func() { serveClock = clock })
	now := time.Date(2026, 1, 1, 2, 40, 0, 0, time.UTC)
	serveClock = func() time.Time { return now }
	gy, calls := filepath.Join(root, "gy"), filepath.Join(root, "gy-calls")
	t.Setenv("HERGY_GY", gy)
	t.Setenv("CLI_TEST_GY_LOG", calls)
	if err := os.WriteFile(gy, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$CLI_TEST_GY_LOG\"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	base, stop := startServe(t, f)
	defer stop()
	out := cliActivityRequest(t, base, http.MethodGet, "/api/activity", http.StatusOK)
	var list display.ActivityList
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	if !list.Rex.OK || list.Running != 3 || list.Waiting != 1 || len(list.Items) != 3 {
		t.Fatalf("activity list: %s", out)
	}
	want := []string{"blocked:waiting-for-permission", "stalled:stalled", "working:working"}
	var got []string
	for _, item := range list.Items {
		got = append(got, item.Name+":"+item.Summary.State)
		if item.Summary.Template != "demo" {
			t.Errorf("wrong template for %s: %s", item.Name, item.Summary.Template)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("activity order/state = %v, want %v", got, want)
	}
	since := list.Items[1].Summary.Since
	if since == nil || since.Seconds != 160*60 || since.At != now.Add(-160*time.Minute).UnixMilli() || since.Lower {
		t.Errorf("stalled team since = %+v, want exact 160 min", since)
	}
	checkRexTile(t, base)
	if data, err := os.ReadFile(calls); !os.IsNotExist(err) {
		t.Errorf("activity called gy: %s (%v)", data, err)
	}
	onlyCLIRexReads(t, root)
}

func checkRexTile(t *testing.T, base string) {
	t.Helper()
	out := cliActivityRequest(t, base, http.MethodGet, "/api/activity/stalled", http.StatusOK)
	var tile struct {
		Doc display.ActivityDoc `json:"Doc"`
	}
	if err := json.Unmarshal(out, &tile); err != nil {
		t.Fatal(err)
	}
	if len(tile.Doc.Nodes) != 2 || tile.Doc.Nodes[0].Name != "builder" || tile.Doc.Nodes[1].Name != "lead" {
		t.Fatalf("wrong team members: %s", out)
	}
	for _, node := range tile.Doc.Nodes {
		if node.State != "idle" {
			t.Errorf("unexpected tile member state: %+v", node)
		}
	}
	out = cliActivityRequest(t, base, http.MethodGet, "/api/activity/blocked", http.StatusOK)
	var wire struct {
		Doc map[string]json.RawMessage `json:"Doc"`
	}
	if err := json.Unmarshal(out, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire.Doc["question"]; !ok {
		t.Errorf("blocked tile has no question: %s", out)
	}
	for _, field := range []string{"tail", "questions", "gy", "role", "last"} {
		if _, ok := wire.Doc[field]; ok {
			t.Errorf("opened tile exposes %q: %s", field, out)
		}
	}
	cliActivityRequest(t, base, http.MethodPost, "/api/activity/check", http.StatusMethodNotAllowed)
	cliActivityRequest(t, base, http.MethodPut, "/api/activity/stalled", http.StatusMethodNotAllowed)
	cliActivityRequest(t, base, http.MethodDelete, "/api/activity/stalled", http.StatusMethodNotAllowed)
}

func TestRexActivityDistinguishesUnavailableRexFromAnEmptySession(t *testing.T) {
	for _, working := range []bool{false, true} {
		name := "unavailable"
		if working {
			name = "empty"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if working {
				f, _ = newCLIRex(t)
			}
			mustRun(t, "new", "demo")
			base, stop := startServe(t, f)
			defer stop()
			out := cliActivityRequest(t, base, http.MethodGet, "/api/activity", http.StatusOK)
			var list display.ActivityList
			if err := json.Unmarshal(out, &list); err != nil {
				t.Fatal(err)
			}
			if list.Rex.OK != working || (!working && list.Rex.Text == "") ||
				list.Running != 0 || list.Waiting != 0 || len(list.Items) != 0 {
				t.Errorf("%s activity: %s", name, out)
			}
		})
	}
}

func cliActivityRequest(t *testing.T, base, method, path string, status int) []byte {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, resp.StatusCode, status, body)
	}
	return body
}
