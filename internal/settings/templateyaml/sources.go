package templateyaml

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/source"
	"go.yaml.in/yaml/v3"
)

// FieldError is a reading error that knows which field of team.yaml it is about:
// the key a screen puts the sentence beside, as a person editing the file reads
// it ("description", "members[1].profile", a turns: line). The error's own sentence
// is what a person reads; the field is for placing it (C2).
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

// field wraps err with the field it is about.
func field(key string, err error) error {
	if err == nil {
		return nil
	}
	return &FieldError{Field: key, Err: err}
}

// Field is the team.yaml field an error is about, or "" when the error is about
// the file as a whole (an unreadable file, a broken read).
func Field(err error) string {
	if fe, ok := errors.AsType[*FieldError](err); ok {
		return fe.Field
	}
	return ""
}

// teamPlaceholder is a leftover from the form where a member name had to carry
// the team template name itself. The team template name is now added automatically, so a member
// name that still contains it is refused.
const teamPlaceholder = "%{team}"

// Input is everything Read needs. The reader decides what a path is: the
// template is read from the filesystem, and a screen may read an edit that is
// not written yet.
type Input struct {
	YAML         string
	Name         string // the template name: the teams/<name>/ directory
	Layer        string
	TeamYAMLPath string
	TeamDir      string
	Base         domainplace.Project // the project root, for cwd values
	Reader       source.Reader
}

type stringList []string

func (s *stringList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		var one string
		if err := value.Decode(&one); err != nil {
			return err
		}
		*s = []string{one}
		return nil
	}
	var many []string
	if err := value.Decode(&many); err != nil {
		return err
	}
	*s = many
	return nil
}

// The may_spawn key is kept as a raw node, because yaml.v3 does not call a
// custom unmarshaler for `may_spawn:` (null); the node tells "absent" apart from
// "null", which is what the sentence that says it is gone needs (段 5). Unknown
// keys inside it are checked by hand, since KnownFields does not descend into a
// yaml.Node.
//
// docs: and roles: are gone (段 4). They are still read, only so that a file
// which writes one is stopped with the sentence that says where the documents
// went, rather than with an unknown-key complaint. mission: is the same: the
// team template's one line is description: now (d-5f55), and a file that still writes
// the old key is stopped with the sentence that says so.
type rawTemplate struct {
	Version     *int        `yaml:"version"`
	Description *string     `yaml:"description"`
	Mission     *string     `yaml:"mission"`
	Team        string      `yaml:"team"`
	Cwd         string      `yaml:"cwd"`
	Prompt      *string     `yaml:"prompt"`
	Docs        *stringList `yaml:"docs"`
	Roles       *stringList `yaml:"roles"`
	Members     []rawMember `yaml:"members"`
	Workers     []rawWorker `yaml:"workers"`
	Turns       *stringList `yaml:"turns"`
	Ledger      *stringList `yaml:"ledger"`
}

// rawWorker is one worker a member may hire: who hires it, what it is for, and
// the profile it runs (I12c, 段 5).
type rawWorker struct {
	From    string `yaml:"from"`
	Purpose string `yaml:"purpose"`
	Profile string `yaml:"profile"`
}

// rawMember is one member of team.yaml. kind, args and env are not a member's
// to write: they belong to the profile the member names (I7). They are still
// read, only so that a file which writes one is stopped with the sentence that
// says where it goes, rather than with an unknown-key complaint. may_spawn is
// the same: the workers moved to the top level (段 5).
type rawMember struct {
	Name     string         `yaml:"name"`
	Role     string         `yaml:"role"`
	Profile  string         `yaml:"profile"`
	Kind     string         `yaml:"kind"`
	Args     []any          `yaml:"args"`
	Env      map[string]any `yaml:"env"`
	Cwd      string         `yaml:"cwd"`
	Prompt   *string        `yaml:"prompt"`
	MaySpawn yaml.Node      `yaml:"may_spawn"`
}

