package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/app/teststate"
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
		{"exited", recovery.Exited, "not recovered: no conversation is recorded (messages are held)"},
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
			for _, line := range strings.Split(stdout, "\n") {
				if strings.Contains(line, "demo-lead") {
					row = line
					break
				}
			}
			t.Logf("status row = %q", row)
			if !strings.HasSuffix(row, tc.text) {
				t.Fatalf("status row = %q, want suffix %q (stdout %q)", row, tc.text, stdout)
			}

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
			watcher.w.recovery.logChanges(recovery.Record{}, watcher.now)
			line := readFile(t, path)
			t.Logf("watcher log = %q", line)
			if want := watcher.now.Format("15:04:05") + " recovery: demo-lead: " + tc.text + "\n"; line != want {
				t.Fatalf("watcher log = %q, want %q", line, want)
			}
		})
	}
}
