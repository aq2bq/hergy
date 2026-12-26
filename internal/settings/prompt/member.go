package prompt

import (
	"path/filepath"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/prose"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/prompttext"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/source"
)

// Run is what a prompt needs beyond the template: the facts of this run, which
// are the team instance's at run time, not the template's.
type Run struct {
	// Instance is the team instance name at run time: --as, else the template name. It
	// prefixes every member's agent name.
	Instance domainname.Naming
	// Executable is the hergy binary, embedded in the hire command a member
	// reads; empty means "hergy".
	Executable string
	// Base is the project root, for cwd values and the embedded hire command.
	Base domainplace.Project
	// Lang is the language the prompt is written in: the launch record's when a
	// prompt is rebuilt to compare it with what was handed out (C9), and empty
	// for the language in use.
	Lang string
	// Reader reads the rule files the prompt names.
	Reader source.Reader
	// Sources is where the prompt gets the two documents that are not the
	// template's own folder: one member's role document, and the agreement
	// every team instance of the layer shares. internal/catalog answers it, so the layer
	// stays in one place (K1, I11).
	Sources Sources
	// Display is how a path is written in the sentences the prompt builds: a
	// member that misses a document reads a path the way a person writes it.
	// Empty means a path stands as it is.
	Display func(string) string
}

// language is the language this run's prompt is written in: the run's own when
// it carries one, and the one in use otherwise.
func (r Run) language() string {
	if r.Lang != "" {
		return r.Lang
	}
	return i18n.HandedLanguage()
}

// shown writes one path the way the environment writes it.
func (r Run) shown(path string) string {
	if r.Display == nil {
		return path
	}
	return r.Display(path)
}

// Sources is the one place a role document is looked up (K1). internal/catalog
// implements it; a prompt reads through it and never sees a layer.
type Sources interface {
	// Role is the role document for a role name, and whether a layer has one.
	Role(name string) (document.Doc, bool)
	// RoleMarkdown is a role document still left as Markdown, for the sentence
	// that says how to move it over. It is asked only when Role found none.
	LegacyRole(name string) (document.Doc, bool)
	// RolePlaces is every path a role document is looked for, in the one order a
	// name is looked up. It is what the sentence a missing role document gets
	// names, so a person sees the whole list.
	RolePlaces(name string) []string
}

// Where is what a prompt error is about: the team.yaml field a screen puts the
// sentence beside (C2, N2). The sentence a person reads is the error's own, and
// the key's form is check.Finding.Field's.
type Where int

const (
	// WhereFile is a rule file that is not the member's own: the team instance's own
	// agreement. The sentence names the file.
	WhereFile Where = iota
	// WhereRole is the member's role document: not there, still Markdown, or
	// unreadable.
	WhereRole
	// WhereTemplate is the template that drops a door (I4).
	WhereTemplate
	// WhereRules is the member's documents taken together: two of them hold one
	// rule id.
	WhereRules
)

// Error is a prompt error that knows what it is about, so check can put it
// beside the right field. Error and Unwrap pass the sentence and the cause
// through unchanged, so every reader of the error reads what it always said.
type Error struct {
	Where Where
	Err   error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// withWhere wraps err with what it is about.
func withWhere(what Where, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Where: what, Err: err}
}

// Built is one member's prompt and what it was built from.
type Built struct {
	Text string
	// Segments is the prompt cut into the pieces it was built from, in the
	// order they stand in Text: joining their texts gives Text exactly
	// (r-4cf9).
	Segments []prompttext.Segment
	// Role is the role document the prompt read, with HasRole saying whether
	// there was one.
	Role    document.Doc
	HasRole bool
	// Read is the documents the prompt read besides the role document, in the
	// order they appear: the agreement every team instance of the layer shares, then the
	// team instance's own.
	Read      []document.Doc
	Documents []document.ReadDocument
}

