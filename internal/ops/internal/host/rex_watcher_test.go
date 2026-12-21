package host

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

func TestRexWatcherUsesTheLaunchEndpoint(t *testing.T) {
	const dedicated = "unix:///tmp/dedicated/rex.sock"
	const profileEndpoint = "unix:///tmp/profile/rex.sock"
	for _, tc := range []struct {
		name     string
		endpoint string
		profile  map[string]string
	}{
		{name: "dedicated endpoint", endpoint: dedicated},
		{name: "profile selects another endpoint", endpoint: dedicated, profile: map[string]string{"REX_SERVER": profileEndpoint}},
		{name: "default endpoint", profile: map[string]string{"REX_SERVER": profileEndpoint}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("REX_SERVER", tc.endpoint)
			t.Setenv("TMPDIR", t.TempDir())
			member := stopHookMember(t)
			driver, root, _ := rexClaudeFixture(t, member, true)
			run := driver.run
			var environment string
			driver.run = func(ctx context.Context, input []byte, args ...string) ([]byte, error) {
				if args[0] == "run" {
					i := slices.Index(args, "hergy-rex")
					if i < 0 || i+1 >= len(args) {
						t.Fatalf("missing Rex environment file in %q", args)
					}
					data, err := os.ReadFile(args[i+1])
					if err != nil {
						t.Fatal(err)
					}
					environment = string(data)
				}
				return run(ctx, input, args...)
			}

			strip := terminal.WatchStrip{
				Name: driver.team.Observation().Watcher(), Command: []string{"hergy", "turns", "demo"},
				Cwd: member.Cwd, Env: tc.profile,
			}
			if err := driver.StartWatcher(name.PaneID(root.BlockID), strip, func(name.PaneID) {}); err != nil {
				t.Fatal(err)
			}
			want := "REX_SERVER='" + tc.endpoint + "'"
			lines := strings.Split(environment, "\n")
			got := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "REX_SERVER=") })
			if got < 0 {
				t.Fatalf("watcher has no saved Rex endpoint, want %s", want)
			}
			if lines[got] != want {
				t.Errorf("watcher gets %s, want %s", lines[got], want)
			}
		})
	}
}
