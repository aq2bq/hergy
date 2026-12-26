package templatediff_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/settings/templatediff"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
)

func TestMain(m *testing.M) {
	if err := i18n.Init(); err != nil {
		os.Exit(1)
	}
	// The design's lines are Japanese; the tests read them as the design writes
	// them.
	if err := i18n.Use("ja"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func oneRule(_ string, text string) string {
	return "- " + text + "\n"
}

// layer is a test's layer: the root roles/ stand in, and the demo template's
// own directory.
type layer struct {
	root string
	team string
}

func newLayer(t *testing.T) layer {
	t.Helper()
	root := t.TempDir()
	l := layer{root: root, team: filepath.Join(root, "teams", "demo")}
	if err := os.MkdirAll(l.team, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "roles", "lead.md"), oneRule("L1", "lead doc"))
	write(t, filepath.Join(root, "roles", "spec.md"), oneRule("S1", "spec doc"))
	return l
}

func (l layer) catalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	return catalog.New(agentcli.ProfileRules{}, filepath.Join(l.root, "global"), l.root, projectPath(l.root), source.Disk{},
		func(path string) string { return path })
}

// profiles is the two profiles a test team template names, with two kinds so a profile
// change can move the launch.
func (l layer) profiles() map[string]settings.Profile {
	path := filepath.Join(l.team, "profiles.yaml")
	return map[string]settings.Profile{
		"claude-default": {Name: testProfileName("claude-default"), Kind: "claude", Path: path},
		"codex-default":  {Name: testProfileName("codex-default"), Kind: "codex", Path: path},
	}
}

