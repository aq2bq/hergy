package rexdriver

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

func TestRexResumeChoiceUsesOnlyItsRegisteredBlock(t *testing.T) {
	store := staffingfile.At(t.TempDir())
	project, err := place.NewProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	teamInstance, _ := name.ParseInstanceName("demo")
	def, _ := name.ParseTemplateName("demo")
	lead, _ := name.ParseMemberName("lead")
	other, _ := name.ParseMemberName("other")
	member, _ := teamInstance.Member(lead)
	unregistered, _ := teamInstance.Member(other)
	session, _ := rexid.ParseSession("session:01a27827-3a32-7de2-8311-7bab3356b0bd")
	window, _ := rexid.ParseWindow("window:01a27827-3a5c-74e5-a45d-90b85942a5e0")
	block, _ := rexid.ParseBlock("block:01a27827-3a33-7c5c-b1d2-efc82d98023c")
	gen, err := store.Reserve(teamInstance, staffingfile.LaunchInputs{Template: def, Project: project, TeamYAML: project,
		Workspace: staffingfile.Workspace{ID: session.String()}}, "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.NewRexAttempt(teamInstance, gen, member.String(), agentkind.FromProfile("codex"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PlaceRexAttempt(teamInstance, gen, a, window, block); err != nil {
		t.Fatal(err)
	}
	readChoice := 0
	d := &Rex{ctx: t.Context(), run: func(_ context.Context, _ []byte, args ...string) ([]byte, error) {
		if slices.Equal(args, []string{"api", "call", "-s", session.String(), "session.view"}) {
			return []byte(`{"session_id":"` + session.String() + `","windows":[{"window_id":"` + window.String() + `","layers":[{"blocks":[{"block_id":"` + block.String() + `","label":"demo-lead"}]}]}]}`), nil
		}
		if slices.Equal(args, []string{"block", "call", "-s", session.String(), "-b", block.String(), "program_resume_records"}) {
			readChoice++
			return []byte(`{"records":[{"chosen":true,"trusted":true,"command":["/bin/codex","resume","01a27827-3a33-7c5c-b1d2-efc82d98023c"],"env":["secret=value"]}]}`), nil
		}
		return nil, errors.New("unexpected Rex request")
	}}
	d.query = queryFromCommands(d.run)
	d.bind(teamInstance, gen, session, store)
	selected := d
	if _, err := selected.ChosenResume(unregistered); !staffingrex.Is(err, staffingrex.Gone) {
		t.Fatalf("foreign label result: %v", err)
	}
	got, err := selected.ChosenResume(member)
	if err != nil || got != (ResumeChoice{Chosen: true, Trusted: true, Session: "01a27827-3a33-7c5c-b1d2-efc82d98023c"}) || readChoice != 1 {
		t.Fatalf("choice = %+v, %v, calls = %d", got, err, readChoice)
	}
}
