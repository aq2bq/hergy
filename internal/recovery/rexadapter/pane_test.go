package rexadapter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRexRecoveryShell(t *testing.T) {
	shell := rexclient.ProcessIdentity{PID: 100, Name: "zsh", Path: "/bin/zsh"}
	for _, tt := range []struct {
		label string
		proc  rexclient.Process
		pids  []byte
		want  bool
	}{
		{"plain shell", rexclient.Process{Child: shell, Foreground: shell}, []byte("100 1\n110 2\n"), true},
		{"background child", rexclient.Process{Child: shell, Foreground: shell}, []byte("100 1\n110 100\n"), false},
		{"foreground child", rexclient.Process{Child: shell, Foreground: rexclient.ProcessIdentity{PID: 110, Name: "claude"}}, nil, false},
		{"shell absent from process list", rexclient.Process{Child: shell, Foreground: shell}, []byte("110 2\n"), false},
	} {
		t.Run(tt.label, func(t *testing.T) {
			if got := shellHasNoChild(tt.proc, tt.pids); got != tt.want {
				t.Fatalf("shellProcess = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLiveRecoveryMatchesPhysicalProjectDirectory(t *testing.T) {
	target, other := t.TempDir(), t.TempDir()
	link := filepath.Join(other, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{{link, true}, {other, false}} {
		if got, err := sameDirectory(target, tc.path); got != tc.want || err != nil {
			t.Fatalf("same project for %q = %v, %v, want %v", tc.path, got, err, tc.want)
		}
	}
}

func TestLivePaneStopsAtTheFirstUnavailableEvidence(t *testing.T) {
	dir := t.TempDir()
	unreadable := errors.New("observation unavailable")
	for _, test := range []struct {
		name, cwd, process    string
		pid                   int
		status                string
		processErr, statusErr error
		wantPID               int
		wantErr               error
		wantReads             []string
	}{
		{"process read failed", dir, "claude", 123, "", unreadable, nil, 0, unreadable, []string{"process"}},
		{"foreign process", dir, "sh", 123, "", nil, nil, 0, nil, []string{"process"}},
		{"different directory", t.TempDir(), "claude", 123, "", nil, nil, 123, nil, []string{"process"}},
		{"status read failed", dir, "claude", 123, "", nil, unreadable, 123, unreadable, []string{"process", "program_status"}},
		{"any status takes precedence", dir, "claude", 123, `{"records":[{"state":"busy","owner":{"pid":999}}]}`, nil, nil, 123, nil, []string{"process", "program_status"}},
		{"no status permits screen read", dir, "claude", 123, `{"records":[]}`, nil, nil, 123, unreadable, []string{"process", "program_status", "capture"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reads []string
			read := func(method string, out any) error {
				reads = append(reads, method)
				switch method {
				case "process":
					*out.(*rexclient.Process) = rexclient.Process{Foreground: rexclient.ProcessIdentity{
						PID: test.pid, Name: test.process, Cwd: test.cwd,
					}}
					return test.processErr
				case "program_status":
					if test.statusErr != nil {
						return test.statusErr
					}
					return json.Unmarshal([]byte(test.status), out)
				default:
					t.Fatalf("unexpected read %q", method)
					return nil
				}
			}
			var reader LiveReader
			pane, err := reader.ReadLivePane(t.Context(), "pane", staffing.MemberStart{Cwd: dir, Kind: agentkind.FromProfile("claude")}, "conversation", read, func() (string, error) {
				reads = append(reads, "capture")
				return "", unreadable
			})
			if pane.PID != test.wantPID || pane.State != recovery.CannotTellIdle || !errors.Is(err, test.wantErr) || !slices.Equal(reads, test.wantReads) {
				t.Fatalf("pane=%+v error=%v reads=%v, want PID=%d error=%v reads=%v", pane, err, reads, test.wantPID, test.wantErr, test.wantReads)
			}
		})
	}
}
