package definition

import "github.com/aq2bq/hergy/internal/source"

// SourceDoc identifies a document selected while building a member prompt.
type SourceDoc = source.Doc

// ReadDocument is a rule file and its contents at prompt construction.
type ReadDocument struct {
	Doc  SourceDoc
	Text string
}

// PromptOrigin is where one prompt segment came from: hergy's own words, the
// team definition (its prompt or its roster/turns/workers), one member's own
// prompt, a role document, the team's rules, or the hire that names a worker's
// task.
type PromptOrigin struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Path  string `json:"path,omitempty"`
	Place string `json:"place,omitempty"`
}

// PromptSegment is one contiguous piece of a prompt and where it came from. The
// texts joined in order are the prompt, character for character.
type PromptSegment struct {
	// Kind is what the piece is: template, actor, role_doc, team_rules,
	// roster, turns, workers, Rex or task.
	Kind   string       `json:"kind"`
	Text   string       `json:"text"`
	Origin PromptOrigin `json:"origin"`
}
