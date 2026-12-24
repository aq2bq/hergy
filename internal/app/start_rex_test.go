package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/settings/environment"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/words"
)

func TestNewRexSessionXDGEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name       string
		absent     bool
		configured bool
	}{
		{name: "unset", absent: true},
		{name: "empty"},
		{name: "configured", configured: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			var value string
			if tc.configured {
				value = f.state
			}
			if err := os.MkdirAll(os.Getenv("HOME"), 0o700); err != nil {
				t.Fatal(err)
			}
			keys := []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"}
			for _, key := range keys {
				t.Setenv(key, value)
				if tc.absent {
					if err := os.Unsetenv(key); err != nil {
						t.Fatal(err)
					}
				}
			}
			// The fake command captures the session arguments, then stops before
			// launching a child or creating any state on disk.
			record := filepath.Join(t.TempDir(), "session-args")
			t.Setenv("TEST_REX_SESSION_ARGS", record)
			if err := os.WriteFile(filepath.Join(os.Getenv("REX_BIN_DIR"), "rex"), []byte("#!/bin/sh\n[ \"$3\" = new ] || exit 2\nprintf '%s\\n' \"$@\" > \"$TEST_REX_SESSION_ARGS\"\nexit 1\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			rexfixture.RexSocket(t, func(req rexfixture.RexRequest) string {
				if req.Method == "session.list" || req.Method == "session.attach_all" {
					return `{"sessions":[]}`
				}
				return ""
			})
			team, err := name.ParseTeamName("demo")
			if err != nil {
				t.Fatal(err)
			}
			local := &Resolved{Team: ResolvedTeam{
				Name:       team.Ref(),
				Definition: &definitionfile.File{Definition: settings.Definition{Name: fixtureDefinitionName()}},
			}}
			in := StartInput{Env: environment.Env{ProjectRoot: projectPath(f.proj)}}
			err = startInNewRexSession(t.Context(), in, place.NewRexSession("test", ""), local)
			if err == nil {
				t.Fatal("expected the fake new session command to stop")
			}
			raw, readErr := os.ReadFile(record)
			if readErr != nil {
				t.Fatalf("Rex new command did not capture arguments: %v (start error: %v)", readErr, err)
			}
			argv := strings.Split(string(raw), "\n")
			if !slices.Contains(argv, "HERGY_UP_NEW_REX_SESSION=1") {
				t.Fatalf("missing child launch marker in %q", argv)
			}
			var got []string
			for _, arg := range argv {
				if strings.HasPrefix(arg, "XDG_") {
					got = append(got, arg)
				}
			}
			var want []string
			if tc.configured {
				for _, key := range keys {
					want = append(want, key+"="+value)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("XDG session arguments = %q, want %q", got, want)
			}
		})
	}
}

func TestNewRexSessionChecksLocalTeamBeforeCreation(t *testing.T) {
	newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	calls := filepath.Join(root, "calls")
	before := readFile(t, calls)

	for _, tc := range []struct {
		label string
		want  string
	}{
		{"launch-fixture", i18n.Errorf("up.destination.session_taken", "launch-fixture").Error()},
		{"free-label", words.Errorf("up.name-taken", i18n.English, "demo").Error()},
	} {
		t.Run(tc.label, func(t *testing.T) {
			in := StartInput{Env: env, Request: startrequest.Request{
				Definition: fixtureDefinitionName(), Name: "demo", Destination: place.NewRexSession(tc.label, ""),
			}}
			if _, err := StartTeam(t.Context(), in); err == nil || err.Error() != tc.want {
				t.Fatalf("start in new session = %v, want %q", err, tc.want)
			}
			if got := readFile(t, calls); got != before {
				t.Fatalf("refused start changed Rex: %q", got)
			}
		})
	}
}
