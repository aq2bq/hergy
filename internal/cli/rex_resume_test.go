package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpDryResumeWarningOmitsProfileValues(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	path := filepath.Join(t.TempDir(), "rex")
	if err := os.WriteFile(path, []byte(`#!/bin/sh
printf '%s\n' '{"path":"/tmp/demo/init.lua","resume_rules":[{"name":"claude","rule":{"command":["claude","--resume",{"match":"uuid"}],"flags":{"--settings":{"1":"keep","values":1},"--append-system-prompt-file":{"1":"keep","values":1}}}}]}'
`), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", filepath.Dir(path))
	const secret = "private-argument-marker"
	const environment = "private-environment-marker"
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n    args: [--unsupported="+secret+"]\n    env:\n      TEST_VALUE: "+environment+"\n")
	body := mustRun(t, "up", "demo", "--dry", "--json")
	var output struct {
		Warnings json.RawMessage `json:"rex_resume_warnings"`
	}
	if err := json.Unmarshal([]byte(body), &output); err != nil {
		t.Fatal(err)
	}
	if warnings := string(output.Warnings); !strings.Contains(warnings, "--unsupported") ||
		strings.Contains(warnings, secret) || strings.Contains(warnings, environment) {
		t.Fatalf("the new JSON warnings omitted the flag name or exposed its value: %s", warnings)
	}
	text := mustRun(t, "up", "demo", "--dry")
	var warned bool
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, "will not resume after Rex restarts") {
			warned = warned || strings.Contains(line, "--unsupported")
			if strings.Contains(line, secret) || strings.Contains(line, environment) {
				t.Fatal("the new text warning exposed a profile value")
			}
		}
	}
	if !warned {
		t.Fatal("no text warning for --unsupported")
	}
}
