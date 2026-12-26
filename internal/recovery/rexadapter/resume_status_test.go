package rexadapter

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestResumeProcessSelection(t *testing.T) {
	const bin = "/fixture/bin/hergy"
	claude := rexclient.ProcessIdentity{PID: 11, Name: "claude"}
	codex := rexclient.ProcessIdentity{PID: 12, Name: "other", Argv0: "/fixture/bin/codex"}
	agy := rexclient.ProcessIdentity{PID: 13, Name: "agy"}
	nativeOpenCode := rexclient.ProcessIdentity{PID: 14, Name: "opencode"}
	wrapper := rexclient.ProcessIdentity{PID: 15, Name: "renamed", Path: bin}
	oldWrapper := rexclient.ProcessIdentity{PID: 16, Name: "hergy", Path: "/fixture/old/hergy"}
	watcher := rexclient.ProcessIdentity{PID: 17, Name: "hergy", Argv0: bin}
	exited := rexclient.Process{Foreground: wrapper}
	exited.LastExit = &struct {
		Code int `json:"exit_code"`
	}{Code: 1}
	for _, tt := range []struct {
		name, kind string
		process    rexclient.Process
		want       rexclient.ProcessIdentity
	}{
		{"claude foreground", "claude", rexclient.Process{Foreground: claude}, claude},
		{"codex child argv0", "codex", rexclient.Process{Foreground: claude, Child: codex}, codex},
		{"agy foreground before child", "agy", rexclient.Process{Foreground: agy, Child: rexclient.ProcessIdentity{PID: 18, Name: "agy"}}, agy},
		{"native ancestor ignored", "agy", rexclient.Process{Foreground: claude, Ancestors: []rexclient.ProcessIdentity{agy}}, rexclient.ProcessIdentity{}},
		{"opencode foreground wrapper", "opencode", rexclient.Process{Foreground: wrapper, Child: oldWrapper}, wrapper},
		{"opencode child wrapper", "opencode", rexclient.Process{Foreground: nativeOpenCode, Child: wrapper, Ancestors: []rexclient.ProcessIdentity{oldWrapper}}, wrapper},
		{"opencode ancestor by name", "opencode", rexclient.Process{Foreground: nativeOpenCode, Ancestors: []rexclient.ProcessIdentity{oldWrapper, wrapper}}, oldWrapper},
		{"opencode without wrapper", "opencode", rexclient.Process{Foreground: nativeOpenCode}, rexclient.ProcessIdentity{}},
		{"watcher by argv0", "", rexclient.Process{Foreground: watcher}, watcher},
		{"watcher ignores child", "", rexclient.Process{Foreground: claude, Child: watcher}, rexclient.ProcessIdentity{}},
		{"last exit", "opencode", exited, rexclient.ProcessIdentity{}},
		{"child without foreground", "codex", rexclient.Process{Child: codex}, rexclient.ProcessIdentity{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := resumeProcess(tt.process, agentkind.FromRecord(tt.kind), bin); got != tt.want {
				t.Fatalf("resumeProcess = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRunningResumeUsesOnlyTheCurrentRegistrationInTheFeed(t *testing.T) {
	kind := agentkind.FromRecord("claude")
	launch := staffing.Restore(staffing.Registration{
		Ref: "generation", Instance: "demo",
		Place: staffing.LaunchPlace{Workspace: staffing.Workspace{ID: "workspace"}},
		Invocations: map[string]staffing.Invocation{
			"demo-current": {Label: "demo-current", ID: "current", Pane: "pane", Kind: kind},
			"demo-stale":   {Label: "demo-stale", ID: "stale", Pane: "another-pane", Kind: kind},
		},
	})
	source := &resumeFeed{t: t}

	checks := (ResumeAssessment{}).ObservePanes(source, launch, func(func(rexid.Block, int) bool) {})
	if source.reads != 1 || len(checks) != 1 || checks[0].Label != "demo-current" || checks[0].Server != "program_differs" {
		t.Fatalf("resume statuses = %+v, with %d Rex requests", checks, source.reads)
	}
}

type resumeFeed struct {
	t     *testing.T
	reads int
}

func (f *resumeFeed) CachedProcess(workspace string, ref staffing.AgentRef) (rexclient.Process, bool) {
	f.t.Helper()
	if workspace != "workspace" || ref.Member.Launch != "generation" {
		f.t.Fatalf("unexpected registration: %q, %+v", workspace, ref)
	}
	return rexclient.Process{Foreground: rexclient.ProcessIdentity{PID: os.Getpid(), Name: "claude"}}, ref.ID == "current"
}

func (f *resumeFeed) ResolveBlockSession(rexid.Block) (rexid.Session, error) {
	f.t.Helper()
	f.t.Fatal("a registered pane does not need a session lookup")
	return rexid.Session{}, nil
}

func (f *resumeFeed) ReadBlock(workspace, block, method string, out any) error {
	f.t.Helper()
	f.reads++
	if workspace != "workspace" || block != "pane" || method != "program_resume_records" {
		f.t.Fatalf("unexpected Rex request: %q %q %q", workspace, block, method)
	}
	return json.Unmarshal([]byte(`{"records":[{"chosen":true,"untrusted_reason":"program_differs"}]}`), out)
}