// Member builds the bootstrap prompt of one member of a template (this is the
// projection of refactor-design.md の 1a 節): the role document, the agreements,
// the roster, the contact guide and what it may hire, against the template the
// member, the team instance or the locales give. It reads the graph and the catalog and
// adds nothing to either.
//
// It also answers the prompt as segments with where each piece came from
// (r-4cf9): the template's own words (hergy's default, the team instance's prompt or the
// member's), the actor line, the role document, the team instance's rules, the roster,
// the turns, the workers and the contact guide. Joining the segments' texts
// gives Text exactly.
func Member(def *templatefile.File, node *settings.MemberNode, run Run) (*Built, error) {
	template, origin := node.SelectPromptTemplate(def.Prompt, string(MemberTemplate(run.Lang)))
	templateOrigin := prompttext.Origin{Kind: "hergy"}
	switch origin {
	case settings.MemberPromptTemplate:
		templateOrigin = prompttext.Origin{Kind: "member", Name: node.Name.String(), Path: run.shown(def.TeamYAML.String()), Place: promptPlace(def.Layer)}
	case settings.TeamPromptTemplate:
		templateOrigin = prompttext.Origin{Kind: "team", Name: run.Instance.String(), Path: run.shown(def.TeamYAML.String()), Place: promptPlace(def.Layer)}
	case settings.DefaultPromptTemplate:
	}
	if err := checkTemplate(run, def, node, template, origin); err != nil {
		return nil, err
	}

	var buildErr error
	var roleDoc *document.Doc
	var read []document.Doc
	var documents []document.ReadDocument

	readDoc := func(doc document.Doc, what Where) (string, bool) {
		text, err := run.Reader.Read(doc)
		if err != nil {
			if buildErr == nil {
				buildErr = withWhere(what, err)
			}
			return "", false
		}
		documents = append(documents, document.ReadDocument{Doc: doc, Text: text})
		return text, true
	}

	memberName := run.Instance.Member(node.Name)
	teamOrigin := prompttext.Origin{Kind: "team", Name: run.Instance.String(), Path: run.shown(def.TeamYAML.String()), Place: promptPlace(def.Layer)}
	simple := map[string]i18n.AgentText{
		"team": i18n.AgentText(run.Instance.String()),
		"role": i18n.AgentText(node.Role),
		"name": i18n.AgentText(memberName),
	}
	parts := map[string]func() []agentPart{
		"actor": func() []agentPart {
			// The name hergy writes into the pane's env as GY_ACTOR; the member's
			// agent name, which follows --as.
			return oneSegment("actor", i18n.Textf(run.Lang, "prompt.actor", memberName), prompttext.Origin{Kind: "hergy"})
		},
		"role_doc": func() []agentPart {
			if buildErr != nil {
				return nil
			}
			doc, err := memberRole(node, run)
			if err != nil {
				buildErr = withWhere(WhereRole, err)
				return nil
			}
			found := doc
			roleDoc = &found
			text, ok := readDoc(doc, WhereRole)
			if !ok {
				return nil
			}
			return []agentPart{{
				kind: "role_doc", text: i18n.AgentText(text),
				origin: prompttext.Origin{Kind: "role", Name: node.Role, Path: run.shown(doc.Path), Place: promptPlace(doc.Layer)},
			}}
		},
		"docs": func() []agentPart {
			if buildErr != nil {
				return nil
			}
			docs := documentsOf(def, run)
			read = append(read, docs...)
			out := make([]agentPart, 0, len(docs))
			for i, doc := range docs {
				text, ok := readDoc(doc, WhereFile)
				if !ok {
					continue
				}
				prefix := "\n"
				if i > 0 {
					prefix = "\n\n"
				}
				if i == len(docs)-1 {
					text += "\n"
				}
				out = append(out, agentPart{
					kind: "team_rules", text: i18n.AgentText(prefix + text),
					origin: prompttext.Origin{Kind: "team_rules", Name: def.Name.String(), Path: run.shown(doc.Path), Place: promptPlace(doc.Layer)},
				})
			}
			return out
		},
		"roster": func() []agentPart {
			return oneSegment("roster", Roster(run.Lang, RosterOf(def, run.Instance, run), memberName), teamOrigin)
		},
		"contact": func() []agentPart {
			return oneSegment("contact", ContactMember(run.Lang), prompttext.Origin{Kind: "hergy"})
		},
		"turns": func() []agentPart {
			return oneSegment("turns", TurnsNote(run.Lang, TurnsOf(def, node.Name.String(), run.Instance)), teamOrigin)
		},
		"workers": func() []agentPart {
			workers := def.Graph.WorkersFor(node.Name.String())
			if len(workers) == 0 {
				return nil
			}
			// The worker reports back to this member: the note names the Rex
			// name, the same name the worker's own prompt names, so it follows
			// --as (the hire command takes the short name).
			return oneSegment("workers", WorkersNote(run.Lang, memberName, workers, hireCommand(run, node.Name.String())), teamOrigin)
		},
	}
	text, segments, err := expandSegments(i18n.AgentText(template), templateOrigin, simple, parts)
	if err != nil {
		return nil, err
	}
	if buildErr != nil {
		return nil, buildErr
	}
	built := &Built{Text: text, Segments: segments, Read: read, Documents: documents}
	if roleDoc != nil {
		built.Role = *roleDoc
		built.HasRole = true
	}
	return built, nil
}