// Read reads one team template: the members (the frames), the workers each
// member may hire, and the team template's own agreement. It builds the graph, so the
// readers of a template share one graph (d-11f8). It does not build a prompt:
// that is a projection (prompt.Member), and this package does not import it.
// A template whose turns cannot hold comes back with a GraphError and with
// the template itself: a caller that reads the parts of a prompt a change
// moves may use it (監査 R11), and every other caller stops on the error.
func Read(in Input) (*templatefile.File, error) {
	version, err := profileyaml.ReadVersion(in.YAML, "team.yaml", in.TeamYAMLPath)
	if err != nil {
		return nil, err
	}
	var raw rawTemplate
	if err := profileyaml.StrictDecode(in.YAML, &raw); err != nil {
		return nil, fmt.Errorf("%s: %s", in.TeamYAMLPath, profileyaml.CleanError(err))
	}
	if raw.Team != "" && raw.Team != in.Name {
		return nil, field("team", i18n.Errorf("error.team_name_mismatch", in.TeamYAMLPath, raw.Team, in.Name))
	}
	if len(raw.Members) == 0 {
		return nil, field("members", i18n.Errorf("error.members_empty", in.TeamYAMLPath))
	}
	if raw.Docs != nil {
		return nil, field("docs", i18n.Errorf("error.docs_gone", in.Name))
	}
	if raw.Roles != nil {
		return nil, field("roles", i18n.Errorf("error.roles_gone"))
	}
	if raw.Mission != nil {
		return nil, field("mission", i18n.Errorf("error.mission_gone", in.TeamYAMLPath))
	}
	description, err := descriptionOf(raw.Description, in.TeamYAMLPath)
	if err != nil {
		return nil, err
	}
	agreement := templateAgreement(in)
	prompt, err := promptOf(raw.Prompt)
	if err != nil {
		return nil, err
	}
	members, err := parseMembers(raw, in)
	if err != nil {
		return nil, err
	}
	workers, err := parseWorkers(raw)
	if err != nil {
		return nil, err
	}
	turns, err := parseTurns(raw.Turns)
	if err != nil {
		return nil, err
	}
	ledger, err := parseLedger(raw.Ledger, members, workers)
	if err != nil {
		return nil, err
	}
	graph := settings.NewGraph(members, workers, turns)
	templateName, _ := domainname.ParseTemplateName(in.Name)
	teamPath, err := domainplace.NewProject(in.TeamYAMLPath)
	if err != nil {
		return nil, err
	}
	def := &templatefile.File{
		Template: settings.Template{
			Name: templateName, Description: description, Graph: graph, Prompt: prompt, Ledger: ledger,
		},
		Dir:          in.TeamDir,
		TeamYAML:     teamPath.Seen(),
		Layer:        in.Layer,
		Version:      version,
		Agreement:    agreement,
		HasAgreement: in.Reader.IsFile(agreement),
	}
	// A graph whose turns the template cannot hold stops every command that
	// reads it (I12a, I12b, d-edd4): no team template runs without a turn out of each
	// member and of the human, and a turn reaching the human. The template is
	// handed back with the error, because the parts of a prompt a change moves
	// are readable from a graph that cannot hold: a screen's card shows the line
	// a change would take away even when the change is what stops the template
	// (spec-team templates 1.4.4, 監査 R11). A caller that stops, stops on the error.
	if problems := graph.Check(); len(problems) > 0 {
		return def, &GraphError{Path: in.TeamYAMLPath, Problems: problems}
	}
	return def, nil
}

// templateAgreement is where a team template's own agreement sits: agreement.md in the
// template's own folder. It is not read here; the reader is asked whether it
// is there, and prompt.Member reads it when it builds a member's prompt.
func templateAgreement(in Input) document.Doc {
	return document.Doc{Layer: in.Layer, Path: filepath.Join(in.TeamDir, "agreement.md")}
}

// promptOf is the team template's own prompt template: the text it wrote, or "" when it
// wrote none (the default in the locales is used). An explicitly empty prompt is
// an error rather than a silent fallback, and so is a template that still writes
// the old %{spawn}: expanding it would only stop as an unknown part.
func promptOf(raw *string) (string, error) {
	if raw == nil {
		return "", nil
	}
	if problem := settings.TemplateProblem(*raw, ""); problem != nil {
		return "", field("prompt", i18n.Errorf(problem.Key, problem.Args...))
	}
	return *raw, nil
}

// descriptionOf is the description team.yaml writes: one line saying which case
// the team template is meant for (I15). It is required, so a file that writes none,
// writes an empty one, or writes one over more than one line is stopped here,
// with the file's path the way the other reading errors carry it. The ends are
// trimmed first, so a block scalar's trailing newline is not a second line.
func descriptionOf(raw *string, path string) (string, error) {
	if raw == nil {
		return "", field("description", i18n.Errorf("error.description_missing", path))
	}
	description, key := settings.ReadDescription(*raw)
	if key != "" {
		return "", field("description", i18n.Errorf(key, path))
	}
	return description, nil
}

