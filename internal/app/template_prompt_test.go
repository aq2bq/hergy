package app_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// testProfiles is the one profile a test team names: kind is the profile's, so a
// team.yaml body names it rather than writing the kind itself (I7).
func testProfiles(dir string) map[string]settings.Profile {
	return map[string]settings.Profile{
		"claude-default": {Name: testProfileName("claude-default"), Kind: "claude", Path: filepath.Join(dir, "profiles.yaml")},
	}
}

// layer is one test's layer: the root a team template stands in, and that
// template's own directory. The layer holds the documents that are not the
// team's own (段 4): roles/<role>.md, and agreement.md when the layer writes
// one.
type layer struct {
	root string // the layer's root: roles/ and agreement.md stand here
	team string // the team template's own directory (teams/t)
}

// newLayer builds a layer with the template's directory, a role document for
// the role every test team names (r), and the shared agreement when one is given
// (empty for none).
func newLayer(t *testing.T, shared string) layer {
	t.Helper()
	root := t.TempDir()
	l := layer{root: root, team: filepath.Join(root, "teams", "t")}
	if err := os.MkdirAll(l.team, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "roles", "r.md"), oneRule("R0", "role doc"))
	if shared != "" {
		write(t, filepath.Join(root, "agreement.md"), shared)
	}
	return l
}

// sources is the catalog a prompt looks a role document and the shared agreement
// up in, over this layer. The global layer is a directory that is not there, so
// every lookup is answered by this layer.
func (l layer) sources() *catalog.Catalog {
	return catalog.New(agentcli.ProfileRules{}, filepath.Join(l.root, "global"), l.root, projectPath(l.root), source.Disk{},
		func(path string) string { return path })
}