func (l layer) read(t *testing.T, text string) *templatefile.File {
	t.Helper()
	def, err := templateyaml.Read(templateyaml.Input{
		YAML:         text,
		Name:         "demo",
		Layer:        source.LayerLocal,
		TeamYAMLPath: filepath.Join(l.team, "team.yaml"),
		TeamDir:      l.team,
		Base:         projectPath(l.team),
		Reader:       source.Disk{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return def
}

func (l layer) view(t *testing.T, def *templatefile.File) templatediff.View {
	t.Helper()
	return templatediff.View{
		Template: def,
		Profiles: l.profiles(),
		Run: prompt.Run{
			Instance:   fixtureDemoNaming(),
			Executable: "hergy",
			Base:       projectPath(l.team),
			Reader:     source.Disk{},
			Sources:    l.catalog(t),
		},
	}
}

// run is the facts a prompt is built with, for the I13 check below.
func (l layer) run(t *testing.T) prompt.Run {
	return l.view(t, nil).Run
}

func memberID(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

// teamText is the test team: two members, one worker lead may hire, and the
// shortest valid turns graph (段 5).
func teamText() string {
	return "version: 1\ndescription: a description for the test\nteam: demo\n" +
		"members:\n" +
		"  - name: lead\n    role: lead\n    profile: claude-default\n" +
		"  - name: spec\n    role: spec\n    profile: claude-default\n" +
		"workers:\n  - from: lead\n    purpose: 試作\n    profile: claude-default\n" +
		"turns:\n  - human -> lead\n  - lead -> spec\n  - spec -> lead\n  - lead -> human\n  - human -> spec\n"
}

// TestOfTurnRemovalMovesOnlyTheMemberThatHandsIt is the I13 golden: taking
// lead -> spec out of the template leaves lead's turns part carrying spec, no
// other member has a Change, and the prompt itself no longer hands the turn to
// spec (it is still in the roster, which did not move).
func TestOfTurnRemovalMovesOnlyTheMemberThatHandsIt(t *testing.T) {
	l := newLayer(t)
	before := l.read(t, teamText())
	edited, err := templateyaml.EditYAML([]byte(teamText()), "team.yaml", settings.RemoveEdgeEdit{From: memberID("lead"), To: memberID("spec")})
	if err != nil {
		t.Fatal(err)
	}
	after := l.read(t, string(edited))

	changes := templatediff.Of(l.view(t, before), l.view(t, after))
	want := []templatediff.Change{{
		Member:   "lead",
		Template: "demo",
		Parts: []templatediff.PartChange{{
			Part:    templatediff.Turns,
			Removed: []templatediff.Named{{Name: "spec", Role: "spec"}},
		}},
	}}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("Of = %+v, want %+v", changes, want)
	}

	run := l.run(t)
	for i := range before.Graph.Members {
		bm := before.Graph.Members[i]
		am, ok := after.Graph.Member(bm.Name.String())
		if !ok {
			t.Fatalf("%s is not in the after template", bm.Name.String())
		}
		bt, err := prompt.Member(before, &bm, run)
		if err != nil {
			t.Fatal(err)
		}
		at, err := prompt.Member(after, &am, run)
		if err != nil {
			t.Fatal(err)
		}
		if bm.Name.String() == "lead" && bt.Text == at.Text {
			t.Errorf("lead's prompt did not move")
		}
		if bm.Name.String() != "lead" && bt.Text != at.Text {
			t.Errorf("%s's prompt moved, but no Change says so", bm.Name.String())
		}
	}
	leadTurns := prompt.TurnsNote("", prompt.TurnsOf(after, "lead", fixtureDemoNaming()))
	if strings.Contains(string(leadTurns), "spec") {
		t.Errorf("lead's turns still name spec: %q", leadTurns)
	}
}

// TestOfProfileChangeMovesTheLaunch: naming another profile moves how the member
// is started, and nothing else.
func TestOfProfileChangeMovesTheLaunch(t *testing.T) {
	l := newLayer(t)
	before := l.read(t, teamText())
	edited, err := templateyaml.EditYAML([]byte(teamText()), "team.yaml", settings.MemberProfileEdit{Member: "lead", Profile: "codex-default"})
	if err != nil {
		t.Fatal(err)
	}
	after := l.read(t, string(edited))

	changes := templatediff.Of(l.view(t, before), l.view(t, after))
	want := []templatediff.Change{{Member: "lead", Template: "demo", Parts: []templatediff.PartChange{{Part: templatediff.Launch}}}}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("Of = %+v, want %+v", changes, want)
	}
}

// TestOfRoleChangeMovesTheRosterAndTheRoleDocument: a role change reads another
// document and changes the roster every member reads, so every member has a
// Change.
func TestOfRoleChangeMovesTheRosterAndTheRoleDocument(t *testing.T) {
	l := newLayer(t)
	before := l.read(t, teamText())
	edited, err := templateyaml.EditYAML([]byte(teamText()), "team.yaml", settings.MemberRoleEdit{Member: "spec", Role: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	after := l.read(t, string(edited))

	changes := templatediff.Of(l.view(t, before), l.view(t, after))
	if len(changes) != 2 {
		t.Fatalf("Of = %+v, want both members", changes)
	}
	byMember := map[string][]templatediff.PartChange{}
	for _, change := range changes {
		byMember[change.Member] = change.Parts
	}
	if !hasPart(byMember["spec"], templatediff.RoleDocument) {
		t.Errorf("spec's parts = %+v, want a role document part", byMember["spec"])
	}
	for _, member := range []string{"lead", "spec"} {
		if !hasPart(byMember[member], templatediff.Roster) {
			t.Errorf("%s's parts = %+v, want a roster part", member, byMember[member])
		}
	}
}

// TestOfARuleDocumentChangeMovesTheAgreements: a screen that writes one rule of
// a document writes the same path, so the change is read from the text both
// sides read, not from the paths (段 4, 設計 7.3)。Both members read the team template's
// own agreement, so both have an Agreements part.
func TestOfARuleDocumentChangeMovesTheAgreements(t *testing.T) {
	l := newLayer(t)
	write(t, filepath.Join(l.team, "team.yaml"), teamText())
	write(t, filepath.Join(l.root, "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	agreement := filepath.Join(l.team, "agreement.md")
	write(t, agreement, oneRule("A1", "前の文"))
	cat := l.catalog(t)
	before, err := cat.Read("demo")
	if err != nil {
		t.Fatal(err)
	}
	with := cat.With(agreement, oneRule("A1", "後の文"))
	after, err := with.Read("demo")
	if err != nil {
		t.Fatal(err)
	}

	changes := templatediff.Of(
		templatediff.View{Template: before, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: cat.Reader(), Sources: cat}},
		templatediff.View{Template: after, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: with.Reader(), Sources: with}},
	)
	if len(changes) != 2 {
		t.Fatalf("Of = %+v, want both members", changes)
	}
	for _, change := range changes {
		if !hasPart(change.Parts, templatediff.Agreements) {
			t.Errorf("%s's parts = %+v, want an agreements part", change.Member, change.Parts)
		}
	}
}

// TestOfTheSameValuesInAnotherShapeChangesNothing is spec/42 N1: a document
// written back with the same values reads the same, so no member's prompt moves
// and no team template is told to take it up. The two texts differ only in the shape the
// file was written with (a quoted reason, a blank line).
func TestProseWhitespaceChangesBothReaders(t *testing.T) {
	l := newLayer(t)
	write(t, filepath.Join(l.team, "team.yaml"), teamText())
	write(t, filepath.Join(l.root, "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	agreement := filepath.Join(l.team, "agreement.md")
	write(t, agreement, "# 題\n本文  \n")
	cat := l.catalog(t)
	before, err := cat.Read("demo")
	if err != nil {
		t.Fatal(err)
	}
	// The same document, in the shape Emit writes: the quoting and the blank
	// line differ, the values do not.
	with := cat.With(agreement, "# 題\n本文\n")
	after, err := with.Read("demo")
	if err != nil {
		t.Fatal(err)
	}

	changes := templatediff.Of(
		templatediff.View{Template: before, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: cat.Reader(), Sources: cat}},
		templatediff.View{Template: after, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: with.Reader(), Sources: with}},
	)
	if len(changes) != 2 {
		t.Fatalf("Of = %+v, want both readers to receive the changed prose", changes)
	}
}

func hasPart(parts []templatediff.PartChange, part templatediff.Part) bool {
	for _, p := range parts {
		if p.Part == part {
			return true
		}
	}
	return false
}

// TestOfLeavesOutAPartTheBuiltPromptDoesNotShow is N1: a template whose
// prompt: writes no %{turns} reads the same text after a turn leaves, so Of
// reports no changed turn.
func TestOfLeavesOutAPartTheBuiltPromptDoesNotShow(t *testing.T) {
	l := newLayer(t)
	text := strings.Replace(teamText(), "team: demo\n", "team: demo\nprompt: \"%{role_doc}%{docs}\"\n", 1)
	before := l.read(t, text)
	edited, err := templateyaml.EditYAML([]byte(text), "team.yaml", settings.RemoveEdgeEdit{From: memberID("lead"), To: memberID("spec")})
	if err != nil {
		t.Fatal(err)
	}
	after := l.read(t, string(edited))

	changes := templatediff.Of(l.view(t, before), l.view(t, after))
	if len(changes) != 0 {
		t.Fatalf("Of = %+v, want no change (the prompt text does not move)", changes)
	}
}

func TestFirstLineTitleChangeUpdatesEveryRoster(t *testing.T) {
	l := newLayer(t)
	write(t, filepath.Join(l.team, "team.yaml"), teamText())
	write(t, filepath.Join(l.root, "profiles.yaml"), "version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	role := filepath.Join(l.root, "roles", "spec.md")
	write(t, role, "# 要求定義担当\n本文はそのまま。\n")
	cat := l.catalog(t)
	before, err := cat.Read("demo")
	if err != nil {
		t.Fatal(err)
	}
	with := cat.With(role, "# 要求整理担当\n本文はそのまま。\n")
	after, err := with.Read("demo")
	if err != nil {
		t.Fatal(err)
	}
	changes := templatediff.Of(
		templatediff.View{Template: before, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: cat.Reader(), Sources: cat}},
		templatediff.View{Template: after, Profiles: l.profiles(), Run: prompt.Run{Instance: fixtureDemoNaming(), Base: projectPath(l.team), Reader: with.Reader(), Sources: with}},
	)
	if len(changes) != 2 {
		t.Fatalf("changes=%+v", changes)
	}
	for _, change := range changes {
		if !hasPart(change.Parts, templatediff.Roster) {
			t.Fatalf("roster not updated: %+v", change)
		}
	}
}
