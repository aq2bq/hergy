package ops

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/display"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/source"
)

func TestUpHonorsRenameLock(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	release, err := source.LockTeams(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, stderr, code := run("up", "demo")
	if code == 0 || !strings.Contains(stderr, i18n.T("web.rename.busy")) {
		t.Fatalf("up ignored lock: %d %s", code, stderr)
	}
}

func TestWebStartOnlyRefusesConflictingRenameLock(t *testing.T) {
	for _, state := range []string{"shared", "exclusive", "unavailable"} {
		t.Run(state, func(t *testing.T) {
			f, env, _ := hqFixture(t)
			mustRun(t, "new", "wave")
			path := filepath.Join(f.proj, ".hergy", "teams", "wave", "team.yaml")
			if state == "unavailable" {
				blocked := filepath.Join(f.cfg, "blocked-state")
				if err := os.WriteFile(blocked, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("XDG_STATE_HOME", blocked)
			} else {
				lock := source.LockTeamStart
				if state == "exclusive" {
					lock = func(path string) (func(), error) { return source.LockTeams(path) }
				}
				release, err := lock(path)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}

			_, err := newActivityRead(env).StartLaunch(display.HQLaunchIn{
				Project: domainplace.Input(env.ProjectRoot.String()), Definition: "wave", Place: "project", Workspace: display.HQWorkspaceIn{ID: "missing"},
			})
			refusal, ok := errors.AsType[*display.HQError](err)
			want := http.StatusUnprocessableEntity
			switch state {
			case "exclusive":
				want = http.StatusConflict
			case "unavailable":
				want = http.StatusServiceUnavailable
			}
			if !ok || refusal.Status != want {
				t.Fatalf("start returned %v, want status %d", err, want)
			}
		})
	}
}
