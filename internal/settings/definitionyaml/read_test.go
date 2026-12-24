package definitionyaml_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/definitionfile"
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"
	"github.com/aq2bq/hergy/internal/source"
)

type layer struct {
	team string
}

func newLayer(t *testing.T) layer {
	t.Helper()
	return layer{team: filepath.Join(t.TempDir(), "teams", "t")}
}

func readTeam(l layer, text string) (*definitionfile.File, error) {
	def, err := definitionyaml.Read(definitionyaml.Input{
		YAML:         text,
		Name:         "t",
		Layer:        source.LayerLocal,
		TeamYAMLPath: filepath.Join(l.team, "team.yaml"),
		TeamDir:      l.team,
		Base:         projectPath(l.team),
		Reader:       source.Disk{},
	})
	if err != nil {
		return nil, err
	}
	return def, nil
}

func readWorkersTeam(t *testing.T, workers string) (*definitionfile.File, error) {
	t.Helper()
	l := newLayer(t)
	return readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{workers}\"\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"workers:\n"+workers+
		"turns:\n  - human -> lead\n  - lead -> human\n")
}

func TestMain(m *testing.M) {
	if err := i18n.Init(); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestYAMLTypeErrorsExplainTheExpectedValue(t *testing.T) {
	for _, test := range []struct {
		name, yaml, want string
	}{
		{"mapping", "version: 1\nworkers:\n  - review\n", "line 3: write key: value entries"},
		{"list", "version: 1\nmembers: lead\n", "line 2: write a list with a - before each item"},
		{"version", "version: wrong\n", "line 1: write a whole number"},
		{"unknown field", "version: 1\nunknown: true\n", "line 2: field unknown not found"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := definitionyaml.Read(definitionyaml.Input{YAML: test.yaml, TeamYAMLPath: "team.yaml"})
			want := "team.yaml: yaml: unmarshal errors:\n  " + test.want
			if err == nil || err.Error() != want {
				t.Errorf("Read error = %v, want %q", err, want)
			}
		})
	}
}

// TestReadHandsBackADefinitionWhoseTurnsCannotHold: a member that hands its turn
// to nobody stops the definition (I12a, I12b), and every command that reads it
// stops on the sentence. The definition itself comes back beside the error,
// because the parts of a prompt a change moves are readable from a graph that
// cannot hold: a screen's card shows the line a change takes away even when the
// change is what stops the definition (spec-teams 1.4.4, 監査 R11).
func TestReadHandsBackADefinitionWhoseTurnsCannotHold(t *testing.T) {
	l := newLayer(t)
	text := "version: 1\ndescription: 何かをする。\nmembers:\n" +
		"  - name: a\n    role: r\n    profile: claude-default\n" +
		"  - name: b\n    role: r\n    profile: claude-default\n" +
		"turns:\n  - human -> a\n  - a -> human\n  - a -> b\n"

	def, err := definitionyaml.Read(definitionyaml.Input{
		YAML:         text,
		Name:         "t",
		Layer:        source.LayerLocal,
		TeamYAMLPath: filepath.Join(l.team, "team.yaml"),
		TeamDir:      l.team,
		Base:         projectPath(l.team),
		Reader:       source.Disk{},
	})
	var gerr *definitionyaml.GraphError
	if !errors.As(err, &gerr) {
		t.Fatalf("read = %v, want the one that stops on b handing its turn to nobody", err)
	}
	if len(gerr.Problems) != 1 || gerr.Problems[0].Key != "error.graph_member_no_turn" {
		t.Errorf("the problems read %+v, want b handing its turn to nobody", gerr.Problems)
	}
	if def == nil || def.Graph == nil {
		t.Fatalf("the definition came back as %v, want it with its graph, for the parts a change moves", def)
	}
	if def.Name.String() != "t" {
		t.Errorf("the definition came back named %q, want t", def.Name.String())
	}
	b := settings.NodeID{Kind: settings.KindMember, Name: "b"}
	if _, ok := def.Graph.Member("b"); !ok {
		t.Error("the definition came back without b, want its members")
	}
	if got := def.Graph.Out(b); len(got) != 0 {
		t.Errorf("b hands its turn to %+v, want nobody", got)
	}
}

