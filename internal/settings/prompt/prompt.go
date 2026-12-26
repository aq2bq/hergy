// Package prompt builds the bootstrap prompts. A template names its parts with
// %{...}; each part is built only when the template asks for it. A bare % stays
// as it is. The wording itself lives in the locale files.
package prompt

import (
	"fmt"
	"strings"

	"github.com/aq2bq/hergy/internal/settings/prompttext"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/i18n"
)

// MemberTemplate is the default bootstrap prompt for a team instance member, in one
// language; empty is the language in use.
func MemberTemplate(lang string) i18n.AgentText { return i18n.Text(lang, "prompt.member") }

// TurnMemberItem returns the pattern used for a member's bullet in the turns note.
func TurnMemberItem(lang string) i18n.AgentText { return i18n.Text(lang, "turns.member_item") }

// WorkerTemplate is the bootstrap prompt for a hired worker.
func WorkerTemplate() i18n.AgentText { return i18n.Handed("prompt.worker") }

// agentPart holds text in its audience's type until projecting a prompt segment.
type agentPart struct {
	kind   string
	text   i18n.AgentText
	origin prompttext.Origin
}

// expandSegments says where each piece came from. A
// placeholder in parts becomes one or more segments of its own; one in simple
// is written into the template's own text; the text between placeholders is a
// template segment. Joining every segment's Text in order gives the prompt
// character for character (r-4cf9).
func expandSegments(template i18n.AgentText, origin prompttext.Origin, simple map[string]i18n.AgentText, parts map[string]func() []agentPart) (string, []prompttext.Segment, error) {
	var literal strings.Builder
	var segments []prompttext.Segment
	flush := func() {
		if literal.Len() == 0 {
			return
		}
		segments = append(segments, prompttext.Segment{
			Kind: "template", Text: literal.String(), Origin: origin,
		})
		literal.Reset()
	}
	for i := 0; i < len(template); {
		if template[i] == '%' && i+1 < len(template) && template[i+1] == '{' {
			rest := template[i+2:]
			end := strings.IndexByte(string(rest), '}')
			if end > 0 {
				key := string(rest[:end])
				if key == "herdr" {
					key = "contact" // Earlier custom templates named this section after the terminal.
				}
				if build, ok := parts[key]; ok {
					flush()
					for _, part := range build() {
						segments = append(segments, prompttext.Segment{Kind: part.kind, Text: string(part.text), Origin: part.origin})
					}
					i += 2 + end + 1
					continue
				}
				if value, ok := simple[key]; ok {
					literal.WriteString(string(value))
					i += 2 + end + 1
					continue
				}
				return "", nil, i18n.Errorf("error.unknown_placeholder", key)
			}
		}
		literal.WriteByte(template[i])
		i++
	}
	flush()
	var text strings.Builder
	for _, segment := range segments {
		text.WriteString(segment.Text)
	}
	return text.String(), segments, nil
}

// RosterEntry is one line of the roster.
type RosterEntry struct {
	Short string
	Title string
	Name  string
	Role  string
}

// Roster lists the team instance, marking the reader. lang is the language the prompt is
// written in; empty is the language in use.
func Roster(lang string, members []RosterEntry, me string) i18n.AgentText {
	lines := make([]string, 0, len(members))
	for _, member := range members {
		var mark i18n.AgentText
		if member.Name == me {
			mark = i18n.Text(lang, "roster.mark")
		}
		lines = append(lines, string(i18n.Textf(lang, "roster.line", member.Short, member.Title, member.Role, member.Name, mark)))
	}
	return i18n.AgentText(strings.Join(lines, "\n"))
}

// ContactMember is the contact guide: a member writes its result in its own pane
// and stops, and hergy's watcher hands it on along the template's turns
// (r-bc26, ac-2d71). A member sends nothing itself. It also names the one way to
// add a teammate, so a member does not start one with Rex directly and lose it
// from hergy's roster.
func ContactMember(lang string) i18n.AgentText {
	return i18n.Text(lang, "contact.guide_member")
}

// ContactWorker is the same contact guide for a hired worker: its pane is handed
// to the member that hired it, and it adds no teammates of its own.
func ContactWorker() i18n.AgentText {
	return i18n.Handed("contact.guide_worker")
}

// WorkersNote states what a member may hire. It is written into the prompt and
// never enforced: a hire outside it only prints a note. It lists the pairs of
// purpose and profile the member may hire for. `command` is the hire command
// line shown to the member, with the placeholders it should fill in.
func WorkersNote(lang, memberName string, workers []settings.WorkerSlot, command i18n.AgentText) i18n.AgentText {
	allowed := make([]string, 0, len(workers))
	for _, worker := range workers {
		allowed = append(allowed, string(i18n.Textf(lang, "workers.allowed_item", worker.Purpose.String(), worker.Profile)))
	}
	separator := i18n.Text(lang, "list.separator")
	return i18n.Textf(lang, "workers.note",
		strings.Join(allowed, string(separator)),
		command,
		memberName)
}

// TurnPart is one node a member hands the turn to, as the member's prompt names
// it: the agent name it reaches the party by, and its role. Role is empty for
// the human, which has none.
type TurnPart struct {
	Name string
	Role string
}

// TurnsNote lists who a member hands the turn to. It is built from the graph's
// edges out of the member and adds nothing to them (I13): taking one edge away
// takes that party out of the prompt.
func TurnsNote(lang string, turns []TurnPart) i18n.AgentText {
	if len(turns) == 0 {
		return ""
	}
	lines := make([]string, 0, len(turns))
	for _, turn := range turns {
		if turn.Role == "" {
			lines = append(lines, string(i18n.Text(lang, "turns.human_item")))
			continue
		}
		lines = append(lines, fmt.Sprintf(string(TurnMemberItem(lang)), turn.Name, turn.Role))
	}
	return i18n.Textf(lang, "turns.note", strings.Join(lines, "\n"))
}