// rel is where one document stands in the layer, for the assertions below.
func (l layer) rel(t *testing.T, path string) string {
	t.Helper()
	out, err := filepath.Rel(l.root, path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(out)
}

// built is one team template read: the template itself and its members as
// the launcher would take them (the same projection app builds).
type built struct {
	def    *templatefile.File
	starts []staffing.MemberStart
}

// parseTeam reads a team.yaml body written into the layer's template, with the
// one test profile.
func parseTeam(t *testing.T, l layer, text string) (*built, error) {
	t.Helper()
	return parse(text, "t", "", l, testProfiles(l.team))
}

func parse(text, name, runName string, l layer, profiles map[string]settings.Profile) (*built, error) {
	def, err := templateyaml.Read(templateyaml.Input{
		YAML:         text,
		Name:         name,
		Layer:        source.LayerLocal,
		TeamYAMLPath: filepath.Join(l.team, "team.yaml"),
		TeamDir:      l.team,
		Base:         projectPath(l.team),
		Reader:       source.Disk{},
	})
	if err != nil {
		return nil, err
	}
	if runName == "" {
		runName = name
	}
	starts, err := startsOf(def, runName, l, profiles)
	if err != nil {
		return nil, err
	}
	return &built{def: def, starts: starts}, nil
}

// startsOf is the member projection app builds: the herdr name, the profile's
// engine, and prompt.Member's text.
func startsOf(def *templatefile.File, runName string, l layer, profiles map[string]settings.Profile) ([]staffing.MemberStart, error) {
	names := fixtureNaming(runName)
	cat := l.sources()
	n, _ := domainname.ParseTemplateName(runName)
	target := resource.ModelTarget(domainplace.TemplateRef(domainplace.In(cat.Base()), n))
	out := make([]staffing.MemberStart, 0, len(def.Graph.Members))
	for i := range def.Graph.Members {
		node := &def.Graph.Members[i]
		herdr, nameErr := names.MemberTarget(node.Name)
		if nameErr != nil {
			return nil, i18n.Errorf("error.agent_name_pattern", names.Member(node.Name))
		}
		preview, failure := app.PreviewResourcePrompts(resource.Scope{Catalog: cat}, app.ResourcePromptInput{Target: target, Catalog: cat, Template: def, Member: node.Name.String(), Executable: "hergy"})
		if failure != nil {
			return nil, failure
		}
		if err := preview.Errors[node.Name.String()]; err != nil {
			return nil, err
		}
		text := preview.Built[0]
		value := profiles[node.Profile]
		out = append(out, staffing.MemberStart{
			Name: herdr, Short: node.Name.Short(), Role: node.Role, Profile: node.Profile,
			Kind: agentkind.FromProfile(value.Kind), Args: value.Args, Env: value.Env, Cwd: node.Cwd,
			Prompt: text.Text, RoleDoc: text.Role, HasRole: text.HasRole, Read: text.Read,
		})
	}
	return out, nil
}

func (b *built) usesProfiles() bool {
	return len(b.def.Graph.Members) > 0 || len(b.def.Graph.Workers) > 0
}

// workerProfile is what one member's workers pair with a purpose.
func workerProfile(def *templatefile.File, member, purpose string) (string, bool) {
	for _, worker := range def.Graph.Workers {
		if worker.From == member && worker.Purpose.String() == purpose {
			return worker.Profile, true
		}
	}
	return "", false
}

// teamText is a team.yaml body whose prompt is only the two doors, so the tests
// read what a member is handed without any other prompt part in the way. A
// template must keep both doors (d-0ccd), so every test team writes them and
// every test layer holds the role document r. Its turns are the shortest graph
// a team can have (段 5): the human hands the turn to a, and a hands it back.
func teamText() string {
	return "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}\"\n" +
		"members:\n  - name: a\n    role: r\n    profile: claude-default\n" +
		"turns:\n  - human -> a\n  - a -> human\n"
}

// oneRule is a rule file with one section (no heading) and one rule, so a test
// can put a known sentence into a member's prompt.
func oneRule(_ string, text string) string {
	return "- " + text + "\n"
}

// parseWorkersTeam builds a one-member team whose top-level workers: is the
// given block (already indented under workers:), with two profiles defined.
func parseWorkersTeam(t *testing.T, workers string) (*built, error) {
	t.Helper()
	l := newLayer(t, "")
	profiles := map[string]settings.Profile{
		"seeker":    {Name: testProfileName("seeker"), Kind: "claude"},
		"developer": {Name: testProfileName("developer"), Kind: "codex"},
	}
	return parse("version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{workers}\"\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"workers:\n"+workers+
		"turns:\n  - human -> lead\n  - lead -> human\n", "t", "", l, profiles)
}

// TestMemberReadsTheRoleThenTheTeamAgreement: the documents reach a member's
// prompt in the one order (段 4): the member's role document, then the team's own
// agreement. Built.Read carries the team's agreement, and the role document is
// the separate one that the member's own line shows. The agreement every team
// used to share is left in the layer and is not read (d-31ad).
func TestMemberReadsTheRoleThenTheTeamAgreement(t *testing.T) {
	l := newLayer(t, oneRule("S1", "shared doc"))
	write(t, filepath.Join(l.team, "agreement.md"), oneRule("T1", "team doc"))

	got, err := parseTeam(t, l, teamText())
	if err != nil {
		t.Fatal(err)
	}
	want := "- role doc\n\n- team doc\n\n"
	if got.starts[0].Prompt != want {
		t.Errorf("prompt = %q, want %q", got.starts[0].Prompt, want)
	}
	if strings.Contains(got.starts[0].Prompt, "S1") {
		t.Errorf("the shared agreement is read into the prompt:\n%s", got.starts[0].Prompt)
	}
	var read []string
	for _, doc := range got.starts[0].Read {
		read = append(read, l.rel(t, doc.Path))
	}
	if wantRead := "teams/t/agreement.md"; strings.Join(read, ",") != wantRead {
		t.Errorf("Read = %v, want %v", read, wantRead)
	}
	if !got.starts[0].HasRole || l.rel(t, got.starts[0].RoleDoc.Path) != "roles/r.md" {
		t.Errorf("the role document is %q, %v; want roles/r.md, true",
			got.starts[0].RoleDoc.Path, got.starts[0].HasRole)
	}
	if !got.def.HasAgreement || l.rel(t, got.def.Agreement.Path) != "teams/t/agreement.md" {
		t.Errorf("the team's agreement is %q, %v; want teams/t/agreement.md, true",
			got.def.Agreement.Path, got.def.HasAgreement)
	}
}

// TestMemberReadsNoAgreement: both agreements are optional (段 4): a team that
// writes none, in a layer that writes none, hands the member its role document
// and nothing else, and the prompt is what is left.
func TestMemberReadsNoAgreement(t *testing.T) {
	l := newLayer(t, "")
	got, err := parseTeam(t, l, teamText())
	if err != nil {
		t.Fatal(err)
	}
	if got.starts[0].Prompt != "- role doc\n" {
		t.Errorf("prompt = %q, want %q", got.starts[0].Prompt, "- role doc\n")
	}
	if len(got.starts[0].Read) != 0 {
		t.Errorf("Read = %v, want none", got.starts[0].Read)
	}
	if got.def.HasAgreement {
		t.Error("HasAgreement = true, want false")
	}
}

// TestParseRendersWhatIsSent: a rule file is rendered to Markdown, and only what
// a member reads reaches the prompt: the title, the headings, the intro and the
// rule's body. The revision and the note stay in the file.
func TestParseRendersWhatIsSent(t *testing.T) {
	l := newLayer(t, "")
	write(t, filepath.Join(l.team, "agreement.md"), `# TEAM PROTOCOL

## 基本

前置きである。

- 本文である。 理由である。
`)

	got, err := parseTeam(t, l, teamText())
	if err != nil {
		t.Fatal(err)
	}
	prompt := got.starts[0].Prompt
	for _, want := range []string{
		"# TEAM PROTOCOL", "## 基本", "前置きである。", "- 本文である。 理由である。",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing %q:\n%s", want, prompt)
		}
	}
	for _, unwanted := range []string{"revision", "保守する人のメモ"} {
		if strings.Contains(prompt, unwanted) {
			t.Errorf("prompt still contains %q:\n%s", unwanted, prompt)
		}
	}
}

