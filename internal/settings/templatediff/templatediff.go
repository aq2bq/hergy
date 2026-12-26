// Package templatediff compares team templates and the member prompts they build.
package templatediff

import (
	"maps"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/document"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/source"
)

// Part is one part of a member's prompt a change can move. The set is what the
// model says a template change moves (I13, I16): the parties a member hands
// the turn to, the workers it may hire, the roster, the role document, the
// agreements, and, from the profile the member names, how it is started and the
// environment its pane is made with.
type Part int

const (
	// Turns is who a member hands the turn to (I13).
	Turns Part = iota
	// Workers is what a member may hire (I12c).
	Workers
	// Roster is the list of members and their roles, which every member reads
	// and which moves when a role moves.
	Roster
	// RoleDocument is the role document a member reads; a role change reads a
	// different one.
	RoleDocument
	// Agreements is the team template's own agreement a member reads. The agreement
	// every team template used to share is not read any more (d-31ad).
	Agreements
	// Launch is how a member's agent is started: its profile's kind and args.
	Launch
	// Env is the environment a member's pane is made with: its profile's env,
	// which reaches a pane only when the pane is made.
	Env
)

// Named is one thing a part names: a party a member hands the turn to, or a
// worker it may hire. Role is the role of a member party, and "" for the human;
// a worker is named by its purpose, so its Role is "" too.
type Named struct {
	Name string
	Role string
}

// PartChange is one part of one member's prompt that moves: what left and what
// came in, in the order the prompt names them, and, for a worker, the purposes
// whose profile moved (the worker itself stayed, so it is neither removed nor
// added).
type PartChange struct {
	Part    Part
	Removed []Named
	Added   []Named
	Changed []Named
}

// Change is one member whose prompt a template change moves, and the
// template it belongs to: a change to one template's team.yaml is only that
// template's team templates' to take up (I16).
type Change struct {
	Member   string
	Template string
	Parts    []PartChange
}

// View is one read state of a template, as the effects are read from it: the
// template itself, the profiles its members name, and the facts a prompt is
// built with (prompt.Run). Of compares two views of the same template, before
// and after an edit.
type View struct {
	Template     *templatefile.File
	Profiles     map[string]settings.Profile
	Run          prompt.Run
	ProfileRules settings.ProfileRules
}

// Of is what an edit does to the members' prompts: for each member whose prompt
// moves, which parts move and what left or came in (I13, I16).
//
// The parts are read from the prompts the member would be given, before and
// after (prompt.Member for the documents, prompt.TurnsOf and prompt.RosterOf, and the graph for workers), and the launch and env parts come from the
// profile the member names. When the two prompts read the same text, the parts
// that live in that text (the turns, the workers, the roster) are left out: a
// template that writes no %{turns} does not move the text when a turn moves,
// so a screen should say nothing (C4). A member that reads the same on both
// sides has no Change.
func Of(before, after View) []Change {
	teamTemplate := before.Run.Instance
	if teamTemplate.String() == "" {
		teamTemplate = domainname.TemplateNames(before.Template.Name)
	}
	before.Run.Instance = teamTemplate
	after.Run.Instance = teamTemplate

	rosterMoves := !slices.Equal(prompt.RosterOf(before.Template, teamTemplate, before.Run), prompt.RosterOf(after.Template, teamTemplate, after.Run))

	var changes []Change
	for i := range before.Template.Graph.Members {
		bm := before.Template.Graph.Members[i]
		am, ok := after.Template.Graph.Member(bm.Name.String())
		if !ok {
			// A member added or taken away is not this round's edit (W7); the
			// roster part still says the roster moved.
			continue
		}
		bb, bErr := prompt.Member(before.Template, &bm, before.Run)
		ab, aErr := prompt.Member(after.Template, &am, after.Run)
		var parts []PartChange
		parts = append(parts, documentParts(before, after, bb, bErr, ab, aErr, bm, am)...)
		if p := diffTurns(prompt.TurnsOf(before.Template, bm.Name.String(), teamTemplate), prompt.TurnsOf(after.Template, am.Name.String(), teamTemplate), teamTemplate); p != nil {
			parts = append(parts, *p)
		}
		if p := diffWorkers(before.Template.Graph.WorkersFor(bm.Name.String()), after.Template.Graph.WorkersFor(am.Name.String())); p != nil {
			parts = append(parts, *p)
		}
		if rosterMoves {
			parts = append(parts, PartChange{Part: Roster})
		}
		parts = append(parts, profileParts(before, after, bm, am)...)
		if bErr == nil && aErr == nil && bb.Text == ab.Text {
			parts = promptPartsOnly(parts)
		}
		if len(parts) > 0 {
			changes = append(changes, Change{Member: bm.Name.String(), Template: before.Template.Name.String(), Parts: parts})
		}
	}
	return changes
}

