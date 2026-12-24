package host

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery/rexadapter"
	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestResumeProcessSelection(t *testing.T) {
	const bin = "/fixture/bin/hergy"
	claude := rexProcessIdentity{PID: 11, Name: "claude"}
	codex := rexProcessIdentity{PID: 12, Name: "other", Argv0: "/fixture/bin/codex"}
	agy := rexProcessIdentity{PID: 13, Name: "agy"}
	nativeOpenCode := rexProcessIdentity{PID: 14, Name: "opencode"}
	wrapper := rexProcessIdentity{PID: 15, Name: "renamed", Path: bin}
	oldWrapper := rexProcessIdentity{PID: 16, Name: "hergy", Path: "/fixture/old/hergy"}
	watcher := rexProcessIdentity{PID: 17, Name: "hergy", Argv0: bin}
	exited := rexProcess{Foreground: wrapper}
	exited.LastExit = &struct {
		Code int `json:"exit_code"`
	}{Code: 1}
	for _, tt := range []struct {
		name, kind string
		process    rexProcess
		want       rexProcessIdentity
	}{
		{"claude foreground", "claude", rexProcess{Foreground: claude}, claude},
		{"codex child argv0", "codex", rexProcess{Foreground: claude, Child: codex}, codex},
		{"agy foreground before child", "agy", rexProcess{Foreground: agy, Child: rexProcessIdentity{PID: 18, Name: "agy"}}, agy},
		{"native ancestor ignored", "agy", rexProcess{Foreground: claude, Ancestors: []rexProcessIdentity{agy}}, rexProcessIdentity{}},
		{"opencode foreground wrapper", "opencode", rexProcess{Foreground: wrapper, Child: oldWrapper}, wrapper},
		{"opencode child wrapper", "opencode", rexProcess{Foreground: nativeOpenCode, Child: wrapper, Ancestors: []rexProcessIdentity{oldWrapper}}, wrapper},
		{"opencode ancestor by name", "opencode", rexProcess{Foreground: nativeOpenCode, Ancestors: []rexProcessIdentity{oldWrapper, wrapper}}, oldWrapper},
		{"opencode without wrapper", "opencode", rexProcess{Foreground: nativeOpenCode}, rexProcessIdentity{}},
		{"watcher by argv0", "", rexProcess{Foreground: watcher}, watcher},
		{"watcher ignores child", "", rexProcess{Foreground: claude, Child: watcher}, rexProcessIdentity{}},
		{"last exit", "opencode", exited, rexProcessIdentity{}},
		{"child without foreground", "codex", rexProcess{Child: codex}, rexProcessIdentity{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := rexadapter.ResumeProcess(rexclient.Process(tt.process), agentkind.FromRecord(tt.kind), bin, tt.process.isWatcher(bin)); got != tt.want {
				t.Fatalf("resumeProcess = %+v, want %+v", got, tt.want)
			}
		})
	}
}