// parseMembers builds the member frames, refusing the ways a member breaks. Each
// member writes its profile by name (I7); the profile's own fields are read by
// the caller from the profiles it passed in.
func parseMembers(raw rawTemplate, in Input) ([]settings.MemberNode, error) {
	members := make([]settings.MemberNode, 0, len(raw.Members))
	for i, rm := range raw.Members {
		label := fmt.Sprintf("members[%d]", i)
		// The team template name is added to every member name automatically, so a
		// literal %{team} is a leftover that would only make the agent name
		// carry the team template twice.
		if strings.Contains(rm.Name, teamPlaceholder) {
			return nil, field(label+".name", i18n.Errorf("error.name_team_placeholder", label))
		}
		// The workers moved to the top level (段 5): a member that still writes
		// them is stopped here, with the sentence that says where they went.
		if rm.MaySpawn.Kind != 0 {
			return nil, field(label, i18n.Errorf("error.may_spawn_gone"))
		}
		member, err := parseMember(rm, raw.Cwd, in, i)
		if err != nil {
			return nil, err
		}
		members = append(members, member)
	}
	seen := map[string]bool{}
	for i, member := range members {
		if seen[member.Name.String()] {
			return nil, field(fmt.Sprintf("members[%d].name", i), i18n.Errorf("error.duplicate_member", member.Name.String()))
		}
		seen[member.Name.String()] = true
	}
	return members, nil
}

// parseWorkers reads the top-level workers: into the worker nodes the graph
// makes the two edges of each from (I12c). Each one names the member that hires
// it, the purpose, and the profile the worker runs.
func parseWorkers(raw rawTemplate) ([]settings.WorkerSlot, error) {
	workers := make([]settings.WorkerSlot, 0, len(raw.Workers))
	seen := map[string]bool{}
	for i, rw := range raw.Workers {
		label := fmt.Sprintf("workers[%d]", i)
		if strings.TrimSpace(rw.From) == "" {
			return nil, field(label+".from", i18n.Errorf("error.workers_from_empty", label))
		}
		purpose, purposeErr := domainname.ParsePurpose(rw.Purpose)
		if purposeErr != nil {
			if problem, ok := errors.AsType[*domainname.Problem](purposeErr); ok && problem.Rule == domainname.EmptyPurpose {
				return nil, field(label, i18n.Errorf("error.workers_purpose_empty", label))
			}
			return nil, field(label, i18n.Errorf("error.workers_purpose_one", label, rw.Purpose))
		}
		if rw.Profile == "" {
			return nil, field(label, i18n.Errorf("error.workers_profile_empty", label))
		}
		// A profile profiles.yaml does not hold is not the reading's business
		// (spec-team templates 1.9): the file reads, a screen draws it so a person can
		// fix the name, and the check reports the name the template cannot
		// resolve.
		// A worker's identity is the member that hires it and the purpose
		// (I12c): two workers of the same pair are one node twice.
		key := rw.From + "\x00" + rw.Purpose
		if seen[key] {
			return nil, field(label, i18n.Errorf("error.workers_duplicate_purpose", label, rw.From, rw.Purpose))
		}
		seen[key] = true
		workers = append(workers, settings.WorkerSlot{From: rw.From, Purpose: purpose, Profile: rw.Profile})
	}
	return workers, nil
}

// parseTurns reads the turns: lines, each "- a -> b", into the edges of the
// graph. Both ends are read as d-11f8 writes them: the human, a member's name,
// or "<kind>:<name>" for another kind, which is read and stopped.
func parseTurns(entries *stringList) ([]settings.Edge, error) {
	if entries == nil {
		return nil, nil
	}
	turns := make([]settings.Edge, 0, len(*entries))
	for i, line := range *entries {
		// The label names the line as a person counts lines, so the sentence a
		// broken turns: line gets reads "turns: の 5 行目"/"line 5 in turns:"
		// rather than "turns[4]" (spec/33, 段 7). The field key a screen places
		// the sentence by counts from 0, whatever the language (N2).
		label := i18n.Tf("label.turns_line", i+1)
		from, to, err := parseTurn(line, label)
		if err != nil {
			return nil, field(fmt.Sprintf("turns[%d]", i), err)
		}
		turns = append(turns, settings.Edge{From: from, To: to})
	}
	return turns, nil
}

