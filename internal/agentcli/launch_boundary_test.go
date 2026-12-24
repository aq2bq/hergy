package agentcli

import (
	"reflect"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestDirectDriverKeepsProfileAndLaunchArgumentsSeparate(t *testing.T) {
	kind := agentkind.FromProfile("future-agent")
	member := LaunchInput{
		Kind: kind, Args: []string{"--model", "custom"},
		Env:        map[string]string{"PROFILE_SETTING": "profile"},
		ResumeArgs: []string{"--resume", "native-id"},
		Signal:     Signal{Args: []string{"--hook", "notify"}},
	}
	env := map[string]string{"PLACEMENT_SETTING": "pane"}
	got, err := Lookup(kind).Plan(Invocation{Member: member, Env: env})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"future-agent", "--resume", "native-id", "--model", "custom", "--hook", "notify"}
	if !slices.Equal(got.Command, want) || got.Discard != nil {
		t.Fatalf("program = %q (discard=%t), want %q without cleanup", got.Command, got.Discard != nil, want)
	}
	if !slices.Equal(member.Args, []string{"--model", "custom"}) ||
		!slices.Equal(member.Signal.Args, []string{"--hook", "notify"}) ||
		!slices.Equal(member.ResumeArgs, []string{"--resume", "native-id"}) ||
		!reflect.DeepEqual(member.Env, map[string]string{"PROFILE_SETTING": "profile"}) ||
		!reflect.DeepEqual(env, map[string]string{"PLACEMENT_SETTING": "pane"}) {
		t.Fatalf("launch changed profile or pane inputs: member=%+v, env=%v", member, env)
	}
	member.Signal = Wire(member, "demo", Here{})
	if !reflect.DeepEqual(member.Signal, Signal{Skipped: SkippedKind}) {
		t.Fatalf("unsupported driver signal = %+v, want skipped kind without hook arguments", member.Signal)
	}
}
