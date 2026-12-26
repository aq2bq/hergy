// These are the tests of editing team.yaml (C3): one op changes one place, and
// every line the op does not touch comes back byte for byte. The golden files
// under testdata/edit are the after of each op, and the assertions below also
// take the changed lines out of both sides and compare the rest, so a line that
// quietly moved or a comment that was lost fails even if the golden is stale.
package templateyaml_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
)

var update = flag.Bool("update", false, "rewrite the golden files under testdata/edit")

// memberID is a member as a turns: line writes it.
func memberID(name string) settings.NodeID {
	return settings.NodeID{Kind: settings.KindMember, Name: name}
}

// humanID is the human as a turns: line writes it.
func humanID() settings.NodeID {
	return settings.NodeID{Kind: settings.KindHuman, Name: "human"}
}

// editCase is one op, the golden file its after stands in, and the lines that
// leave and come in (so the rest of the file can be compared on its own).
type editCase struct {
	name    string
	op      settings.TemplateEdit
	path    string // the team.yaml a member op needs for its team template name; "" is "team.yaml"
	golden  string
	removed []string
	added   []string
	multi   bool // the op changes more than one region
}

func editCases() []editCase {
	return []editCase{
		{
			name:   "description",
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			golden: "description.yaml",
			removed: []string{
				`description: "いまの説明" # 説明は 1 行`,
			},
			added: []string{
				`description: "あたらしい説明" # 説明は 1 行`,
			},
		},
		{
			name:   "member-role-keeps-the-quotes",
			op:     settings.MemberRoleEdit{Member: "lead", Role: "reviewer"},
			golden: "member_role.yaml",
			removed: []string{
				`    role: "lead" # ロールは引用してある`,
			},
			added: []string{
				`    role: "reviewer" # ロールは引用してある`,
			},
		},
		{
			name:   "member-profile",
			op:     settings.MemberProfileEdit{Member: "spec", Profile: "coder"},
			golden: "member_profile.yaml",
			removed: []string{
				`    profile: reviewer`,
			},
			added: []string{
				`    profile: coder`,
			},
		},
		{
			name:   "add-turn",
			op:     settings.AddEdgeEdit{From: memberID("spec"), To: humanID()},
			golden: "add_turn.yaml",
			added: []string{
				`  - spec -> human`,
			},
		},
		{
			name:   "remove-turn",
			op:     settings.RemoveEdgeEdit{From: memberID("lead"), To: memberID("spec")},
			golden: "remove_turn.yaml",
			removed: []string{
				`  - lead -> spec`,
			},
		},
		{
			name:   "add-worker",
			op:     settings.AddWorkerEdit{From: "spec", Purpose: "試作", Profile: "planner"},
			golden: "add_worker.yaml",
			added: []string{
				`  - from: spec`,
				`    purpose: 試作`,
				`    profile: planner`,
			},
		},
		{
			name:   "remove-worker",
			op:     settings.RemoveWorkerEdit{From: "lead", Purpose: "実装"},
			golden: "remove_worker.yaml",
			removed: []string{
				`  - from: lead`,
				`    purpose: 実装`,
				`    profile: coder`,
			},
		},
		{
			name:   "worker-profile",
			op:     settings.WorkerProfileEdit{From: "spec", Purpose: "調査", Profile: "coder"},
			golden: "worker_profile.yaml",
			removed: []string{
				`    profile: reader`,
			},
			added: []string{
				`    profile: coder`,
			},
		},
		{
			name:   "add-member",
			op:     settings.AddMember("ops", "builder", "coder"),
			path:   "teams/demo/team.yaml",
			golden: "add_member.yaml",
			added: []string{
				`  - name: ops`,
				`    role: builder`,
				`    profile: coder`,
			},
		},
		{
			name:   "remove-member",
			op:     settings.RemoveMember("lead"),
			path:   "teams/demo/team.yaml",
			golden: "remove_member.yaml",
			removed: []string{
				`  # 進行を見る lead`,
				`  - name: lead`,
				`    role: "lead" # ロールは引用してある`,
				`    profile: planner`,
				`  - human -> lead`,
				`  - lead -> spec`,
				`  - spec -> lead`,
				`  - lead -> human`,
				`turns:`,
				`  - from: lead`,
				`    purpose: 実装`,
				`    profile: coder`,
			},
			added: []string{
				`turns: []`,
			},
			multi: true,
		},
		{
			name:   "rename-member",
			op:     settings.RenameMember("spec", "writer"),
			path:   "teams/demo/team.yaml",
			golden: "rename_member.yaml",
			removed: []string{
				`  - name: spec`,
				`  - lead -> spec`,
				`  - spec -> lead`,
				`  - from: spec`,
			},
			added: []string{
				`  - name: writer`,
				`  - lead -> writer`,
				`  - writer -> lead`,
				`  - from: writer`,
			},
			multi: true,
		},
		{
			name:   "move-worker",
			op:     settings.MoveWorker("lead", "実装", "spec"),
			path:   "teams/demo/team.yaml",
			golden: "move_worker.yaml",
			removed: []string{
				`  - from: lead`,
			},
			added: []string{
				`  - from: spec`,
			},
		},
	}
}

