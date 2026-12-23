package host

import (
	"context"
	"testing"
)

func TestRexRecoveryReadsServerInstance(t *testing.T) {
	r := &Rex{ctx: t.Context(), query: func(_ context.Context, method string, _, out any) error {
		if method != "server.status" {
			t.Fatalf("unexpected request %q", method)
		}
		out.(*rexServerStatus).Instance = "instance-of-this-server"
		return nil
	}}
	got, err := r.Instance()
	if err != nil || got != "instance-of-this-server" {
		t.Fatalf("instance = %q, %v", got, err)
	}
}

func TestRexRecoveryShell(t *testing.T) {
	shell := rexProcessIdentity{PID: 100, Name: "zsh", Path: "/bin/zsh"}
	for _, tt := range []struct {
		label string
		proc  rexProcess
		pids  []byte
		want  bool
	}{
		{"plain shell", rexProcess{Child: shell, Foreground: shell}, []byte("100 1\n110 2\n"), true},
		{"background child", rexProcess{Child: shell, Foreground: shell}, []byte("100 1\n110 100\n"), false},
		{"foreground child", rexProcess{Child: shell, Foreground: rexProcessIdentity{PID: 110, Name: "claude"}}, nil, false},
		{"shell absent from process list", rexProcess{Child: shell, Foreground: shell}, []byte("110 2\n"), false},
	} {
		t.Run(tt.label, func(t *testing.T) {
			if got := shellProcess(tt.proc, tt.pids); got != tt.want {
				t.Fatalf("shellProcess = %v, want %v", got, tt.want)
			}
		})
	}
}