// promptPartsOnly is the parts that stay when the two prompts read the same
// text: the ones that do not live in the text. The parts that do live in it —
// the turns, the workers, the roster, the role document and the agreements —
// are left out, because a change they carry reaches no member of this team template
// (spec/42 N1: a document written back with the same values reads the same, so
// a team template is not told to take it up). A launch or an env reaches a pane, not the
// sentences, so it is reported either way.
func promptPartsOnly(parts []PartChange) []PartChange {
	out := parts[:0:0]
	for _, part := range parts {
		switch part.Part {
		case Turns, Workers, Roster, RoleDocument, Agreements:
		default:
			out = append(out, part)
		}
	}
	return out
}

// documentParts is the role document and the agreements a member's prompt reads,
// from prompt.Member's build of that prompt. The documents are compared by the
// text each side reads, not by their paths alone: a screen that edits one rule
// of a document writes the same path, and the member's prompt moves all the same
// (段 4). A prompt that does not build (a document is missing) still compares the
// role, so a role change is not lost.
func documentParts(before, after View, bb *prompt.Built, bErr error, ab *prompt.Built, aErr error, bm, am settings.MemberNode) []PartChange {
	var parts []PartChange
	if bErr == nil && aErr == nil {
		if bb.HasRole != ab.HasRole || bb.Role != ab.Role || !sameDocText(before.Run.Reader, bb.Role, after.Run.Reader, ab.Role) {
			parts = append(parts, PartChange{Part: RoleDocument})
		}
		if !sameDocs(bb.Read, ab.Read) || !sameDocListText(before.Run.Reader, bb.Read, after.Run.Reader, ab.Read) {
			parts = append(parts, PartChange{Part: Agreements})
		}
		return parts
	}
	if bm.Role != am.Role {
		parts = append(parts, PartChange{Part: RoleDocument})
	}
	return parts
}

// sameDocText is whether two reads of one document carry the same text. A view
// with no reader is not compared: the paths stand for the reading, as they did
// before the texts were read.
func sameDocText(before source.Reader, bDoc document.Doc, after source.Reader, aDoc document.Doc) bool {
	if before == nil || after == nil {
		return true
	}
	return docText(before, bDoc) == docText(after, aDoc)
}

// sameDocListText is whether two lists of documents carry the same texts, in the
// same order.
func sameDocListText(before source.Reader, bDocs []document.Doc, after source.Reader, aDocs []document.Doc) bool {
	if before == nil || after == nil || len(bDocs) != len(aDocs) {
		return len(bDocs) == len(aDocs)
	}
	for i := range bDocs {
		if !sameDocText(before, bDocs[i], after, aDocs[i]) {
			return false
		}
	}
	return true
}

// docText is one document's text, or nothing when it cannot be read.
func docText(reader source.Reader, doc document.Doc) string {
	if doc.Path == "" {
		return ""
	}
	text, err := reader.Read(doc)
	if err != nil {
		return ""
	}
	return text
}

// sameDocs is whether two prompt builds read the same documents, in the same
// order.
func sameDocs(before, after []document.Doc) bool { return slices.Equal(before, after) }

