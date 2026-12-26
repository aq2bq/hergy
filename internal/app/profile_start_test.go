package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestStructuredProfileLaunchUsesTheSameArgumentsForMembersAndWorkers(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	env := serveEnv(t).WithProfileRules(agentcli.ProfileRules{})
	path := filepath.Join(env.LocalDir, "profiles.yaml")
	load := func(text string) *Resolved {
		t.Helper()
		writeFile(t, path, text)
		resolved, err := ReadTemplate(env.Catalog(source.Disk{}), env.ProjectRoot, "demo", "")
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	before := load(`version: 1
profiles:
  claude-default:
    kind: codex
    args: [-m, example, -c, model_reasoning_effort=high, -c, service_tier=fast, -c, features.fast_mode=true]
`)
	after := load(`version: 1
profiles:
  claude-default:
    kind: codex
    model: example
    effort: high
    fast: true
`)
	if !slices.Equal(after.Starts[0].Args, before.Starts[0].Args) {
		t.Fatalf("member args after migration = %q, want %q", after.Starts[0].Args, before.Starts[0].Args)
	}
	worker, err := prepareProfileHire(after, after.ModelInstanceName(), "reader", "research", "inspect", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(worker.Args, after.Starts[0].Args) || worker.Env["GY_ACTOR"] != "demo-reader" {
		t.Fatalf("worker invocation = %q %v", worker.Args, worker.Env)
	}
	original := launchFacts(env, before, statefile.Workspace{}, nil)
	migrated := launchFacts(env, after, statefile.Workspace{}, nil)
	if len(migrated.Workers) != 1 || !slices.Equal(original.Workers, migrated.Workers) {
		t.Fatalf("worker fingerprints after migration = %v, want %v", migrated.Workers, original.Workers)
	}
}