// handCases is the same eight ops against the hand-written before: the file a
// person wrote, with blank lines, a four-space indent, comments lined up after
// the values, and CRLF.
func handCases() []editCase {
	return []editCase{
		{
			name:   "description",
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			golden: "hand_description.yaml",
			removed: []string{
				`description: "いまの説明" # 説明は 1 行`,
			},
			added: []string{
				`description: "あたらしい説明" # 説明は 1 行`,
			},
		},
		{
			name:   "member-role-keeps-the-quotes",
			op:     settings.MemberRoleEdit{Member: "lead", Role: "reviewer"},
			golden: "hand_member_role.yaml",
			removed: []string{
				`      role: "lead" # ロールは引用してある`,
			},
			added: []string{
				`      role: "reviewer" # ロールは引用してある`,
			},
		},
		{
			name:   "member-profile",
			op:     settings.MemberProfileEdit{Member: "spec", Profile: "coder"},
			golden: "hand_member_profile.yaml",
			removed: []string{
				`      profile: reviewer`,
			},
			added: []string{
				`      profile: coder`,
			},
		},
		{
			name:   "add-turn",
			op:     settings.AddEdgeEdit{From: memberID("spec"), To: humanID()},
			golden: "hand_add_turn.yaml",
			added: []string{
				`    - spec -> human`,
			},
		},
		{
			name:   "remove-turn",
			op:     settings.RemoveEdgeEdit{From: memberID("lead"), To: memberID("spec")},
			golden: "hand_remove_turn.yaml",
			removed: []string{
				`    - lead -> spec`,
			},
		},
		{
			name:   "add-worker",
			op:     settings.AddWorkerEdit{From: "spec", Purpose: "試作", Profile: "planner"},
			golden: "hand_add_worker.yaml",
			added: []string{
				`    - from: spec`,
				`      purpose: 試作`,
				`      profile: planner`,
			},
		},
		{
			name:   "remove-worker",
			op:     settings.RemoveWorkerEdit{From: "lead", Purpose: "実装"},
			golden: "hand_remove_worker.yaml",
			removed: []string{
				`    - from: lead`,
				`      purpose: 実装`,
				`      profile: coder`,
			},
		},
		{
			name:   "worker-profile",
			op:     settings.WorkerProfileEdit{From: "spec", Purpose: "調査", Profile: "coder"},
			golden: "hand_worker_profile.yaml",
			removed: []string{
				`      profile: reader`,
			},
			added: []string{
				`      profile: coder`,
			},
		},
	}
}

