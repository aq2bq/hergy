package app

import (
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/settings/environment"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func TestWatcherRestartAfterUnappliedMemberChange(t *testing.T) {
	for _, change := range []string{"add", "remove"} {
		t.Run(change, func(t *testing.T) {
			f := newFixture(t)
			mustRun(t, "new", "demo")
			teamYAML := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
			withBuilder := readFile(t, teamYAML)
			withoutBuilder := strings.NewReplacer(
				"  - name: builder\n    role: builder\n    profile: claude-default\n", "",
				"  - lead -> builder\n", "",
				"  - builder -> lead\n", "",
			).Replace(withBuilder)
			initial, edited := withoutBuilder, withBuilder
			if change == "remove" {
				initial, edited = withBuilder, withoutBuilder
			}
			writeFile(t, teamYAML, initial)
			teststate.RexLaunch(t)
			env := serveEnv(t)
			startRexTestTeam(t, env, "demo")
			path := filepath.Join(t.TempDir(), "turns.json")
			watcher := watcherFromCurrentDefinition(t, env, path)
			watcher.tick()
			if got := watcher.watch.Team().NamedMember("builder") != nil; got != (change == "remove") {
				t.Fatalf("builder present before edit = %t", got)
			}
			before, hadAgent := teamState(t, "demo").Staffing().Agent("demo-builder")

			writeFile(t, teamYAML, edited)
			reopened := watcherFromCurrentDefinition(t, env, path)
			reopened.tick()
			builder := reopened.watch.Team().NamedMember("builder")
			if builder == nil || builder.Ref().Name != "demo-builder" || builder.Agent() == nil {
				t.Fatalf("builder after %s and restart = %+v", change, builder)
			}
			after, hasAgent := teamState(t, "demo").Staffing().Agent("demo-builder")
			if hadAgent != hasAgent || before.Ref != after.Ref {
				t.Fatalf("watcher restart changed Staffing registration: before %+v, after %+v", before.Ref, after.Ref)
			}

			if change == "add" {
				if hasAgent || builder.Agent().Ref().ID != "" || builder.Agent().Ref().Pane != "" {
					t.Fatalf("unapplied member gained a placement: %+v", builder.Agent().Ref())
				}
				if !watcherRoutesBuilderToLead(reopened) {
					t.Fatal("restarted watcher omitted the added definition edge")
				}
			} else {
				if !hasAgent || builder.Agent().Ref() != before.Ref {
					t.Fatalf("removed definition member lost its running invocation: %+v", builder.Agent().Ref())
				}
				if watcherRoutesBuilderToLead(reopened) {
					t.Fatal("restarted watcher kept an edge removed from the definition")
				}
			}
		})
	}
}

func TestWatcherKeepsItsDefinitionEdgesAfterApply(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	path := filepath.Join(t.TempDir(), "turns.json")
	watcher := watcherFromCurrentDefinition(t, env, path)
	watcher.tick()
	if !watcherRoutesBuilderToLead(watcher) {
		t.Fatal("watcher did not start with the builder-to-lead edge")
	}

	teamYAML := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	original := readFile(t, teamYAML)
	edited := strings.Replace(original, "  - builder -> lead\n", "  - builder -> human\n", 1)
	if edited == original {
		t.Fatal("fixture has no builder-to-lead edge")
	}
	writeFile(t, teamYAML, edited)
	result, err := Apply(t.Context(), ApplyInput{
		Env: env, Now: fixedOpsTime, Timeout: 2000,
		Selection: staffing.ApplySelectionInput{Team: "demo", Names: []string{"demo-builder"}},
	})
	if err != nil || result.FinalError != nil {
		t.Fatalf("apply edited edge = %v, %v", err, result.FinalError)
	}
	if receipt := teamState(t, "demo").ReceiptsByName()["demo-builder"]; receipt.Command != launchlog.CommandApply {
		t.Fatalf("apply did not record a new builder prompt: %q", receipt.Command)
	}
	watcher.tick()
	if !watcherRoutesBuilderToLead(watcher) {
		t.Fatal("apply changed the already-running watcher's edge")
	}

	reopened := watcherFromCurrentDefinition(t, env, path)
	reopened.tick()
	if watcherRoutesBuilderToLead(reopened) {
		t.Fatal("restarted watcher kept the edge from its old definition")
	}
}

func watcherFromCurrentDefinition(t *testing.T, env environment.Env, path string) *turnWatcher {
	t.Helper()
	r, err := resolveTeam(env.Catalog(source.Disk{}), env.ProjectRoot, selection.Unresolved("demo"))
	if err != nil {
		t.Fatal(err)
	}
	w := newTurnWatcher(r.ModelTeamName(), r.Team.Definition.Graph, nil, path, io.Discard)
	w.generation = r.generation
	w.clock = fixedOpsTime
	w.read = func() ([]staffingrex.TeamTab, []staffingrex.Agent, bool, error) {
		read := readNamedSession(t.Context(), "demo")
		if read.Err != nil {
			return nil, nil, false, read.Err
		}
		run := read.forRun(teamState(t, "demo"))
		return run.Tabs, run.Agents, run.AgentsRead, run.Err
	}
	if err := w.load(); err != nil {
		t.Fatal(err)
	}
	return w
}

func watcherRoutesBuilderToLead(w *turnWatcher) bool {
	return slices.ContainsFunc(w.watch.Team().Record().Edges, func(edge *turntaking.EdgeRecord) bool {
		return edge.Kind == turntaking.DefinedEdge && edge.From.Member != nil && edge.To.Member != nil &&
			edge.From.Member.Name == "builder" && edge.To.Member.Name == "lead"
	})
}