// profileParts is the parts that come from the profile a member names: how it is
// started (kind and args) and the environment its pane is made with. A profile
// that is not there on both sides is not compared.
func profileParts(before, after View, bm, am settings.MemberNode) []PartChange {
	bp, bok := before.Profiles[bm.Profile]
	ap, aok := after.Profiles[am.Profile]
	if !bok || !aok {
		return nil
	}
	beforeArgs, beforeEnv := bp.Args, bp.Env
	afterArgs, afterEnv := ap.Args, ap.Env
	settingsChanged := bp.ModelSettings != ap.ModelSettings
	if before.ProfileRules != nil && after.ProfileRules != nil {
		bargs, benv, berr := before.ProfileRules.Expand(bp.Kind, bp.ModelSettings, bp.Args, bp.Env)
		aargs, aenv, aerr := after.ProfileRules.Expand(ap.Kind, ap.ModelSettings, ap.Args, ap.Env)
		if berr == nil && aerr == nil {
			beforeArgs, beforeEnv = bargs, benv
			afterArgs, afterEnv = aargs, aenv
			settingsChanged = false
		}
	}
	var parts []PartChange
	if bp.Kind != ap.Kind || settingsChanged || !slices.Equal(beforeArgs, afterArgs) {
		parts = append(parts, PartChange{Part: Launch})
	}
	if !maps.Equal(beforeEnv, afterEnv) {
		parts = append(parts, PartChange{Part: Env})
	}
	return parts
}

// diffTurns is the parties a member hands the turn to that left or came in,
// named as a member reads them (the short member name, not the agent name). A
// turn is its party: a role that moved under the same party is not a turn change
// (the roster part carries that), so the party's role is only read for the line.
func diffTurns(before, after []prompt.TurnPart, teamTemplate domainname.Naming) *PartChange {
	removed := turnsOnly(before, after, teamTemplate)
	added := turnsOnly(after, before, teamTemplate)
	if len(removed) == 0 && len(added) == 0 {
		return nil
	}
	return &PartChange{Part: Turns, Removed: removed, Added: added}
}

func turnsOnly(from, other []prompt.TurnPart, teamTemplate domainname.Naming) []Named {
	var out []Named
	for _, turn := range from {
		if hasTurnParty(other, turn.Name) {
			continue
		}
		out = append(out, Named{Name: teamTemplate.Short(turn.Name), Role: turn.Role})
	}
	return out
}

// hasTurnParty is whether a party is one of the turns. The human's party is the
// empty name.
func hasTurnParty(list []prompt.TurnPart, name string) bool {
	for _, turn := range list {
		if turn.Name == name {
			return true
		}
	}
	return false
}

// diffWorkers is the workers a member may hire that left or came in, named by
// purpose, and the purposes whose profile moved (the worker itself stayed).
func diffWorkers(before, after []settings.WorkerSlot) *PartChange {
	removed := workersGone(before, after)
	added := workersGone(after, before)
	var changed []Named
	for _, worker := range before {
		next, ok := workerByPurpose(after, worker.Purpose.String())
		if ok && next.Profile != worker.Profile {
			changed = append(changed, Named{Name: worker.Purpose.String()})
		}
	}
	if len(removed) == 0 && len(added) == 0 && len(changed) == 0 {
		return nil
	}
	return &PartChange{Part: Workers, Removed: removed, Added: added, Changed: changed}
}

func workersGone(from, other []settings.WorkerSlot) []Named {
	var out []Named
	for _, worker := range from {
		if _, ok := workerByPurpose(other, worker.Purpose.String()); !ok {
			out = append(out, Named{Name: worker.Purpose.String()})
		}
	}
	return out
}

// workerByPurpose is the worker a member hires for one purpose. A worker's
// identity is the member that hires it and the purpose (I12c), so the purpose is
// what one member's list is keyed by.
func workerByPurpose(list []settings.WorkerSlot, purpose string) (settings.WorkerSlot, bool) {
	for _, worker := range list {
		if worker.Purpose.String() == purpose {
			return worker, true
		}
	}
	return settings.WorkerSlot{}, false
}
