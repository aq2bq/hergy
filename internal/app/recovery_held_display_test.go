package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
	displaystatus "github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestRexRecoveryStatusAndWatcherLogForARecipientNeedingHelp(t *testing.T) {
	for _, tc := range []struct {
		name     string
		presence recovery.Presence
		text     string
	}{
		{"live", recovery.Live, "not recovered: hergy cannot tell whether it is idle (messages are held)"},
		{"exited", recovery.Exited, "not recovered: no conversation is recorded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			watcher, root := newTellRecoveryFixture(t, tc.presence, true, false)
			block := testDemoRexBlockID(t, "demo-lead")
			writeFile(t, filepath.Join(root, block+".status"), teststate.LaunchStatus("blocked"))
			stdout, stderr, code := run("status", "demo", "--lang", "en")
			if code != 0 || stderr != "" {
				t.Fatalf("status: exit %d, stdout %q, stderr %q", code, stdout, stderr)
			}
			var row string
			for line := range strings.SplitSeq(stdout, "\n") {
				if strings.Contains(line, "demo-lead") {
					row = line
					break
				}
			}
			t.Logf("status row = %q", row)
			if !strings.HasSuffix(row, tc.text) {
				t.Fatalf("status row = %q, want suffix %q (stdout %q)", row, tc.text, stdout)
			}

			in := StatusInput{MemberInput: MemberInput{Env: serveEnv(t), Instance: opsTeam(t, "demo")}, Now: fixedOpsTime}
			checkRecovery := func(t *testing.T, moved bool) {
				t.Helper()
				result, err := Status(t.Context(), in)
				if err != nil || len(result) != 1 {
					t.Fatalf("in-process status = %+v, %v", result, err)
				}
				rows := result[0].Rows
				i := slices.IndexFunc(rows, func(row displaystatus.Row) bool { return row.Name == "demo-lead" })
				if i < 0 || !strings.Contains(rows[i].Text(), tc.text) || (rows[i].Session != nil) != moved {
					t.Fatalf("in-process recovery status = %+v, want %q and moved=%t", rows, tc.text, moved)
				}
			}
			checkRecovery(t, false)
			t.Run("moved", func(t *testing.T) {
				lead := requireRexIdentityAttempt(t, teamState(t, "demo"), "demo-lead")
				path := filepath.Join(root, "session."+lead.WindowID)
				writeFile(t, path, teststate.SecondLaunchSession+"\n")
				t.Cleanup(func() {
					if err := os.Remove(path); err != nil {
						t.Error(err)
					}
				})
				checkRecovery(t, true)
			})

			dir, err := statefile.DefaultDir()
			if err != nil {
				t.Fatal(err)
			}
			path := turnfile.LogPath(dir, "demo")
			log, err := turnfile.OpenLog(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = log.Close() })
			watcher.w.recovery.out = turnfile.StampLog(log, func() time.Time { return watcher.now })
			record := watcher.w.recovery.watch.Record
			ref := record.Members["demo-lead"].Agent
			watcher.w.recovery.logChanges(recovery.Record{}, []recovery.Observation{
				{Agent: ref, Presence: tc.presence},
			}, watcher.now)
			line := readFile(t, path)
			t.Logf("watcher log = %q", line)
			if want := watcher.now.Format("15:04:05") + " recovery: demo-lead: " + tc.text + "\n"; line != want {
				t.Fatalf("watcher log = %q, want %q", line, want)
			}
			if tc.presence == recovery.Live {
				// An exit can change the disposition before the Recovery phase changes.
				watcher.now = watcher.now.Add(time.Second)
				watcher.w.recovery.logChanges(record, []recovery.Observation{
					{Agent: ref, Presence: recovery.Exited},
				}, watcher.now)
				want := line + "21:21:01 recovery: demo-lead: not recovered: hergy cannot tell whether it is idle\n"
				if got := readFile(t, path); got != want {
					t.Fatalf("watcher log after exit = %q, want %q", got, want)
				}
			}
		})
	}
}
