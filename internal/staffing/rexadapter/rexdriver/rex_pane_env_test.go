package rexdriver

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

func TestRexPanesUseTheLaunchEndpoint(t *testing.T) {
	const dedicated = "unix:///tmp/dedicated/rex.sock"
	for _, tc := range []struct {
		name     string
		endpoint *string
	}{
		{name: "dedicated endpoint", endpoint: new(dedicated)},
		{name: "unset endpoint"},
		{name: "empty endpoint", endpoint: new("")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Use Setenv to restore the original environment even when we unset it.
			t.Setenv("REX_SERVER", "")
			want := ""
			if tc.endpoint == nil {
				if err := os.Unsetenv("REX_SERVER"); err != nil {
					t.Fatal(err)
				}
			} else if *tc.endpoint != "" {
				t.Setenv("REX_SERVER", *tc.endpoint)
				want = "REX_SERVER='" + *tc.endpoint + "'"
			}
			for _, pane := range []string{"member", "replacement", "watcher"} {
				t.Run(pane, func(t *testing.T) {
					t.Setenv("TMPDIR", t.TempDir())
					member := stopHookMember(t)
					member.Env = map[string]string{"REX_SERVER": "unix:///tmp/profile/rex.sock"}
					driver, root, _ := rexClaudeFixture(t, member, pane != "member")
					run := driver.run
					var endpoint string
					var created bool
					driver.run = func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
						if args[0] == "run" {
							created = true
							i := slices.Index(args, "hergy-rex")
							if i < 0 || i+1 >= len(args) {
								t.Fatalf("missing Rex environment file in %q", args)
							}
							data, err := os.ReadFile(args[i+1])
							if err != nil {
								t.Fatal(err)
							}
							for line := range strings.Lines(string(data)) {
								if strings.HasPrefix(line, "REX_SERVER=") {
									endpoint = strings.TrimSpace(line)
								}
							}
						}
						return run(ctx, input, args...)
					}

					var err error
					switch pane {
					case "member":
						_, err = driver.startRex(member, "", "", "", 0)
					case "replacement":
						_, err = driver.ReplaceBlock(name.PaneID(root.BlockID), "", member, false)
					case "watcher":
						strip := staffingrex.WatchStrip{
							Name: driver.team.Observation().Watcher(), Command: []string{"hergy", "turns", "demo"},
							Cwd: member.Cwd, Env: member.Env,
						}
						err = driver.StartWatcher(name.PaneID(root.BlockID), strip, func(name.PaneID) {})
					}
					if err != nil {
						t.Fatal(err)
					}
					if !created || endpoint != want {
						t.Errorf("pane created = %t, Rex endpoint = %q; want a pane with %q", created, endpoint, want)
					}
				})
			}
		})
	}
}
