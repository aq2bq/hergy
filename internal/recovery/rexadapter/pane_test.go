package rexadapter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient"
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