func TestTeamYAMLDocsAndRolesAreGone(t *testing.T) {
	cases := []struct{ name, key, want string }{
		{"docs", "docs: [old.yaml]\n", "agreement.md"},
		{"roles", "roles: [../roles]\n", "roles/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newLayer(t)
			_, err := readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\n"+tc.key+"members:\n  - name: a\n    role: r\n    profile: claude-default\n")
			if err == nil {
				t.Fatalf("%s: in team.yaml did not stop the read", tc.name)
			}
			for _, want := range []string{tc.name, tc.want} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

func TestParseStopsOnBrokenYAML(t *testing.T) {
	cases := []struct {
		name  string
		parse func() error
	}{
		{
			name: "team.yaml without a version",
			parse: func() error {
				_, err := readTeam(newLayer(t), "team: t\nmembers:\n  - name: a\n    role: r\n    profile: claude-default\n")
				return err
			},
		},
		{
			name: "team.yaml with an unknown key",
			parse: func() error {
				_, err := readTeam(newLayer(t), "version: 1\ndescription: a description for the test\nteam: t\nunknown_key: 1\nmembers:\n  - name: a\n    role: r\n    profile: claude-default\n")
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.parse(); err == nil {
				t.Error("broken YAML did not stop the parse")
			}
		})
	}
}

// TestWorkersStopsOnBrokenEntries: every way a workers: entry breaks stops the
// parse, naming the entry or the key it did not like.
func TestWorkersStopsOnBrokenEntries(t *testing.T) {
	cases := []struct{ name, block, want string }{
		{"an entry without a member", "  - purpose: research\n    profile: seeker\n", "from"},
		{"an entry without a purpose", "  - from: lead\n    profile: seeker\n", "purpose"},
		{"an entry without a profile", "  - from: lead\n    purpose: research\n", "profile"},
		{"two workers of one member and purpose", "  - from: lead\n    purpose: research\n    profile: seeker\n  - from: lead\n    purpose: research\n    profile: developer\n", "research"},
		{"a purpose with a comma", "  - from: lead\n    purpose: design,implement\n    profile: seeker\n", "own line"},
		{"a purpose with a Japanese comma", "  - from: lead\n    purpose: 設計、実装\n    profile: seeker\n", "own line"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readWorkersTeam(t, tc.block)
			if err == nil {
				t.Fatal("a broken workers: entry did not stop the parse")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

// TestMaySpawnIsGone: the workers moved to the top level (段 5). A member that
// still writes may_spawn is stopped with the sentence that says where they went,
// rather than being read as an unknown key.
func TestMaySpawnIsGone(t *testing.T) {
	l := newLayer(t)
	_, err := readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"    may_spawn:\n      workers:\n        - purpose: research\n          profile: seeker\n")
	if err == nil {
		t.Fatal("a member that still writes may_spawn did not stop the parse")
	}
	for _, want := range []string{"may_spawn", "workers:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

// TestSpawnPlaceholderIsGone: the part of a prompt template that lists the
// workers is %{workers} now. A template that still writes %{spawn} is stopped
// with the name of the part that replaced it (段 5).
func TestSpawnPlaceholderIsGone(t *testing.T) {
	l := newLayer(t)
	cases := []struct{ name, text string }{
		{"the team's own template", "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{spawn}\"\nmembers:\n  - name: lead\n    role: r\n    profile: seeker\n"},
		{"one member's template", "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n  - name: lead\n    role: r\n    profile: seeker\n    prompt: \"%{spawn}\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readTeam(l, tc.text)
			if err == nil {
				t.Fatal("a template that still writes %{spawn} did not stop the parse")
			}
			if !strings.Contains(err.Error(), "%{workers}") {
				t.Errorf("error %q does not name the new placeholder", err)
			}
		})
	}
}

// TestTurnsReadsTheGraph: turns: lines are read into the graph's turns, in the
// order they are written, with the human and the member names as the ends.
func TestTurnsReadsTheGraph(t *testing.T) {
	l := newLayer(t)
	got, err := readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{turns}\"\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"  - name: impl\n    role: r\n    profile: seeker\n"+
		"turns:\n  - human -> lead\n  - lead -> impl\n  - impl -> human\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"human -> lead", "lead -> impl", "impl -> human"}
	if len(got.Graph.DefinedEdges) != len(want) {
		t.Fatalf("turns = %v, want %v", got.Graph.DefinedEdges, want)
	}
	for i, edge := range got.Graph.DefinedEdges {
		if got := edge.String(); got != want[i] {
			t.Errorf("turns[%d] = %q, want %q", i, got, want[i])
		}
	}
}

// TestTurnsStopsOnBrokenLines: every way a turns: line breaks stops the parse.
func TestTurnsStopsOnBrokenLines(t *testing.T) {
	cases := []struct{ name, line, want string }{
		{"no arrow", "  - lead impl\n", "lead impl"},
		{"two arrows", "  - lead -> impl -> human\n", "->"},
		{"an empty left end", "  - -> lead\n", "->"},
		{"an empty right end", "  - lead ->\n", "->"},
		{"a kind prefix", "  - lead -> team:review\n", "team:review"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := newLayer(t)
			_, err := readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{turns}\"\nmembers:\n"+
				"  - name: lead\n    role: r\n    profile: seeker\n"+
				"turns:\n"+tc.line)
			if err == nil {
				t.Fatal("a broken turns: line did not stop the parse")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

// TestTurnsBrokenLineNamesTheLine: a broken turns: line is reported by the line
// a person counts, not by the index hergy walks, so "turns:" does not appear
// twice (spec/33, 段 7).
func TestTurnsBrokenLineNamesTheLine(t *testing.T) {
	l := newLayer(t)
	// The broken line is the second one, so a person calls it line 2.
	_, err := readTeam(l, "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}%{turns}\"\nmembers:\n"+
		"  - name: lead\n    role: r\n    profile: seeker\n"+
		"turns:\n  - human -> lead\n  - lead impl\n")
	if err == nil {
		t.Fatal("a broken turns: line did not stop the parse")
	}
	want := i18n.Tf("label.turns_line", 2)
	if !strings.Contains(err.Error(), want) {
		t.Errorf("the error %q does not name %q", err, want)
	}
}

// TestParseKeepsAnUnknownProfile: a profile profiles.yaml does not hold is not
// the reading's business (spec-teams 1.9): the file reads with the name as it is
// written, so a screen draws the definition and a person fixes the name, and
// the check reports the name the definition cannot resolve.
func TestParseKeepsAnUnknownProfile(t *testing.T) {
	got, err := readTeam(newLayer(t), "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n  - name: a\n    role: r\n    profile: absent\nturns:\n  - human -> a\n  - a -> human\n")
	if err != nil {
		t.Fatalf("a profile that does not exist stopped the parse: %v", err)
	}
	if got.Graph.Members[0].Profile != "absent" {
		t.Errorf("the member's profile reads %q, want the name as it is written", got.Graph.Members[0].Profile)
	}
}

// TestMemberCannotWriteItsOwnEngine: kind, args and env are the profile's, so a
// member that writes one of them is stopped with the sentence that says where it
// goes (I7). The three are refused the same way, so a file that reads a member
// with one of them is fixed before the team boots.
func TestMemberCannotWriteItsOwnEngine(t *testing.T) {
	cases := []struct{ name, member, want string }{
		{"kind", "    kind: claude\n", "kind"},
		{"args", "    args: [--model, opus]\n", "args"},
		{"env", "    env: {ANTHROPIC_MODEL: opus}\n", "env"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readTeam(newLayer(t), "version: 1\ndescription: a description for the test\nteam: t\nprompt: \"%{role_doc}%{docs}\"\nmembers:\n  - name: lead\n    role: r\n    profile: claude-default\n"+tc.member)
			if err == nil {
				t.Fatalf("a member writing %s did not stop the parse", tc.name)
			}
			for _, want := range []string{"lead", tc.want, "profiles.yaml"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}

// TestMemberNeedsAProfile: a member with no profile has no engine at all, and is
// stopped with the way to give it one.
func TestMemberNeedsAProfile(t *testing.T) {
	_, err := readTeam(newLayer(t), "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n  - name: lead\n    role: r\n")
	if err == nil {
		t.Fatal("a member with no profile did not stop the parse")
	}
	for _, want := range []string{"lead", "profile", "profiles.yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

// TestMemberNameWithTeamPlaceholderStops: the team name is added for the writer,
// so a literal %{team} left in a member name is refused.
func TestMemberNameWithTeamPlaceholderStops(t *testing.T) {
	_, err := readTeam(newLayer(t), "version: 1\ndescription: a description for the test\nteam: t\nmembers:\n  - name: \"%{team}-lead\"\n    role: r\n    profile: claude-default\n")
	if err == nil {
		t.Fatal("a member name with %{team} did not stop the parse")
	}
	if !strings.Contains(err.Error(), "%{team}") {
		t.Errorf("error %q does not name the leftover placeholder", err)
	}
}

// TestParseReadsTheDescription: team.yaml's description: is required (d-5f55) and
// is the one line saying which case the team is meant for. The ends of what it
// wrote are trimmed, so a block scalar's trailing newline is not a second line.
func TestParseReadsTheDescription(t *testing.T) {
	l := newLayer(t)
	// teamWith is a team.yaml body with the given text in place of the description
	// line, so each case writes only what it is about.
	teamWith := func(description string) string {
		return "version: 1\n" + description +
			"team: t\nprompt: \"%{role_doc}%{docs}\"\nmembers:\n  - name: a\n    role: r\n    profile: claude-default\n" +
			"turns:\n  - human -> a\n  - a -> human\n"
	}
	for _, tc := range []struct {
		name        string
		yaml        string
		description string
	}{
		{
			name:        "one line",
			yaml:        teamWith("description:  hergy をよくする  \n"),
			description: "hergy をよくする",
		},
		{
			name:        "a block scalar",
			yaml:        teamWith("description: |-\n  one line\n"),
			description: "one line",
		},
		{
			name:        "a block scalar with a trailing newline",
			yaml:        teamWith("description: |\n  one line\n"),
			description: "one line",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readTeam(l, tc.yaml)
			if err != nil {
				t.Fatal(err)
			}
			if got.Description != tc.description {
				t.Errorf("Description = %q, want %q", got.Description, tc.description)
			}
		})
	}
}

// TestParseStopsOnADescriptionThatIsNotOneLine: a definition that writes none,
// writes an empty one, or writes one over more than one line does not read
// (d-5f55). A definition that still writes the old mission: is stopped too, with
// the sentence that says to write description: instead, and is not read as one.
func TestParseStopsOnADescriptionThatIsNotOneLine(t *testing.T) {
	l := newLayer(t)
	teamWith := func(description string) string {
		return "version: 1\n" + description +
			"team: t\nprompt: \"%{role_doc}%{docs}\"\nmembers:\n  - name: a\n    role: r\n    profile: claude-default\n"
	}
	cases := []struct{ name, description, key string }{
		{"no description", "", "error.description_missing"},
		{"written empty", "description: \"\"\n", "error.description_missing"},
		{"written blank", "description: \"  \"\n", "error.description_missing"},
		{"over two lines", "description: |-\n  first\n  second\n", "error.description_multiline"},
		{"the old mission key", "mission: hergy をよくする\n", "error.mission_gone"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readTeam(l, teamWith(tc.description))
			if err == nil {
				t.Fatalf("a definition with %s did not stop the parse", tc.name)
			}
			// The error carries the file's path, the way the other reading
			// errors do (D2).
			want := i18n.Tf(tc.key, filepath.Join(l.team, "team.yaml"))
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q does not say %q", err, want)
			}
		})
	}
}