func TestParseReadsProfilesIntoMembers(t *testing.T) {
	l := newLayer(t, "")
	profiles := map[string]settings.Profile{
		"lead": {Name: testProfileName("lead"), Kind: "claude", Args: []string{"--model", "opus"}, Path: "profiles.yaml"},
	}
	got, err := parse("version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{name}\"\nmembers:\n  - name: a\n    role: r\n    profile: lead\nturns:\n  - human -> a\n  - a -> human\n", "t", "", l, profiles)
	if err != nil {
		t.Fatal(err)
	}
	member := got.starts[0]
	if member.Kind != agentkind.FromProfile("claude") || member.Profile != "lead" {
		t.Errorf("member kind/profile = %q/%q, want claude/lead", member.Kind, member.Profile)
	}
	if strings.Join(member.Args, " ") != "--model opus" {
		t.Errorf("member args = %v", member.Args)
	}
	if !got.usesProfiles() {
		t.Error("usesProfiles() = false, want true")
	}
}

// TestWorkerNoteNamesTheAgentName: the member's "%{workers}" note says who a hired
// worker reports back to. That name is the member's herdr name, the same name
// the worker's own prompt uses, so it follows --as rather than the short name
// written in team.yaml (only the embedded hire command takes the short name).
func TestWorkerNoteNamesTheAgentName(t *testing.T) {
	l := newLayer(t, "")
	profiles := map[string]settings.Profile{
		"seeker": {Name: testProfileName("seeker"), Kind: "claude"},
	}
	got, err := parse("version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{workers}\"\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"workers:\n  - from: lead\n    purpose: build\n    profile: seeker\n"+
		"turns:\n  - human -> lead\n  - lead -> human\n",
		"t", "alt", l, profiles)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.starts[0].Prompt, "reports back to you (alt-lead)") {
		t.Errorf("the worker note does not name the herdr name (alt-lead):\n%s", got.starts[0].Prompt)
	}
	if strings.Contains(got.starts[0].Prompt, "reports back to you (lead)") {
		t.Errorf("the worker note names the short member name:\n%s", got.starts[0].Prompt)
	}
}

