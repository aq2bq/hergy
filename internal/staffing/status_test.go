package staffing

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestStatusRosterUsesCurrentInvocationsInTemplateAndHireOrder(t *testing.T) {
	teamInstance, err := name.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	configured := make([]MemberStart, 0, 2)
	for _, label := range []string{"lead", "builder"} {
		member, err := name.ParseMemberName(label)
		if err != nil {
			t.Fatal(err)
		}
		agent, err := teamInstance.Member(member)
		if err != nil {
			t.Fatal(err)
		}
		configured = append(configured, MemberStart{Name: agent, Role: label, Kind: agentkind.FromProfile("claude")})
	}
	launch := Restore(Registration{Ref: "launch", Instance: "demo", Invocations: map[string]Invocation{
		"demo-lead":    {Label: "demo-lead", ID: "lead", Pane: "lead-pane"},
		"demo-zextra":  {Label: "demo-zextra", ID: "zextra"},
		"demo-aextra":  {Label: "demo-aextra", ID: "aextra"},
		"demo-zworker": {Label: "demo-zworker", ID: "zworker", Pane: "worker-pane"},
	}, Hires: []Hire{{Name: "demo-zworker"}, {Name: "demo-aworker"}}})
	observed := []StatusAgent{
		{Label: "demo-lead", Pane: "old-pane", Kind: agentkind.FromProfile("codex")},
		{Label: "demo-zworker", Pane: "worker-pane"},
		{Label: "demo-lead", Pane: "lead-pane", Kind: agentkind.FromProfile("opencode")},
		{Label: "demo-lead", Pane: "lead-pane", Kind: agentkind.FromProfile("codex")},
		{Label: "demo-builder", Pane: "unknown-pane"},
	}
	rows := launch.StatusRoster(configured, observed)
	var labels []string
	for _, member := range rows {
		labels = append(labels, member.Name)
	}
	want := []string{"demo-lead", "demo-builder", "demo-aextra", "demo-zextra", "demo-zworker", "demo-aworker"}
	if !slices.Equal(labels, want) {
		t.Fatalf("roster = %v, want %v", labels, want)
	}
	if lead := rows[0]; !lead.Live || lead.Worker || lead.Role != "lead" ||
		lead.Observation != 2 || lead.Kind.String() != "opencode" {
		t.Fatalf("lead = %+v", lead)
	}
	if builder := rows[1]; builder.Live || builder.Worker || builder.Kind.String() != "claude" {
		t.Fatalf("builder = %+v", builder)
	}
	if present, absent := rows[4], rows[5]; !present.Live || !present.Worker || present.Observation != 1 || absent.Live || !absent.Worker {
		t.Fatalf("workers = %+v, %+v", present, absent)
	}
}
