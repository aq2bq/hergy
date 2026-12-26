package staffing

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings/prompt"
)

// DeliveryChange records what differs from the member's receipt.
//
//sumtype:decl
type DeliveryChange interface{ deliveryChange() }

type (
	// MissingPrompt means there is no receipt to compare.
	MissingPrompt struct{}
	// PromptTextChanged records a change to the prompt text.
	PromptTextChanged struct{}
	// PromptRosterChanged records a changed roster.
	PromptRosterChanged struct{}
	// PromptTemplateChanged records a changed prompt template.
	PromptTemplateChanged struct{}
	// TurnAdded records a new turn edge.
	TurnAdded struct{ Turn string }
	// TurnRemoved records a removed turn edge.
	TurnRemoved struct{ Turn string }
	// WorkerProfileReplaced records a change to a worker's profile.
	WorkerProfileReplaced struct{ Worker string }
	// WorkerAdded records a newly available worker purpose.
	WorkerAdded struct{ Worker string }
	// WorkerRemoved records a worker purpose that is no longer available.
	WorkerRemoved struct{ Worker string }
	// RuleTextChanged records the textual difference in a rule document.
	RuleTextChanged struct{ Document, DocumentName, Diff string }
	// RuleTextUnreadable identifies a rule document whose old text cannot be read.
	RuleTextUnreadable struct{ Document, DocumentName string }
	// StartCommandChanged records a changed start command.
	StartCommandChanged struct{}
	// PaneEnvironmentChanged records a changed pane environment.
	PaneEnvironmentChanged struct{}
)

func (MissingPrompt) deliveryChange()          {}
func (PromptTextChanged) deliveryChange()      {}
func (PromptRosterChanged) deliveryChange()    {}
func (PromptTemplateChanged) deliveryChange()  {}
func (TurnAdded) deliveryChange()              {}
func (TurnRemoved) deliveryChange()            {}
func (WorkerProfileReplaced) deliveryChange()  {}
func (WorkerAdded) deliveryChange()            {}
func (WorkerRemoved) deliveryChange()          {}
func (RuleTextChanged) deliveryChange()        {}
func (RuleTextUnreadable) deliveryChange()     {}
func (StartCommandChanged) deliveryChange()    {}
func (PaneEnvironmentChanged) deliveryChange() {}

// PromptDocument is one rule document as the comparison reads it. Path is the file's own
// path, Display the path a screen shows, and Text its contents.
type PromptDocument struct {
	Path    string
	Display string
	Text    string
}

// ReadLegacyRule converts an already received YAML rule into the format
// Settings builds today.
type ReadLegacyRule func(text, path string) (string, error)

// comparePrompt summarizes how the current prompt differs from the member's
// confirmed receipt. Current is rebuilt using the receipt's language.
func comparePrompt(teamInstance domainname.InstanceName, received Receipt, current MemberStart, docs []PromptDocument, readLegacy ReadLegacyRule) []DeliveryChange {
	oldPrompt := received.Input.Body
	if oldPrompt == "" {
		return []DeliveryChange{MissingPrompt{}}
	}
	if oldPrompt == current.Prompt {
		return nil
	}
	out := documentChanges(received.DocumentTexts(), docs, readLegacy)
	for _, segment := range current.Segments {
		if segment.Text == "" || strings.Contains(oldPrompt, segment.Text) {
			continue
		}
		switch segment.Kind {
		case "team_rules", "role_doc":
			continue
		case "turns":
			out = append(out, turnChanges(domainname.RunningNames(teamInstance.Ref()), current, segment.Text, oldPrompt, received.Input.Lang)...)
		case "workers":
			out = append(out, workerChanges(current, segment.Text, oldPrompt)...)
		case "roster":
			out = append(out, PromptRosterChanged{})
		case "template":
			out = append(out, PromptTemplateChanged{})
		default:
			out = append(out, PromptTextChanged{})
		}
	}
	if len(out) == 0 {
		out = append(out, PromptTextChanged{})
	}
	return dedupe(out)
}

