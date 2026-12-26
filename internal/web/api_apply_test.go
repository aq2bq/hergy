package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/hqprogress"
)

// fakeApply is an activity reading that also knows the drift answer, so the
// boundary can be tested without a herdr.
type fakeApply struct {
	fakeActivity
	answer ApplyList
	sent   []string
}

func (f *fakeApply) Apply(_ context.Context) ApplyList { return f.answer }
func (f *fakeApply) ApplyCount(_ context.Context) int  { return f.answer.Count }
func (f *fakeApply) ApplyMembers(members []string) (hqprogress.Launch, error) {
	f.sent = append([]string(nil), members...)
	return hqprogress.Launch{Action: display.ActionApply, Phase: "starting", Steps: []hqprogress.Step{}, Members: []string{"lead"}}, nil
}

// TestApplyAPIAnswersTheCountAndTheDrift: the band reads the count alone, and
// the sheet reads each member with the way hergy puts it right.
func TestApplyAPIAnswersTheCountAndTheDrift(t *testing.T) {
	f := newFixture(t)
	reading := &fakeApply{answer: ApplyList{
		Count: 2,
		Instances: []ApplyInstance{{
			Instance: "demo", Template: "demo", Project: projectPath("/p/demo"), ProjectName: "demo",
			Notes: []string{},
			Members: []ApplyMember{
				{
					Name: "demo-lead", Short: "lead", Role: "lead", State: "idle",
					How: ApplyResend, CanApply: true,
					Changes: []display.ApplyChange{{Kind: "rule", Document: "demo/agreement.md", Text: "TEAM-1 を直した"}},
				},
				{
					Name: "demo-builder", Short: "builder", Role: "builder", State: "absent",
					How: ApplyStart, CanApply: true, Changes: []display.ApplyChange{},
				},
			},
		}},
		Rex: display.ActivityNote{OK: true},
	}}
	server, err := New(f.catalog(), reading)
	if err != nil {
		t.Fatal(err)
	}
	resp, body := f.api(t, server, http.MethodGet, "/api/apply/count", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET apply count answers %d: %s", resp.StatusCode, body)
	}
	if body != `{"count":2}` {
		t.Errorf("count = %s, want {\"count\":2}", body)
	}
	resp, body = f.api(t, server, http.MethodGet, "/api/apply", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET apply answers %d: %s", resp.StatusCode, body)
	}
	for _, want := range []string{`"how":"resend"`, `"how":"start"`, `"TEAM-1 を直した"`, `"demo-builder"`, `"can_apply":true`, `"changes":[]`} {
		if !strings.Contains(body, want) {
			t.Errorf("apply = %s, want %s", body, want)
		}
	}
}