// oneSegment is one piece with text, or none when the piece is empty.
func oneSegment(kind string, text i18n.AgentText, origin prompttext.Origin) []agentPart {
	if text == "" {
		return nil
	}
	return []agentPart{{kind: kind, text: text, origin: origin}}
}

// promptPlace is a document's layer in the words a screen uses for its place.
func promptPlace(layer string) string {
	switch layer {
	case source.LayerLocal, source.LayerGlobal:
		return domainplace.Selection(layer).API()
	}
	return ""
}

// RosterOf is the team instance's members as the roster shows them: the agent name each
// one answers to, and the role it reads. It is the roster the prompt and the
// figure are both made of.
func RosterOf(def *templatefile.File, teamInstance domainname.Naming, runs ...Run) []RosterEntry {
	out := make([]RosterEntry, len(def.Graph.Members))
	for i, member := range def.Graph.Members {
		title := member.Role
		if len(runs) > 0 && runs[0].Sources != nil && runs[0].Reader != nil {
			if doc, ok := runs[0].Sources.Role(member.Role); ok {
				if text, err := runs[0].Reader.Read(doc); err == nil {
					title = (prose.Document{Text: text}).Title(member.Role)
				}
			}
		}
		out[i] = RosterEntry{Name: teamInstance.Member(member.Name), Short: member.Name.String(), Title: title, Role: member.Role}
	}
	return out
}

// TurnsOf is who a member hands the turn to, from the graph's edges out of it
// (I13): the human, or another member with the role it reads. The order is the
// order turns: writes them. It is the projection a member's prompt and the
// "保存すると" line are both made from.
func TurnsOf(def *templatefile.File, member string, teamInstance domainname.Naming) []TurnPart {
	var out []TurnPart
	for _, to := range def.Graph.DefinedDestinations(member) {
		switch to.Kind {
		case settings.KindHuman:
			out = append(out, TurnPart{})
		case settings.KindMember:
			node, _ := def.Graph.Node(to)
			peer, ok := node.(settings.MemberNode)
			if ok {
				out = append(out, TurnPart{Name: teamInstance.Member(peer.Name), Role: peer.Role})
			}
		case settings.KindWorker:
			// Worker slots appear in the workers section of the prompt.
		}
	}
	return out
}

