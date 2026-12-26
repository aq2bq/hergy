package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
)

func TestOperationsRefreshTheSamePlugin(t *testing.T) {
	script := readFile(t, filepath.Join("..", "agentcli", "plugin.js"))
	const manifest = "{\"name\":\"hergy-turns\",\"version\":\"1.0.0\",\"type\":\"module\",\"main\":\"index.js\"}\n"
	f := newActivityFixture(t)
	activityRex(t, f)
	env := serveEnv(t)
	state := teamState(t, "rex-core")
	chosen := staffingrex.Running{Instance: state.Name().Ref(), Template: "core", Project: state.Launch().Project, State: state}
	resolved := &Resolved{Instance: ResolvedInstance{Name: chosen.Instance}, Project: chosen.Project,
		Starts: []staffing.MemberStart{{Kind: agentkind.FromProfile("claude"), Cwd: filepath.Join(f.proj, "absent")}}, generation: state.Generation()}
	pluginDir := filepath.Join(f.state, "hergy", "opencode", "hergy-turns")
	for _, tt := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"up", func(t *testing.T) {
			dest := domainplace.ExistingRexSession(testRexSession)
			start, err := rexdriver.InSession(t.Context(), string(dest))
			if err != nil {
				t.Fatal(err)
			}
			if err := bootHere(t.Context(), StartInput{Env: env, Request: startrequest.Request{Destination: dest}},
				&Plan{Resolved: resolved}, StartPlan{Resolved: resolved, Workspace: WorkspaceInfo{ID: string(dest)}}, start); err == nil {
				t.Fatal("expected boot to stop at the absent working directory")
			}
		}},
		{"operation launcher", func(t *testing.T) {
			if _, err := operationLauncher(t.Context(), resolved, 0, launcher.PromptRecording{}, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{"tell to member", func(t *testing.T) {
			opts, err := options.Read([]string{"tell", "lead", "fixture", "--team", "rex-core"}).Command()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := Tell(t.Context(), TellInput{MemberInput: MemberInput{Env: env, Instance: opts.(*options.Tell).Instance, Member: "lead"}, Body: "fixture"})
			if got.To.String() != "rex-core-lead" {
				t.Fatalf("tell recipient = %q, want rex-core-lead", got.To.String())
			}
		}},
		{"down stopped team", func(t *testing.T) {
			out, err := DownInstance(t.Context(), DownInput{Env: env, Target: DownTarget{team: chosen, observed: staffing.InstanceDownState{Members: []domainname.Seen{domainname.Observe("rex-core-lead")}}}, RequirePane: true})
			if err == nil || !out.Plan.Stopped || out.PluginNote != "" {
				t.Fatalf("stopped-team down = %+v, %v", out, err)
			}
		}},
		{"down broken team", func(t *testing.T) {
			broken := chosen
			absent, err := domainname.ParseInstanceName("absent")
			if err != nil {
				t.Fatal(err)
			}
			broken.Instance = absent.Ref()
			broken.State = staffingfile.Reading{}
			out, err := DownInstance(t.Context(), DownInput{Env: env, Target: DownTarget{team: broken}, RequirePane: true})
			if err == nil || out.Plan.Reason == nil || out.PluginNote != "" {
				t.Fatalf("broken-team down = %+v, %v", out, err)
			}
		}},
		{"down live team", func(t *testing.T) {
			out, _ := DownInstance(t.Context(), DownInput{Env: env, Target: DownTarget{team: chosen}, Dry: true})
			if out.Plan.Stopped || out.Plan.Reason != nil || out.Plan.Built == nil || out.PluginNote != "" {
				t.Fatalf("live-team down = %+v", out)
			}
		}},
		{"down worker", func(t *testing.T) {
			out, err := DownWorker(t.Context(), DownInput{Env: env, RequirePane: true, Target: DownTarget{
				team: chosen, worker: &staffingrex.DownWorker{Instance: chosen.Instance.Observation()},
			}})
			if err == nil || out.Plan.Worker == nil || out.PluginNote != "" {
				t.Fatalf("worker down = %+v, %v", out, err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("REX_BLOCK", "")
			for _, name := range []string{"index.js", "package.json"} {
				path := filepath.Join(pluginDir, name)
				if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
			tt.run(t)
			for name, want := range map[string]string{"index.js": script, "package.json": manifest} {
				if got := readFile(t, filepath.Join(pluginDir, name)); got != want {
					t.Errorf("%s differs from the bundled plugin", name)
				}
			}
		})
	}
}