// turnChanges compares the turns a member hands to, by their endpoints. The
// current endpoints come from the template (short member names and human);
// the old endpoints are read from the old prompt's turns note. The summary is
// the pair "lead → analyst", never a prompt line (r-a8fa audit 1 B).
func turnChanges(teamInstance domainname.Naming, current MemberStart, segment, oldPrompt, lang string) []DeliveryChange {
	now := turnNames(current.Turns, teamInstance)
	old := oldTurnNames(bulletLines(section(oldPrompt, firstHeading(segment))), teamInstance, lang)
	var out []DeliveryChange
	for _, to := range now {
		if !containsLine(old, to) {
			pair := turnPair(current.Short.String(), to)
			out = append(out, TurnAdded{Turn: pair})
		}
	}
	for _, to := range old {
		if !containsLine(now, to) {
			pair := turnPair(current.Short.String(), to)
			out = append(out, TurnRemoved{Turn: pair})
		}
	}
	return out
}

// turnNames is the endpoints a template's turns give, with the running team instance's
// prefix taken off: a short member name, or human.
func turnNames(turns []string, teamInstance domainname.Naming) []string {
	out := make([]string, 0, len(turns))
	for _, turn := range turns {
		name := turn
		if teamInstance.String() != "" {
			name = teamInstance.Short(name)
		}
		if name == "human" || name == "人間" {
			name = "human"
		}
		out = append(out, name)
	}
	return out
}

// oldTurnNames reads the endpoints from the bullets of an old turns note. The
// note writes each party as the item template does ("- <name>（ロール <role>）"
// or the human's own line); a bullet of another list that follows the note is
// not a turn, so it is left out (r-7aad).
func oldTurnNames(lines []string, teamInstance domainname.Naming, lang string) []string {
	item := turnItemOf(lang)
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		name, ok := item.nameOf(line)
		if !ok {
			continue
		}
		if name == "human" {
			out = append(out, "human")
			continue
		}
		if teamInstance.String() != "" {
			name = teamInstance.Short(name)
		}
		out = append(out, name)
	}
	return out
}

// turnItem is the shape the turns note writes one party in, taken from the
// locale's own item template: the words between a member's name and its role,
// and the words after the role.
type turnItem struct {
	marker string
	suffix string
}

// turnItemOf is the turns note's item shape in one language.
func turnItemOf(lang string) turnItem {
	member := string(prompt.TurnMemberItem(lang))
	_, afterName, _ := strings.Cut(member, "%s")
	marker, afterRole, _ := strings.Cut(afterName, "%s")
	return turnItem{marker: marker, suffix: afterRole}
}

// nameOf is the party one bullet of an old turns note names. A bullet that is
// not written as the note writes its parties (a roster line, "- lead:
// demo-lead") is no turn and answers false.
func (t turnItem) nameOf(line string) (string, bool) {
	if isHumanTurn(line) {
		return "human", true
	}
	name, rest, ok := strings.Cut(line, t.marker)
	if !ok || name == "" || !strings.HasSuffix(rest, t.suffix) {
		return "", false
	}
	return name, true
}

// isHumanTurn says a bullet of an old turns note names the human. The human's
// item has no role, so it is the one party the note writes without the role
// marker; it starts with the human's name in either language.
func isHumanTurn(line string) bool {
	for _, name := range []string{"human", "人間"} {
		rest, ok := strings.CutPrefix(line, name)
		if !ok {
			continue
		}
		if rest == "" {
			return true
		}
		first, _ := utf8.DecodeRuneInString(rest)
		if !unicode.IsLetter(first) && !unicode.IsDigit(first) {
			return true
		}
	}
	return false
}

func turnPair(from, to string) string { return from + " → " + to }

// workerChanges names the workers a member may hire that changed, by purpose.
// The current purposes are in the template; the old note's pairs are compared
// as text and reported by purpose, never by the whole prompt line.
func workerChanges(current MemberStart, segment, oldPrompt string) []DeliveryChange {
	var nowPairs, nowPurposes []string
	for _, worker := range current.Workers {
		nowPairs = append(nowPairs, worker.Purpose.String()+" → "+worker.Profile)
		nowPurposes = append(nowPurposes, worker.Purpose.String())
	}
	heading := firstHeading(segment)
	old := section(oldPrompt, heading)
	// A purpose that is already in the old note with another profile is a
	// changed profile, not a new worker: a person reading it is told what
	// changed, and the team instance's note says the next worker gets it (d-36ef).
	was := map[string]string{}
	for _, pair := range workerPairs(old) {
		purpose, profile, _ := strings.Cut(pair, " → ")
		was[purpose] = profile
	}
	var out []DeliveryChange
	for i, pair := range nowPairs {
		if strings.Contains(oldPrompt, pair) {
			continue
		}
		purpose := nowPurposes[i]
		if before, ok := was[purpose]; ok && before != current.Workers[i].Profile {
			out = append(out, WorkerProfileReplaced{Worker: purpose})
			continue
		}
		out = append(out, WorkerAdded{Worker: purpose})
	}
	for _, pair := range workerPairs(old) {
		purpose, _, _ := strings.Cut(pair, " → ")
		if !containsLine(nowPurposes, purpose) {
			out = append(out, WorkerRemoved{Worker: purpose})
		}
	}
	return out
}