// parseTurn reads one turns: line into its two ends. It is written "a -> b", one
// arrow, with a name on each side.
func parseTurn(line, label string) (settings.NodeID, settings.NodeID, error) {
	before, after, found := strings.Cut(line, arrow)
	if !found {
		return settings.NodeID{}, settings.NodeID{}, i18n.Errorf("error.turns_not_an_edge", label, strings.TrimSpace(line))
	}
	if strings.Contains(after, arrow) {
		return settings.NodeID{}, settings.NodeID{}, i18n.Errorf("error.turns_not_an_edge", label, strings.TrimSpace(line))
	}
	fromName, toName := strings.TrimSpace(before), strings.TrimSpace(after)
	if fromName == "" || toName == "" {
		return settings.NodeID{}, settings.NodeID{}, i18n.Errorf("error.turns_empty_end", label, strings.TrimSpace(line))
	}
	from, err := parseTurnName(fromName)
	if err != nil {
		return settings.NodeID{}, settings.NodeID{}, err
	}
	to, err := parseTurnName(toName)
	if err != nil {
		return settings.NodeID{}, settings.NodeID{}, err
	}
	return from, to, nil
}

// arrow is what a turns: line writes between its two ends. A member's name
// carries no arrow, so one arrow is the whole of it.
const arrow = "->"

// parseTurnName reads one end of a turns: line. A name written as
// "<kind>:<name>" is read (so the shape of the file does not change when a kind
// is added, d-11f8) and stopped: no kind but the human and a member may stand in
// turns: yet. Any other name is a member's; a name the team template has no member for is
// kept, and Check reports it.
func parseTurnName(name string) (settings.NodeID, error) {
	if strings.Contains(name, ":") {
		return settings.NodeID{}, i18n.Errorf("error.turns_kind_prefix", name)
	}
	if human := (settings.Human{}).ID(); name == human.Name {
		return human, nil
	}
	return settings.NodeID{Kind: settings.KindMember, Name: name}, nil
}

// memberPrompt is the prompt the member writes over the team template's own: an
// explicitly empty one is an error, so a file that would silently fall back is
// stopped, and so is one that still writes the old %{spawn}. The prompt itself
// is the template prompt.Member expands.
func memberPrompt(rm rawMember, label string) (*string, error) {
	if rm.Prompt == nil {
		return nil, nil
	}
	if problem := settings.TemplateProblem(*rm.Prompt, label); problem != nil {
		return nil, i18n.Errorf(problem.Key, problem.Args...)
	}
	return rm.Prompt, nil
}

func parseMember(rm rawMember, teamCwd string, in Input, index int) (settings.MemberNode, error) {
	label := fmt.Sprintf("members[%d]", index)
	memberName, nameErr := domainname.ParseMemberName(rm.Name)
	if nameErr != nil {
		return settings.MemberNode{}, field(label+".name", i18n.Errorf("error.name_pattern", label))
	}
	if strings.TrimSpace(rm.Role) == "" {
		return settings.MemberNode{}, field(label+".role", i18n.Errorf("error.role_empty", label))
	}
	name, err := engineProfile(rm, label)
	if err != nil {
		return settings.MemberNode{}, err
	}
	cwd := rm.Cwd
	if cwd == "" {
		cwd = teamCwd
	}
	if cwd == "" {
		cwd = "."
	}
	if !filepath.IsAbs(cwd) {
		cwd = filepath.Join(in.Base.String(), cwd)
	}
	prompt, err := memberPrompt(rm, label)
	if err != nil {
		return settings.MemberNode{}, field(label+".prompt", err)
	}
	node := settings.MemberNode{Name: memberName, Role: rm.Role, Profile: name, Cwd: cwd}
	if prompt != nil {
		node.Prompt = *prompt
		node.HasPrompt = true
	}
	return node, nil
}

// engineProfile is the profile a member names. kind, args and env are the
// profile's (I7): a member that writes one of them is stopped here, with the
// sentence that says where they go, so the file is fixed before a team template boots
// from it.
func engineProfile(rm rawMember, label string) (string, error) {
	if key := inlineEngineKey(rm); key != "" {
		return "", field(label+"."+key, i18n.Errorf("error.member_writes_engine", rm.Name, key, key))
	}
	if rm.Profile == "" {
		return "", field(label+".profile", i18n.Errorf("error.member_needs_profile", rm.Name))
	}
	// The name stays as it is written, even when profiles.yaml does not hold it
	// (spec-team templates 1.9): a screen draws the template so the name can be fixed,
	// and the check reports it.
	return rm.Profile, nil
}

// inlineEngineKey is the first of kind, args and env a member writes itself, or
// "" when it writes none. Each of the three is refused the same way.
func inlineEngineKey(rm rawMember) string {
	switch {
	case rm.Kind != "":
		return "kind"
	case rm.Args != nil:
		return "args"
	case rm.Env != nil:
		return "env"
	}
	return ""
}