// TestWorkersReadPurposeProfilePairs: workers: is a list of member, purpose and
// profile, and each pair reaches that member's prompt.
func TestWorkersReadPurposeProfilePairs(t *testing.T) {
	got, err := parseWorkersTeam(t, "  - from: lead\n    purpose: research\n    profile: seeker\n"+
		"  - from: lead\n    purpose: build\n    profile: developer\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.def.Graph.Workers) == 0 {
		t.Fatal("workers: was not read")
	}
	if profile, ok := workerProfile(got.def, "lead", "build"); !ok || profile != "developer" {
		t.Errorf("workerProfile(build) = %q, %v, want developer, true", profile, ok)
	}
	if !got.usesProfiles() {
		t.Error("usesProfiles() = false, want true")
	}
	for _, want := range []string{"research → seeker", "build → developer"} {
		if !strings.Contains(got.starts[0].Prompt, want) {
			t.Errorf("the prompt does not pair %q:\n%s", want, got.starts[0].Prompt)
		}
	}
}

// TestTurnLeavesThePromptWithItsEdge is the golden of I13: the turns a member's
// prompt names come from the graph, so taking one turn out of turns: takes
// exactly that party out of the prompt and leaves every other line as it was.
func TestTurnLeavesThePromptWithItsEdge(t *testing.T) {
	l := newLayer(t, "")
	profiles := map[string]settings.Profile{"seeker": {Name: testProfileName("seeker"), Kind: "claude"}}
	head := "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{name}\\n%{turns}\"\nmembers:\n" +
		"  - name: lead\n    role: r\n    profile: seeker\n" +
		"  - name: spec\n    role: r\n    profile: seeker\n"
	full, err := parse(head+"turns:\n  - human -> lead\n  - lead -> spec\n  - lead -> human\n  - spec -> lead\n  - human -> spec\n", "t", "", l, profiles)
	if err != nil {
		t.Fatal(err)
	}
	less, err := parse(head+"turns:\n  - human -> lead\n  - lead -> human\n  - spec -> lead\n  - human -> spec\n", "t", "", l, profiles)
	if err != nil {
		t.Fatal(err)
	}

	// The lead hands the turn to spec and to the human; taking the turn to spec
	// away takes that one line out.
	specLine := fmt.Sprintf(i18n.T("turns.member_item"), "t-spec", "r") + "\n"
	if !strings.Contains(full.starts[0].Prompt, specLine) {
		t.Fatalf("the prompt does not name spec although lead -> spec is written:\n%s", full.starts[0].Prompt)
	}
	humanLine := i18n.T("turns.human_item") + "\n"
	if got := strings.Replace(full.starts[0].Prompt, specLine, "", 1); got != less.starts[0].Prompt {
		t.Errorf("taking lead -> spec away changed more than its line:\ngot:\n%s\nwant:\n%s", got, less.starts[0].Prompt)
	}
	if !strings.Contains(less.starts[0].Prompt, humanLine) {
		t.Errorf("taking one turn away took the turn to the human with it:\n%s", less.starts[0].Prompt)
	}
}