func editGolden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "edit", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestEditYAMLKeepsEveryLineItDoesNotTouch: each op changes its one place, the
// after matches its golden, and taking the changed lines out of the before and
// the after leaves the same lines in the same order.
func TestEditYAMLKeepsEveryLineItDoesNotTouch(t *testing.T) {
	before := editGolden(t, "before.yaml")
	for _, tc := range editCases() {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if path == "" {
				path = "team.yaml"
			}
			got, err := templateyaml.EditYAML([]byte(before), path, tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if *update {
				if err := os.WriteFile(filepath.Join("testdata", "edit", tc.golden), got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want := editGolden(t, tc.golden)
			if string(got) != want {
				t.Errorf("EditYAML changed more than the op:\n--- got ---\n%s\n--- want ---\n%s", got, want)
			}
			if tc.multi {
				assertRest(t, before, string(got), tc.removed, tc.added)
			} else {
				assertOnly(t, before, string(got), tc.removed, tc.added)
			}
		})
	}
}

// TestEditYAMLLeavesAFileInItsOwnForm: the before file is already the form hergy
// writes (a two-space indent, no blank lines, one space before a comment), so
// writing the same value back gives the file byte for byte. This is why every
// line the op does not touch can come back unchanged.
func TestEditYAMLLeavesAFileInItsOwnForm(t *testing.T) {
	before := editGolden(t, "before.yaml")
	got, err := templateyaml.EditYAML([]byte(before), "team.yaml", settings.DescriptionEdit{Text: "いまの説明"})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != before {
		t.Errorf("writing the same description rewrote the file:\n--- got ---\n%s", got)
	}
}

// TestEditYAMLStopsOnANameTheFileDoesNotHold: an op that names a member, a turn
// or a worker the file does not hold is an error, so a screen that acts on a
// stale row is told (I12).
func TestEditYAMLStopsOnANameTheFileDoesNotHold(t *testing.T) {
	before := editGolden(t, "before.yaml")
	cases := []struct {
		name string
		op   settings.TemplateEdit
		path string
		want string
	}{
		{"no member", settings.MemberRoleEdit{Member: "nope", Role: "lead"}, "", i18n.Tf("error.edit_no_member", "nope")},
		{"no member profile", settings.MemberProfileEdit{Member: "nope", Profile: "lead"}, "", i18n.Tf("error.edit_no_member", "nope")},
		{"turn twice", settings.AddEdgeEdit{From: memberID("lead"), To: memberID("spec")}, "", i18n.Tf("error.edit_turn_twice", "lead -> spec")},
		{"no turn", settings.RemoveEdgeEdit{From: memberID("spec"), To: humanID()}, "", i18n.Tf("error.edit_no_turn", "spec -> human")},
		{"turn end is not a node", settings.AddEdgeEdit{From: memberID("nope"), To: humanID()}, "", i18n.Tf("error.graph_edge_from", "nope -> human", "nope")},
		{"turn start is not a node", settings.AddEdgeEdit{From: humanID(), To: memberID("nope")}, "", i18n.Tf("error.graph_edge_to", "human -> nope", "nope")},
		{"worker from is not a member", settings.AddWorkerEdit{From: "nope", Purpose: "試作", Profile: "planner"}, "", i18n.Tf("error.graph_worker_from", "nope")},
		{"worker twice", settings.AddWorkerEdit{From: "lead", Purpose: "実装", Profile: "coder"}, "", i18n.Tf("error.edit_worker_twice", "実装", "lead")},
		{"no worker", settings.RemoveWorkerEdit{From: "lead", Purpose: "試作"}, "", i18n.Tf("error.edit_no_worker", "試作", "lead")},
		{"no worker profile", settings.WorkerProfileEdit{From: "lead", Purpose: "試作", Profile: "coder"}, "", i18n.Tf("error.edit_no_worker", "試作", "lead")},
		{"add member twice", settings.AddMember("lead", "lead", "coder"), "teams/demo/team.yaml", i18n.Tf("error.edit_member_twice", "lead")},
		{"add member needs a role", settings.AddMember("ops", "", "coder"), "teams/demo/team.yaml", i18n.Tf("error.edit_member_required")},
		{"add member name outside the herdr pattern", settings.AddMember("Ops", "lead", "coder"), "teams/demo/team.yaml", i18n.Tf("error.name_pattern", "members")},
		{"numeric new member", settings.AddMember("1", "lead", "coder"), "teams/demo/team.yaml", i18n.Tf("error.name_pattern", "members")},
		{"numeric renamed member", settings.RenameMember("lead", "1"), "teams/demo/team.yaml", i18n.Tf("error.name_pattern", "members")},
		{"remove no member", settings.RemoveMember("nope"), "teams/demo/team.yaml", i18n.Tf("error.edit_no_member", "nope")},
		{"rename no member", settings.RenameMember("nope", "writer"), "teams/demo/team.yaml", i18n.Tf("error.edit_no_member", "nope")},
		{"rename to a member there", settings.RenameMember("lead", "spec"), "teams/demo/team.yaml", i18n.Tf("error.edit_member_twice", "spec")},
		{"move no worker", settings.MoveWorker("lead", "試作", "spec"), "teams/demo/team.yaml", i18n.Tf("error.edit_no_worker", "試作", "lead")},
		{"move to no member", settings.MoveWorker("lead", "実装", "nope"), "teams/demo/team.yaml", i18n.Tf("error.edit_no_member", "nope")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if path == "" {
				path = "team.yaml"
			}
			got, err := templateyaml.EditYAML([]byte(before), path, tc.op)
			if err == nil {
				t.Fatalf("EditYAML wrote %q, want an error", got)
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err, tc.want)
			}
			if string(got) != "" {
				t.Errorf("EditYAML returned %q with the error", got)
			}
		})
	}
}

