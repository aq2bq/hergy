package staffing

import (
	"maps"

	"github.com/aq2bq/hergy/internal/domain/document"

	"github.com/aq2bq/hergy/internal/settings/prompttext"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// MemberStart is the proposed configuration for a member or worker. Settings
// supplies the template and profile. A StartRequest and Agent record the
// invocation and registration separately from this plan.
type MemberStart struct {
	// Name is the name Rex sees: "<team>-<member>".
	Name domainname.AgentName
	// Short is the short name team.yaml writes.
	Short domainname.ShortName
	// From is the short name of the member that hires this worker, for a worker
	// a member hired (d-b4b9). Empty for a member of the template.
	From domainname.MemberName
	// Purpose is what a hired worker is for, as the member's workers: names it
	// (d-b4b9). Empty for a member of the template.
	Purpose string
	Role    string
	// Profile is the profile the member names; Kind and Args are that profile's
	// (I7), and Env is the profile's own env with hergy's GY_ACTOR set to Name
	// (r-1c42), which is the environment the member's pane is made with.
	Profile string
	Kind    agentkind.Kind
	Args    []string
	Env     map[string]string
	Cwd     string
	Prompt  string
	// Instructions is the rendered body and its delivery for this invocation.
	// Prompt remains the template body used to compare receipts.
	Instructions *instructions.Delivery
	// RoleDoc is the role document the prompt read, with HasRole saying whether
	// there was one.
	RoleDoc document.Doc
	HasRole bool
	// Read is the documents the prompt read, in order.
	Read []document.Doc
	// Documents holds the exact rule text read while this prompt was built.
	Documents []document.ReadDocument
	// Turns is who this member hands the turn to, in the order turns: writes
	// them: "human" or another member's short name (段 5).
	Turns []string
	// Workers is what this member may hire: the graph's edges out of it.
	Workers []settings.WorkerSlot
	// Segments is the prompt cut into the pieces it was built from, in the
	// order they stand in Prompt: joining their texts gives Prompt exactly
	// (r-4cf9). A prompt built before this existed has none.
	Segments []prompttext.Segment
	// Signal is what hergy adds to the start so the harness says when a turn
	// ends (r-378e): kept apart from Args and Env, which stay the profile's,
	// so a fingerprint, a plan and apply read the profile's alone.
	Signal Signal
	// Resume selects a native session for this launch.
	Resume *Resume
}

// Signal is the harness's turn-end signal wired into one start: the arguments
// and environment added to the profile's own, or why none were.
type Signal struct {
	Wired bool
	Args  []string
	Env   map[string]string
	// Skipped is why nothing was wired (a harness.Skipped constant); empty
	// when Wired.
	Skipped string
}

// Resume holds the native session identifier and the arguments that select it.
type Resume struct {
	Args         []string
	SessionKind  string
	SessionValue string
	Replaces     AgentRef // Set when apply must preserve this live invocation's conversation.
}

// PaneEnv is the environment the pane is made with: the profile's (with
// GY_ACTOR) and the signal's.
func (s *MemberStart) PaneEnv() map[string]string {
	if len(s.Signal.Env) == 0 {
		return s.Env
	}
	out := make(map[string]string, len(s.Env)+len(s.Signal.Env))
	maps.Copy(out, s.Env)
	maps.Copy(out, s.Signal.Env)
	return out
}

// ToPlan is the member as the --dry output shows it: the expanded prompt, cwd,
// args, what it may hire and the documents it was built from. Empty lists are []
// rather than null.
func (s MemberStart) ToPlan() map[string]any {
	out := map[string]any{
		"name":     s.Name.String(),
		"role":     s.Role,
		"kind":     s.Kind.String(),
		"args":     orEmpty(s.Args),
		"cwd":      s.Cwd,
		"prompt":   s.Prompt,
		"segments": orSegments(s.Segments),
	}
	if s.Instructions != nil {
		out["instructions"] = s.Instructions
	}
	if s.Profile != "" {
		out["profile"] = s.Profile
	}
	if len(s.Env) > 0 {
		out["env"] = s.Env
	}
	if len(s.Turns) > 0 {
		out["turns"] = s.Turns
	}
	if len(s.Workers) > 0 {
		workers := make([]map[string]any, len(s.Workers))
		for i, worker := range s.Workers {
			workers[i] = map[string]any{"from": worker.From, "purpose": worker.Purpose.String(), "profile": worker.Profile}
		}
		out["workers"] = workers
	}
	if sources := s.sourceDisplays(); len(sources) > 0 {
		out["sources"] = sources
	}
	return out
}

// sourceDisplays is the role file, then the documents, in the order they appear.
func (s MemberStart) sourceDisplays() []string {
	var out []string
	if s.HasRole {
		out = append(out, s.RoleDoc.Display())
	}
	for _, doc := range s.Read {
		out = append(out, doc.Display())
	}
	return out
}

func orEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func orSegments(values []prompttext.Segment) []prompttext.Segment {
	if values == nil {
		return []prompttext.Segment{}
	}
	return values
}