// TestMemberNameGetsTheTeamPrefix: the name written in team.yaml is the short member name;
// the member's herdr name is "<team>-<member>".
func TestMemberNameGetsTheTeamPrefix(t *testing.T) {
	l := newLayer(t, "")
	got, err := parseTeam(t, l, "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n  - name: lead\n    role: r\n    profile: claude-default\nturns:\n  - human -> lead\n  - lead -> human\n")
	if err != nil {
		t.Fatal(err)
	}
	member := got.starts[0]
	if member.Short.String() != "lead" {
		t.Errorf("Short = %q, want %q", member.Short.String(), "lead")
	}
	if member.Name.String() != "t-lead" {
		t.Errorf("Name = %q, want %q", member.Name.String(), "t-lead")
	}
}

// TestMemberNameTakesTheRunName: --as replaces the prefix, not the member name.
func TestMemberNameTakesTheRunName(t *testing.T) {
	l := newLayer(t, "")
	got, err := parse("version: 1\ndescription: a description for the test\nteam: dev\nprompt: \"%{role_doc}%{docs}%{name}\"\nmembers:\n  - name: lead\n    role: r\n    profile: claude-default\nturns:\n  - human -> lead\n  - lead -> human\n", "dev", "dev2", l, testProfiles(l.team))
	if err != nil {
		t.Fatal(err)
	}
	if got.starts[0].Name.String() != "dev2-lead" {
		t.Errorf("Name = %q, want %q", got.starts[0].Name.String(), "dev2-lead")
	}
	if got.starts[0].Short.String() != "lead" {
		t.Errorf("Short = %q, want %q", got.starts[0].Short.String(), "lead")
	}
}

// TestMemberNameTooLongForHerdrStops: the team name and the member name are each within
// their own pattern, but the combined herdr name is checked too.
func TestMemberNameTooLongForHerdrStops(t *testing.T) {
	l := newLayer(t, "")
	_, err := parse("version: 1\ndescription: a description for the test\nmembers:\n  - name: worker\n    role: r\n    profile: claude-default\nturns:\n  - human -> worker\n  - worker -> human\n",
		"abcdefghijklmnopqrstuvwxyz", "", l, testProfiles(l.team)) // 26 chars, over the team-name limit
	if err == nil {
		t.Fatal("an over-long herdr name did not stop the parse")
	}
	if !strings.Contains(err.Error(), "abcdefghijklmnopqrstuvwxyz-worker") {
		t.Errorf("error %q does not name the combined name", err)
	}
}

func fixtureNaming(s string) domainname.Naming {
	d, _ := domainname.ParseTemplateName(s)
	return domainname.TemplateNames(d)
}

func projectPath(raw string) domainplace.Project {
	p, err := domainplace.NewProject(raw)
	if err != nil {
		panic(err)
	}
	return p
}

func testProfileName(s string) domainname.ProfileName {
	n, err := domainname.ParseProfileName(s)
	if err != nil {
		panic(err)
	}
	return n
}

// The YAML reader must never panic, whatever the file holds. The seeds run with
// go test; the nightly workflow (go run ./tools/check nightly) runs them with
// -fuzz.
func FuzzRead(f *testing.F) {
	f.Add("version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{name}\"\nmembers:\n  - name: a\n    role: r\n    profile: claude-default\n")
	f.Add("version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{spawn}\"\nmembers:\n  - name: lead\n    role: r\n    profile: claude-default\n    may_spawn:\n      workers:\n        - purpose: 調査\n          profile: seeker\n")
	f.Add("version: 2\n")
	f.Add("members: [")
	f.Add("")
	f.Fuzz(func(t *testing.T, text string) {
		l := newLayer(t, "")
		profiles := map[string]settings.Profile{
			"claude-default": {Name: testProfileName("claude-default"), Kind: "claude"},
			"seeker":         {Name: testProfileName("seeker"), Kind: "claude"},
		}
		got, err := parse(text, "t", "", l, profiles)
		if (got == nil) == (err == nil) {
			t.Fatalf("parse = %v, %v: exactly one of the two must be set", got, err)
		}
	})
}
