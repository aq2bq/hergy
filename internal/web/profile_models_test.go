package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/source"
)

func TestProfileModelOptionsAreReadOnlyWhenRequested(t *testing.T) {
	f := newFixture(t)
	server := f.server(t)
	calls := 0
	server.profileModels["codex"] = &profileModelLookup{read: func() (agentcli.ProfileChoices, error) {
		calls++
		if calls == 1 {
			return agentcli.ProfileChoices{}, errors.New("catalog unavailable")
		}
		return agentcli.ProfileChoices{Models: []agentcli.ProfileModelChoice{{Name: "example"}}}, nil
	}}
	if response, _ := f.api(t, server, http.MethodGet, "/profiles", nil); response.StatusCode != 200 || calls != 0 {
		t.Fatalf("page status %d, catalog calls %d", response.StatusCode, calls)
	}
	response, failed := f.api(t, server, http.MethodGet, "/api/profile/model-options/codex", nil)
	var unavailable profileModelOptions
	if err := json.Unmarshal([]byte(failed), &unavailable); err != nil || response.StatusCode != 200 || !unavailable.Unavailable {
		t.Fatalf("catalog failure status %d, body %q (%v)", response.StatusCode, failed, err)
	}
	for range 2 {
		response, text := f.api(t, server, http.MethodGet, "/api/profile/model-options/codex", nil)
		var option profileModelOptions
		if err := json.Unmarshal([]byte(text), &option); err != nil || response.StatusCode != 200 || calls != 2 ||
			option.Unavailable || len(option.Models) != 1 || option.Models[0].Name != "example" {
			t.Fatalf("catalog status %d, calls %d, body %q (%v)", response.StatusCode, calls, text, err)
		}
	}
	server.profileModels["codex"].expires = time.Time{}
	_, _ = f.api(t, server, http.MethodGet, "/api/profile/model-options/codex", nil)
	if calls != 3 {
		t.Fatalf("expired catalog was not refreshed, calls = %d", calls)
	}
	if response, text := f.api(t, server, http.MethodGet, "/api/profile/model-options/gemini", nil); response.StatusCode != 200 || strings.TrimSpace(text) != "{}" {
		t.Fatalf("unsupported kind: status %d, body %q", response.StatusCode, text)
	}
}

func TestProfileEditorReadsLegacySettingsAndWritesDedicatedKeys(t *testing.T) {
	f := newFixture(t)
	const name = "fixture"
	path := filepath.Join(f.proj, ".hergy", "profiles.yaml")
	raw := `version: 1
profiles:
  fixture:
    kind: codex
    args: [-m, example, -c, model_reasoning_effort=high, -c, service_tier=fast, -c, features.fast_mode=true, --no-alt-screen]
`
	f.write(t, "profiles.yaml", raw)
	server := f.server(t)
	response, text := f.api(t, server, http.MethodGet, "/api/profile", nil)
	if response.StatusCode != 200 {
		t.Fatalf("list status %d: %s", response.StatusCode, text)
	}
	var envelope struct {
		Items []struct {
			Name   string `json:"Name"`
			Places map[string]struct {
				Doc p2Draft `json:"Doc"`
			} `json:"Places"`
		} `json:"Items"`
	}
	if err := json.Unmarshal([]byte(text), &envelope); err != nil {
		t.Fatal(err)
	}
	var doc p2Draft
	for _, item := range envelope.Items {
		if item.Name == name {
			doc = item.Places[p2Project].Doc
		}
	}
	if doc.Model != "example" || doc.Effort != "high" || doc.Fast == nil || !*doc.Fast ||
		!doc.Migrate || len(doc.Args) != 1 || doc.Args[0] != "--no-alt-screen" {
		t.Fatalf("draft = %+v", doc)
	}
	if got := readFile(t, path); got != raw {
		t.Fatal("reading the draft changed the file")
	}
	doc.Migrate = false
	response, text = f.api(t, server, http.MethodPut, "/api/profile/"+name, map[string]any{
		"place": p2Project, "original": name, "hash": source.Hash(raw), "doc": doc,
	})
	if response.StatusCode != 200 {
		t.Fatalf("save status %d: %s", response.StatusCode, text)
	}
	written := readFile(t, path)
	for _, wanted := range []string{"model: example", "effort: high", "fast: true", "args: [--no-alt-screen]"} {
		if !strings.Contains(written, wanted) {
			t.Errorf("expected %q in %s", wanted, written)
		}
	}
}