// hireCommand is embedded in a member's prompt. It names the exact team instance and
// project, so a hire works even when the member runs outside the project.
// --team carries the team instance name the member runs under (hire takes a team instance name,
// not a team template name), so the hire finds the running team instance even when
// --as named it, and the project's own template wins by the one way a name is
// looked up (段 3). The --from value is the hiring member's short name: the
// command line takes the short name, and hergy adds the team instance name to the Rex
// name itself.
func hireCommand(run Run, shortName string) i18n.AgentText {
	executable := run.Executable
	if executable == "" {
		executable = "hergy"
	}
	return i18n.Textf(run.Lang, "hire.command",
		shellQuote(executable), run.Instance, run.language(), shellQuote(run.Base.String()), shortName)
}

func shellQuote(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"'\\$&|;<>()*?[]#~") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

// checkTemplate stops a template that would drop the role document or the
// agreements from a member's prompt (d-0ccd): a member or a team instance that writes its
// own prompt still has to leave the two doors in (I4). The sentence names the
// team.yaml it read and, when the template is a member's own, the member, so a
// person knows which file to open (spec/32 D2).
func checkTemplate(run Run, def *templatefile.File, node *settings.MemberNode, template string, origin settings.PromptTemplateSource) error {
	old := document.Doc{Path: filepath.Join(filepath.Dir(def.TeamYAML.String()), "agreement.yaml")}
	if run.Reader.IsFile(old) {
		return i18n.Errorf("error.legacy_prose", run.shown(old.Path))
	}
	if run.Sources != nil {
		if old, ok := run.Sources.LegacyRole(node.Role); ok {
			return i18n.Errorf("error.legacy_prose", run.shown(old.Path))
		}
	}

	if part := settings.MissingPromptTemplatePart(template); part != "" {
		var where string
		switch origin {
		case settings.DefaultPromptTemplate:
			where = i18n.T("prompt.template_default")
		case settings.MemberPromptTemplate:
			where = i18n.Tf("prompt.template_member", node.Name.String())
		case settings.TeamPromptTemplate:
			where = i18n.T("prompt.template_team")
		}
		return withWhere(WhereTemplate, i18n.Errorf("error.prompt_missing_part", run.shown(def.TeamYAML.String()), where, part))
	}
	return nil
}

// documentsOf is what every member of a template reads besides its own role
// document: the team instance's own agreement (段 4). It may be missing, and a template
// that wrote none has none. The agreement every team instance of a layer used to share is
// not read any more (d-31ad).
func documentsOf(def *templatefile.File, _ Run) []document.Doc {
	if def.HasAgreement {
		return []document.Doc{def.Agreement}
	}
	return nil
}

// memberRole is one member's role document, from the catalog: the one way a name
// is looked up (K1). It is an error when there is none, and missingRole says
// which kind of missing it is.
func memberRole(node *settings.MemberNode, run Run) (document.Doc, error) {
	if run.Sources != nil {
		if doc, ok := run.Sources.Role(node.Role); ok {
			return doc, nil
		}
	}
	return document.Doc{}, missingRole(node, run)
}

// missingRole says which it is: a role document still left as Markdown, or none
// at all. A document that is nowhere names every place it was looked for, in the
// one order a name is looked up (K1), so a person moving the file over sees the
// whole list (spec/32 D2).
func missingRole(node *settings.MemberNode, run Run) error {
	if run.Sources != nil {
		if doc, ok := run.Sources.LegacyRole(node.Role); ok {
			return i18n.Errorf("error.role_markdown", node.Role, run.shown(doc.Path))
		}
	}
	places := []string{run.shown("roles/" + node.Role + ".md")}
	if run.Sources != nil {
		if found := run.Sources.RolePlaces(node.Role); len(found) > 0 {
			places = make([]string, len(found))
			for i, path := range found {
				places[i] = run.shown(path)
			}
		}
	}
	return i18n.Errorf("error.no_role_doc", node.Name.String(), node.Role, strings.Join(places, i18n.T("list.separator")))
}