// assertOnly finds the one region the op changed, by taking the longest common
// head and tail off the before and the after, and checks that the region is
// exactly the lines the case says leave and the lines it says come in. A line
// that moved, a comment that was lost or an extra rewrite fails.
func assertOnly(t *testing.T, before, after string, removed, added []string) {
	t.Helper()
	b := splitLines(before)
	a := splitLines(after)
	head := 0
	for head < len(b) && head < len(a) && b[head] == a[head] {
		head++
	}
	tail := 0
	for tail < len(b)-head && tail < len(a)-head && b[len(b)-1-tail] == a[len(a)-1-tail] {
		tail++
	}
	gotRemoved := b[head : len(b)-tail]
	gotAdded := a[head : len(a)-tail]
	if !slices.Equal(gotRemoved, removed) {
		t.Errorf("the lines that leave = %q, want %q", gotRemoved, removed)
	}
	if !slices.Equal(gotAdded, added) {
		t.Errorf("the lines that come in = %q, want %q", gotAdded, added)
	}
}

// assertRest takes the lines the case says leave and come in out of both sides
// and compares what is left, in order: a comment or a line that moved fails, and
// so does a change the case did not name. It is assertOnly for an op that
// changes more than one region.
func assertRest(t *testing.T, before, after string, removed, added []string) {
	t.Helper()
	b := removeLines(splitLines(before), removed)
	a := removeLines(splitLines(after), added)
	if !slices.Equal(b, a) {
		t.Errorf("the lines the op did not name:\n--- before ---\n%s\n--- after ---\n%s",
			strings.Join(b, "\n"), strings.Join(a, "\n"))
	}
}

func removeLines(lines, drop []string) []string {
	out := slices.Clone(lines)
	for _, one := range drop {
		for i, line := range out {
			if line == one {
				out = append(out[:i:i], out[i+1:]...)
				break
			}
		}
	}
	return out
}

