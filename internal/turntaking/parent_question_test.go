package turntaking

import (
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestParentQuestionRoutesHumanAnswersExceptDuringDirectDialogue(t *testing.T) {
	for _, tc := range []struct {
		name, answer   string
		parent, direct bool
	}{
		{name: "Japanese", parent: true, answer: "人間"},
		{name: "English", parent: true, answer: "human"},
		{name: "outside alias", parent: true, answer: "outside"},
		{name: "active direct input", parent: true, direct: true, answer: "human"},
		{name: "pair only", answer: "human"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRing()
			var parentAddress, pairAddress staffing.TeamAddress
			if err := parentAddress.UnmarshalText([]byte("@studio")); err != nil {
				t.Fatal(err)
			}
			if err := pairAddress.UnmarshalText([]byte("@design")); err != nil {
				t.Fatal(err)
			}
			parent := OutsideMember(parentAddress, staffing.MemberRef{Launch: "studio-run", Name: "studio-lead"})
			pair := OutsideMember(pairAddress, staffing.MemberRef{Launch: "design-run", Name: "design-lead"})
			teams := TeamCandidates{Pair: pair}
			if tc.parent {
				teams.Parent = parent
			}
			r.SetTeamCandidates(map[staffing.MemberRef]TeamCandidates{r.lead.Ref(): teams}, tc.parent)
			if tc.direct {
				r.start(r.dev, at.Add(-time.Second))
			}
			r.tell(r.spec, r.lead, at)
			r.start(r.lead, at.Add(time.Second))
			_, asked := requireResult[askedOutcome](t, r.stop(r.lead, 1, at.Add(2*time.Second), "result"))
			input := asked.Question.view().Input()
			localHuman := !tc.parent || tc.direct
			if slices.Contains(input.Choices, FromOutside(Human)) != localHuman {
				t.Errorf("choices = %v, want local human = %t", input.Choices, localHuman)
			}
			for _, required := range []Party{r.spec.Party(), pair, NoOne()} {
				if !slices.Contains(input.Choices, required) {
					t.Errorf("choices = %v, missing %s", input.Choices, required.Label())
				}
			}
			if tc.parent && !slices.Contains(input.Choices, parent) {
				t.Errorf("choices = %v, missing parent", input.Choices)
			}
			r.start(r.lead, at.Add(3*time.Second))
			result := r.stop(r.lead, 2, at.Add(4*time.Second), tc.answer)
			if localHuman {
				_, outside := requireResult[returnedToOutsideOutcome](t, result)
				if outside.Why != "" || r.DirectHumanActive() {
					t.Fatalf("human return = %+v, direct = %v", outside, r.DirectHumanActive())
				}
				return
			}
			_, answered := requireResult[teamAnswerOutcome](t, result)
			if answered.Recipient != parent {
				t.Fatalf("answer target = %s, want @studio", answered.Recipient.Label())
			}
			r.FinishTeamAnswer(result.view(), true)
			requireDisplay(t, r.Instance, "@studio", "lead", "")
		})
	}
}

func TestQuestionAnswerToParentEndsDirectHumanDialogue(t *testing.T) {
	r := newRing()
	remote := sampleTeamMessage(t, r.lead)
	address := staffing.TeamAddress{Instance: remote.Address.Instance}
	parent := OutsideMember(address, remote.Sender)
	r.SetTeamCandidates(map[staffing.MemberRef]TeamCandidates{r.lead.Ref(): {Parent: parent}}, true)

	r.start(r.dev, at)
	r.tell(r.dev, r.lead, at.Add(time.Second))
	r.start(r.lead, at.Add(2*time.Second))
	requireResult[askedOutcome](t, r.stop(r.lead, 1, at.Add(3*time.Second), "result"))
	r.start(r.lead, at.Add(4*time.Second))
	result, _ := requireResult[teamAnswerOutcome](t, r.stop(r.lead, 2, at.Add(5*time.Second), address.String()))
	if !r.DirectHumanActive() {
		t.Fatal("a pending answer ended the dialogue before the parent accepted it")
	}

	r.FinishTeamAnswer(result.view(), true)
	requireDisplay(t, r.Instance, address.String(), "lead", "")
	if r.DirectHumanActive() {
		t.Fatal("the team answer left the direct dialogue active")
	}
	restored, err := Restore(r.Record())
	if err != nil {
		t.Fatal(err)
	}
	if restored.DirectHumanActive() {
		t.Fatal("the saved team answer left the direct dialogue active")
	}
}
