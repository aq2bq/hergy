// Package prompttext describes the rendered pieces of a prompt.
package prompttext

// Origin is where one prompt segment came from: hergy's own words, the
// team template (its prompt or its roster/turns/workers), one member's own
// prompt, a role document, the team template's rules, or the hire that names a worker's
// task.
type Origin struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Path  string `json:"path,omitempty"`
	Place string `json:"place,omitempty"`
}

// Segment is one contiguous piece of a prompt and where it came from. The
// texts joined in order are the prompt, character for character.
type Segment struct {
	// Kind is what the piece is: template, actor, role_doc, team_rules,
	// roster, turns, workers, Rex or task.
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Origin Origin `json:"origin"`
}
