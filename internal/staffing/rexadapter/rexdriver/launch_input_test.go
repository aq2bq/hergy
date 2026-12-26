package rexdriver

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexLaunchKeepsArgOrderAndReservedEnvironment(t *testing.T) {
	t.Setenv("REX_SERVER", "fixture-server")
	teamInstance, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	driver := Rex{team: teamInstance, generation: "generation"}
	member := staffing.MemberStart{
		Kind:   agentkind.FromProfile("custom-agent"),
		Args:   []string{"profile"},
		Env:    map[string]string{"REX_SERVER": "profile-server", "GY_ACTOR": "demo-lead", "CUSTOM": "profile"},
		Signal: staffing.Signal{Wired: true, Args: []string{"hook"}, Env: map[string]string{"CUSTOM": "hook"}},
		Resume: &staffing.Resume{Args: []string{"--resume", "conversation"}},
	}
	program, env, err := driver.planMember(&member, staffingfile.RexAttempt{ID: "attempt"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"custom-agent", "--resume", "conversation", "profile", "hook"}; !slices.Equal(program.Command, want) {
		t.Fatalf("command = %q, want %q", program.Command, want)
	}
	for key, want := range map[string]string{
		"REX_SERVER": "fixture-server", "GY_ACTOR": "demo-lead", "CUSTOM": "hook",
		"HERGY_REX_GENERATION": "generation", "HERGY_REX_ATTEMPT": "attempt",
	} {
		if got := env[key]; got != want {
			t.Errorf("environment %s = %q, want %q", key, got, want)
		}
	}
}