var workerPair = regexp.MustCompile(`([^、\s]+) → ([^、\s]+)`)

// workerPairs reads the purpose → profile pairs out of an old workers note. The
// pairs stand after the note's colon, one line: the line before it says 「目的 →
// プロファイル」 as an example, and reading that as a pair would name a worker
// that never existed.
func workerPairs(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		at := strings.LastIndex(line, ": ")
		if at < 0 {
			continue
		}
		for _, match := range workerPair.FindAllStringSubmatch(line[at+2:], -1) {
			out = append(out, match[1]+" → "+match[2])
		}
		return out
	}
	return out
}

// firstHeading is the first nonempty line of a segment, which is the section's
// heading for the turns and workers notes.
func firstHeading(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// section is one heading's lines in prompt, up to the next heading.
func section(prompt, heading string) string {
	if heading == "" {
		return ""
	}
	_, after, ok := strings.Cut(prompt, heading)
	if !ok {
		return ""
	}
	rest := after
	if end := strings.Index(rest, "\n#"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

// bulletLines are the "- " lines of a section, trimmed.
func bulletLines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(line, "- "); ok {
			out = append(out, strings.TrimSpace(after))
		}
	}
	return out
}

func containsLine(lines []string, line string) bool { return slices.Contains(lines, line) }

// dedupe drops a summary that repeats one already there (a document can be
// named by two segments of the same prompt).
func dedupe(changes []DeliveryChange) []DeliveryChange {
	seen := map[DeliveryChange]bool{}
	out := make([]DeliveryChange, 0, len(changes))
	for _, change := range changes {
		if seen[change] {
			continue
		}
		seen[change] = true
		out = append(out, change)
	}
	return out
}

// documentChanges compares raw prose, converting only historical YAML snapshots.
func documentChanges(old map[string]string, docs []PromptDocument, readLegacy ReadLegacyRule) []DeliveryChange {
	var out []DeliveryChange
	seen := map[string]bool{}
	for _, doc := range docs {
		key := doc.Path
		before, exists := old[key]
		if !exists {
			legacy := strings.TrimSuffix(key, ".md") + ".yaml"
			if raw, ok := old[legacy]; ok {
				seen[legacy] = true
				converted, err := readLegacy(raw, legacy)
				if err != nil {
					out = append(out, RuleTextUnreadable{Document: doc.Display, DocumentName: filepath.Base(doc.Path)})
					continue
				}
				before = converted
			}
		}
		seen[key] = true
		if before != doc.Text {
			out = append(out, RuleTextChanged{Document: doc.Display, DocumentName: filepath.Base(doc.Path), Diff: textDiff(before, doc.Text)})
		}
	}
	keys := make([]string, 0, len(old))
	for path := range old {
		keys = append(keys, path)
	}
	slices.Sort(keys)
	for _, path := range keys {
		if seen[path] || (filepath.Ext(path) != ".md" && filepath.Ext(path) != ".yaml") {
			continue
		}
		// Launch records may also contain topology and profiles.
		if filepath.Base(path) == "team.yaml" || filepath.Base(path) == "profiles.yaml" {
			continue
		}
		before := old[path]
		display := path
		if filepath.Ext(path) == ".yaml" {
			display = strings.TrimSuffix(path, ".yaml") + ".md"
			converted, err := readLegacy(before, path)
			if err != nil {
				out = append(out, RuleTextUnreadable{Document: display, DocumentName: filepath.Base(display)})
				continue
			}
			before = converted
		}
		out = append(out, RuleTextChanged{Document: display, DocumentName: filepath.Base(display), Diff: textDiff(before, "")})
	}
	return out
}

func textDiff(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	var out strings.Builder
	for _, line := range a {
		out.WriteString("- " + line + "\n")
	}
	for _, line := range b {
		out.WriteString("+ " + line + "\n")
	}
	return out.String()
}
