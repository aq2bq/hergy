package rexadapter

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestWatcherResumeReadsOnlyTheRecordedWatcher(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "/bin/sh", "turns")
	cmd.Dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cmd.Dir, "turns"), []byte("printf 'ready\\n'\nread -r done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	// Start may return before the shell has executed the script and exposed its argv.
	if ready, err := bufio.NewReader(out).ReadString('\n'); err != nil || ready != "ready\n" {
		t.Fatalf("waiting for the watcher fixture: got %q, read error %v, context %v", ready, err, ctx.Err())
	}
	block, err := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	if err != nil {
		t.Fatal(err)
	}
	session, err := rexid.ParseSession("session:01a27827-3a32-7de2-8311-7bab3356b0ef")
	if err != nil {
		t.Fatal(err)
	}
	launch := staffing.Restore(staffing.Registration{Ref: "generation", Instance: "demo"})
	for _, tt := range []struct {
		name        string
		recordedPID int
		observedPID int
		want        bool
	}{
		{"same watcher", cmd.Process.Pid, cmd.Process.Pid, true},
		{"another watcher in the pane", cmd.Process.Pid + 1, cmd.Process.Pid, false},
		{"not a turns command", os.Getpid(), os.Getpid(), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			feed := &watcherResumeFeed{t: t, block: block, session: session, pid: tt.observedPID}
			statuses := (ResumeAssessment{}).ObservePanes(feed, launch, func(yield func(rexid.Block, int) bool) {
				yield(block, tt.recordedPID)
			})
			if !tt.want {
				if len(statuses) != 0 || feed.recordsRead != 0 {
					t.Fatalf("unrelated process produced resume status: %+v, record reads = %d", statuses, feed.recordsRead)
				}
				return
			}
			wantLabel := launch.Name().Observation().Watcher().String()
			if len(statuses) != 1 || statuses[0].Label != wantLabel || statuses[0].Server != "program_differs" || feed.recordsRead != 1 {
				t.Fatalf("registered watcher status = %+v, record reads = %d", statuses, feed.recordsRead)
			}
		})
	}
}

type watcherResumeFeed struct {
	t           *testing.T
	block       rexid.Block
	session     rexid.Session
	pid         int
	recordsRead int
}

func (f *watcherResumeFeed) CachedProcess(string, staffing.AgentRef) (rexclient.Process, bool) {
	f.t.Helper()
	f.t.Fatal("an external watcher is not a registered invocation")
	return rexclient.Process{}, false
}

func (f *watcherResumeFeed) ResolveBlockSession(block rexid.Block) (rexid.Session, error) {
	f.t.Helper()
	if block != f.block {
		f.t.Fatalf("resolved block %q, want %q", block, f.block)
	}
	return f.session, nil
}

func (f *watcherResumeFeed) ReadBlock(session, block, method string, out any) error {
	f.t.Helper()
	if session != f.session.String() || block != f.block.String() {
		f.t.Fatalf("Rex read session %q block %q", session, block)
	}
	switch method {
	case "process":
		return json.Unmarshal(fmt.Appendf(nil, `{"foreground":{"pid":%d,"name":"hergy","path":"/fixture/hergy"}}`, f.pid), out)
	case "program_resume_records":
		f.recordsRead++
		return json.Unmarshal([]byte(`{"records":[{"chosen":true,"untrusted_reason":"program_differs"}]}`), out)
	default:
		f.t.Fatalf("unexpected Rex read %q", method)
		return nil
	}
}
