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
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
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
			watcher := watcherFromCurrentTemplate(t, env, path)
			watcher.tick()
			if got := watcher.watch.Instance().NamedMember("builder") != nil; got != (change == "remove") {
				t.Fatalf("builder present before edit = %t", got)
			}
			before, hadAgent := teamState(t, "demo").Staffing().Agent("demo-builder")

			writeFile(t, teamYAML, edited)
			reopened := watcherFromCurrentTemplate(t, env, path)
			reopened.tick()
			builder := reopened.watch.Instance().NamedMember("builder")
			after, hasAgent := teamState(t, "demo").Staffing().Agent("demo-builder")
			if hadAgent != hasAgent || before.Ref != after.Ref {
				t.Fatalf("watcher restart changed Staffing registration: before %+v, after %+v", before.Ref, after.Ref)
			}

			if change == "add" {
				if hasAgent || builder != nil || watcherRoutesBuilderToLead(reopened) {
					t.Fatalf("unapplied member appeared after restart: %+v", builder)
				}
			} else {
				if !hasAgent || builder == nil || builder.Agent() == nil || builder.Agent().Ref() != before.Ref {
					t.Fatalf("removed template member lost its running invocation: %+v", builder)
				}
				if !watcherRoutesBuilderToLead(reopened) {
					t.Fatal("the last received edge was lost on restart")
				}
			}
		})
	}
}

func TestWatcherUsesConfirmedEdgesWithoutRestart(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	path := filepath.Join(t.TempDir(), "turns.json")
	if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Instance: "demo", Asked: map[string]turnfile.LegacyQuestion{
		"builder": {At: fixedOpsTime(), Candidates: []string{"lead"}},
	}}); err != nil {
		t.Fatal(err)
	}
	watcher := watcherFromCurrentTemplate(t, env, path)
	watcher.tick()
	team := watcher.watch.Instance()
	builder := team.NamedMember("builder")
	question := builder.Question()
	if question == nil || !slices.Equal(question.Candidates(), []turntaking.Party{team.NamedMember("lead").Party()}) {
		t.Fatalf("initial question = %+v", question)
	}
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
		Selection: staffing.ApplySelectionInput{Instance: "demo", Names: []string{"demo-builder"}},
	})
	if err != nil || result.FinalError != nil {
		t.Fatalf("apply edited edge = %v, %v", err, result.FinalError)
	}
	if receipt := teamState(t, "demo").ReceiptsByName()["demo-builder"]; receipt.Command != launchlog.CommandApply {
		t.Fatalf("apply did not record a new builder prompt: %q", receipt.Command)
	}
	watcher.tick()
	if watcherRoutesBuilderToLead(watcher) || len(team.Candidates(builder, nil)) != 0 {
		t.Fatal("a new question would still use the old edge after apply")
	}
	if builder.Question() != question || !slices.Equal(question.Candidates(), []turntaking.Party{team.NamedMember("lead").Party()}) {
		t.Fatal("apply changed the candidates of a question already asked")
	}

	reopened := watcherFromCurrentTemplate(t, env, path)
	reopened.tick()
	if watcherRoutesBuilderToLead(reopened) {
		t.Fatal("restarted watcher lost the received edge")
	}

	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	run := teamState(t, "demo")
	if err := store.Resend(run.Name(), run.Generation(), []staffingfile.Receipt{{Name: "demo-builder", Short: "builder"}}); err != nil {
		t.Fatal(err)
	}
	watcher.tick()
	if !watcherRoutesBuilderToLead(watcher) {
		t.Fatal("a legacy receipt did not use the template loaded by the watcher")
	}
	if err := store.Resend(run.Name(), run.Generation(), []staffingfile.Receipt{{
		Name: "demo-builder", Short: "builder", TurnDestinations: []string{},
	}}); err != nil {
		t.Fatal(err)
	}
	watcher.tick()
	if watcherRoutesBuilderToLead(watcher) {
		t.Fatal("an explicitly empty receipt used the legacy fallback")
	}
}

func watcherFromCurrentTemplate(t *testing.T, env environment.Env, path string) *turnWatcher {
	t.Helper()
	r, err := resolveInstance(env.Catalog(source.Disk{}), env.ProjectRoot, selection.Unresolved("demo"))
	if err != nil {
		t.Fatal(err)
	}
	w := newTurnWatcher(r.ModelInstanceName(), r.Instance.Template.Graph, nil, path, io.Discard)
	w.generation = r.generation
	w.clock = fixedOpsTime
	w.read = func() ([]staffingrex.InstanceTab, []staffingrex.Agent, bool, error) {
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
	return slices.ContainsFunc(w.watch.Instance().Record().Edges, func(edge *turntaking.EdgeRecord) bool {
		return edge.Kind == turntaking.DefinedEdge && edge.From.Member != nil && edge.To.Member != nil &&
			edge.From.Member.Name == "builder" && edge.To.Member.Name == "lead"
	})
}