func splitLines(text string) []string {
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// TestEditYAMLKeepsTheLinesOfAHandWrittenFile is the S1 golden: the file a
// person wrote (blank lines, a four-space indent, lined-up comments, CRLF, a
// `---`) is edited in its own form. Every line the op does not touch comes back
// byte for byte, the golden holds exactly the after, and the line ending does
// not change.
func TestEditYAMLKeepsTheLinesOfAHandWrittenFile(t *testing.T) {
	before := editGolden(t, "before_hand.yaml")
	if !strings.Contains(before, "\r\n") || !strings.Contains(before, "---\r\n") {
		t.Fatalf("before_hand.yaml is not the CRLF form with a document start")
	}
	for _, tc := range handCases() {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templateyaml.EditYAML([]byte(before), "team.yaml", tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if *update {
				if err := os.WriteFile(filepath.Join("testdata", "edit", tc.golden), got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want := editGolden(t, tc.golden)
			if string(got) != want {
				t.Errorf("EditYAML changed more than the op:\n--- got ---\n%s\n--- want ---\n%s", got, want)
			}
			assertOnly(t, stripCR(before), stripCR(string(got)), tc.removed, tc.added)
			if strings.Contains(string(got), "\r\n") != strings.Contains(before, "\r\n") {
				t.Errorf("the line ending changed: %q", got)
			}
			if strings.Contains(strings.ReplaceAll(string(got), "\r\n", ""), "\n") {
				t.Errorf("a CRLF line ending became a lone LF: %q", got)
			}
		})
	}
}

// TestEditYAMLLeavesAHandWrittenFileInItsOwnForm: writing the value that is
// already there gives the file back byte for byte, CRLF and all, whatever shape
// a person wrote it in.
func TestEditYAMLLeavesAHandWrittenFileInItsOwnForm(t *testing.T) {
	before := editGolden(t, "before_hand.yaml")
	got, err := templateyaml.EditYAML([]byte(before), "team.yaml", settings.DescriptionEdit{Text: "いまの説明"})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != before {
		t.Errorf("writing the same description rewrote the file:\n--- got ---\n%s", got)
	}
}

// stripCR is the golden text without its CR, so a changed-line assertion reads
// the same whether the file is CRLF or LF.
func stripCR(text string) string { return strings.ReplaceAll(text, "\r\n", "\n") }

// TestEditYAMLRefusesAShapeItCannotRewrite: a value written as a block scalar,
// or a `<<:` merge that gives a mapping keys it does not write, is refused
// rather than rewritten whole.
func TestEditYAMLRefusesAShapeItCannotRewrite(t *testing.T) {
	cases := []struct {
		name   string
		before string
		op     settings.TemplateEdit
		label  string
	}{
		{
			name:   "a block description",
			before: "version: 1\ndescription: |\n  いまの説明\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n",
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			label:  "description",
		},
		{
			name:   "a block role",
			before: "version: 1\ndescription: m\nmembers:\n  - name: lead\n    role: |\n      lead\n    profile: planner\n",
			op:     settings.MemberRoleEdit{Member: "lead", Role: "spec"},
			label:  "role",
		},
		{
			name:   "a merge key",
			before: "base: &b\n  role: lead\nversion: 1\ndescription: m\nmembers:\n  - <<: *b\n    name: lead\n    profile: planner\n",
			op:     settings.MemberRoleEdit{Member: "lead", Role: "spec"},
			label:  "members",
		},
		{
			name:   "an anchored value",
			before: "version: 1\ndescription: &m いまの説明\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n",
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			label:  "description",
		},
		{
			name:   "an alias elsewhere",
			before: "version: 1\ndescription: m\nanchor: &a x\nother: *a\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n",
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			label:  "other",
		},
		{
			name:   "a value with a line break",
			before: "version: 1\ndescription: m\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n",
			op:     settings.DescriptionEdit{Text: "one\ntwo"},
			label:  "description",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templateyaml.EditYAML([]byte(tc.before), "team.yaml", tc.op)
			if err == nil {
				t.Fatalf("EditYAML wrote %q, want an error", got)
			}
			if want := i18n.Tf("error.edit_shape", "team.yaml", tc.label); err.Error() != want {
				t.Errorf("error = %q, want %q", err, want)
			}
		})
	}
}

// TestEditYAMLRemovesAnItemsCommentWhateverTheLineEnding is R1: the comment
// above an item goes with it. yaml.v3 does not attach that comment in a CRLF
// file, so the line is read off the text; the LF and the CRLF file come out the
// same except for the line ending.
func TestEditYAMLRemovesAnItemsCommentWhateverTheLineEnding(t *testing.T) {
	lf := "version: 1\ndescription: m\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n  - name: spec\n    role: spec\n    profile: reviewer\n" +
		"turns:\n  - human -> lead\n  # このターンは残す\n  - lead -> spec\n  - lead -> human\n"
	want := strings.Replace(lf, "  # このターンは残す\n  - lead -> spec\n", "", 1)
	cases := []struct {
		name   string
		before string
		want   string
	}{
		{"LF", lf, want},
		{"CRLF", strings.ReplaceAll(lf, "\n", "\r\n"), strings.ReplaceAll(want, "\n", "\r\n")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templateyaml.EditYAML([]byte(tc.before), "team.yaml", settings.RemoveEdgeEdit{From: memberID("lead"), To: memberID("spec")})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("EditYAML = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestEditShapeNamesAYAMLKey is R2: the refusal names the yaml key the shape
// sits under, so the sentence reads in every language (an English refusal holds
// no Japanese word where the key goes).
func TestEditShapeNamesAYAMLKey(t *testing.T) {
	lang := i18n.HandedLanguage()
	defer func() {
		if err := i18n.Use(lang); err != nil {
			t.Errorf("cannot put the language back: %v", err)
		}
	}()
	if err := i18n.Use("en"); err != nil {
		t.Fatal(err)
	}
	before := "base: &b\n  role: lead\nversion: 1\ndescription: m\nmembers:\n  - <<: *b\n    name: lead\n    profile: planner\n"
	got, err := templateyaml.EditYAML([]byte(before), "team.yaml", settings.MemberRoleEdit{Member: "lead", Role: "spec"})
	if err == nil {
		t.Fatalf("EditYAML wrote %q, want an error", got)
	}
	if !strings.Contains(err.Error(), "members") {
		t.Errorf("error = %q, want it to name the key members", err)
	}
	for _, r := range err.Error() {
		if r > 0x2e80 {
			t.Errorf("error = %q holds a word that is not the key", err)
			break
		}
	}
}

// TestEditYAMLAddsAKeyTheFileDoesNotHave: a file without description:, turns: or a
// member's role: gets the key on the line it belongs on, and the rest of the
// file keeps its lines.
func TestEditYAMLAddsAKeyTheFileDoesNotHave(t *testing.T) {
	members := "members:\n  - name: lead\n    role: lead\n    profile: planner\n"
	cases := []struct {
		name   string
		before string
		op     settings.TemplateEdit
		want   string
	}{
		{
			name:   "description after version",
			before: "version: 1\n" + members,
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			want:   "version: 1\ndescription: あたらしい説明\n" + members,
		},
		{
			name:   "description at the head",
			before: members,
			op:     settings.DescriptionEdit{Text: "あたらしい説明"},
			want:   "description: あたらしい説明\n" + members,
		},
		{
			name:   "turns at the end",
			before: "version: 1\n" + members,
			op:     settings.AddEdgeEdit{From: memberID("lead"), To: humanID()},
			want:   "version: 1\n" + members + "turns:\n  - lead -> human\n",
		},
		{
			name:   "workers at the end",
			before: "version: 1\n" + members,
			op:     settings.AddWorkerEdit{From: "lead", Purpose: "試作", Profile: "planner"},
			want:   "version: 1\n" + members + "workers:\n  - from: lead\n    purpose: 試作\n    profile: planner\n",
		},
		{
			name:   "a member's role",
			before: "version: 1\ndescription: m\nmembers:\n  - name: lead\n    profile: planner\n",
			op:     settings.MemberRoleEdit{Member: "lead", Role: "lead"},
			want:   "version: 1\ndescription: m\nmembers:\n  - name: lead\n    profile: planner\n    role: lead\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templateyaml.EditYAML([]byte(tc.before), "team.yaml", tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("EditYAML = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestEditYAMLChangesOneWorkersPurposeOnly: WorkerPurpose changes exactly the
// purpose: line of the one worker the (from, old) pair names, and every other
// byte of a file with several workers comes back as it was (C3). A pair the file
// does not hold is refused rather than written.
func TestEditYAMLChangesOneWorkersPurposeOnly(t *testing.T) {
	before := "version: 1\ndescription: m\nmembers:\n" +
		"  - name: lead\n    role: lead\n    profile: planner\n" +
		"  - name: spec\n    role: spec\n    profile: reviewer\n" +
		"workers:\n" +
		"  - from: lead\n    purpose: 実装\n    profile: coder\n" +
		"  - from: lead\n    purpose: 調査\n    profile: reader\n" +
		"  - from: spec\n    purpose: 試作\n    profile: planner\n" +
		"turns:\n" +
		"  - human -> lead\n  - lead -> spec\n  - spec -> human\n  - lead -> human\n"

	got, err := templateyaml.EditYAML([]byte(before), "team.yaml", settings.WorkerPurposeEdit{From: "lead", Purpose: "実装", NewPurpose: "実装する"})
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(before, "    purpose: 実装\n", "    purpose: 実装する\n", 1)
	if string(got) != want {
		t.Errorf("EditYAML changed more than the one purpose:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	assertOnly(t, before, string(got), []string{"    purpose: 実装"}, []string{"    purpose: 実装する"})

	for _, tc := range []struct {
		name string
		op   settings.TemplateEdit
		want string
	}{
		{"no such worker", settings.WorkerPurposeEdit{From: "lead", Purpose: "ない", NewPurpose: "x"}, i18n.Tf("error.edit_no_worker", "ない", "lead")},
		{"no such member", settings.WorkerPurposeEdit{From: "nope", Purpose: "実装", NewPurpose: "x"}, i18n.Tf("error.edit_no_worker", "実装", "nope")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := templateyaml.EditYAML([]byte(before), "team.yaml", tc.op)
			if err == nil {
				t.Fatalf("EditYAML wrote %q, want an error", out)
			}
			if err.Error() != tc.want {
				t.Errorf("error = %q, want %q", err, tc.want)
			}
		})
	}
}

// TestEditYAMLKeepsTheShapeTheFileWroteASequenceIn: a flow worker stays a flow
// worker when one is added, and a turns: written on one line (a lone scalar or
// a flow sequence) is written as a block when it is added to, and stays a flow
// sequence when one is taken out of it.
func TestEditYAMLKeepsTheShapeTheFileWroteASequenceIn(t *testing.T) {
	head := "version: 1\ndescription: m\nmembers:\n  - name: lead\n    role: lead\n    profile: planner\n  - name: spec\n    role: spec\n    profile: reviewer\n"
	cases := []struct {
		name   string
		before string
		op     settings.TemplateEdit
		want   string
	}{
		{
			name:   "a flow worker stays flow",
			before: head + "workers:\n  - {from: lead, purpose: 実装, profile: coder}\n",
			op:     settings.AddWorkerEdit{From: "spec", Purpose: "試作", Profile: "planner"},
			want:   head + "workers:\n  - {from: lead, purpose: 実装, profile: coder}\n  - {from: spec, purpose: 試作, profile: planner}\n",
		},
		{
			name:   "a scalar turns is written as a block",
			before: head + "turns: human -> lead\n",
			op:     settings.AddEdgeEdit{From: memberID("lead"), To: humanID()},
			want:   head + "turns:\n  - human -> lead\n  - lead -> human\n",
		},
		{
			name:   "a flow turns is written as a block",
			before: head + "turns: [human -> lead]\n",
			op:     settings.AddEdgeEdit{From: memberID("lead"), To: humanID()},
			want:   head + "turns:\n  - human -> lead\n  - lead -> human\n",
		},
		{
			name:   "a flow turns keeps flow when one leaves",
			before: head + "turns: [human -> lead, lead -> human]\n",
			op:     settings.RemoveEdgeEdit{From: memberID("lead"), To: humanID()},
			want:   head + "turns: [human -> lead]\n",
		},
		{
			name:   "the last turn leaves the key empty",
			before: head + "turns:\n  - human -> lead\n",
			op:     settings.RemoveEdgeEdit{From: humanID(), To: memberID("lead")},
			want:   head + "turns: []\n",
		},
		{
			name:   "the last worker leaves the key empty",
			before: head + "workers:\n  - from: lead\n    purpose: 実装\n    profile: coder\n",
			op:     settings.RemoveWorkerEdit{From: "lead", Purpose: "実装"},
			want:   head + "workers: []\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := templateyaml.EditYAML([]byte(tc.before), "team.yaml", tc.op)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("EditYAML = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestEditYAMLRefusesAWorkerMoveThatWouldDuplicate: moving a worker to a member
// that already hires one for the same purpose is refused, the way adding the
// same pair twice is (I12c).
func TestEditYAMLRefusesAWorkerMoveThatWouldDuplicate(t *testing.T) {
	const before = `version: 1
members:
  - name: lead
    role: lead
    profile: coder
  - name: spec
    role: spec
    profile: coder
turns:
  - human -> lead
  - lead -> human
  - human -> spec
  - spec -> human
workers:
  - from: lead
    purpose: 実装
    profile: coder
  - from: spec
    purpose: 実装
    profile: coder
`
	got, err := templateyaml.EditYAML([]byte(before), "teams/demo/team.yaml", settings.MoveWorker("lead", "実装", "spec"))
	if err == nil {
		t.Fatalf("EditYAML wrote %q, want an error", got)
	}
	if want := i18n.Tf("error.edit_worker_twice", "実装", "spec"); err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	if string(got) != "" {
		t.Errorf("EditYAML returned %q with the error", got)
	}
}
