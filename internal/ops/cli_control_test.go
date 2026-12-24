package ops

import (
	"testing"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// TestTeamOfAgentNamesTheTeamAMemberBelongsTo: a member that types a team
// command while several teams run does not name its team; its qualified agent name does
// (r-103d).
func TestTeamOfAgentNamesTheTeamAMemberBelongsTo(t *testing.T) {
	running := []staffingrex.Running{{Team: fixtureRunningTeam("sig")}, {Team: fixtureRunningTeam("hergy-dev")}}
	if got := teamOfAgent(running, fixtureSeen("hergy-dev-spec")); got.String() != "hergy-dev" {
		t.Errorf("hergy-dev-spec: %q, want hergy-dev", got)
	}
	if got := teamOfAgent(running, fixtureSeen("sig-dev")); got.String() != "sig" {
		t.Errorf("sig-dev: %q, want sig", got)
	}
	if got := teamOfAgent(running, fixtureSeen("other-lead")); got.String() != "" {
		t.Errorf("other-lead: %q, want none", got)
	}
}
func TestTeamOfAgentChoosesLongestNameRegardlessOfOrder(t *testing.T) {
	for _, running := range [][]staffingrex.Running{
		{{Team: fixtureRunningTeam("a")}, {Team: fixtureRunningTeam("a-b")}},
		{{Team: fixtureRunningTeam("a-b")}, {Team: fixtureRunningTeam("a")}},
	} {
		if got := teamOfAgent(running, fixtureSeen("a-b-c-d")); got.String() != "a-b" {
			t.Fatalf("got %q", got)
		}
	}
}
