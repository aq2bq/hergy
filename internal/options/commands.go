package options

import (
	"strings"

	target "github.com/aq2bq/hergy/internal/selection"
)

// Down selects the team or worker to close.
type Down struct {
	projectOption
	Target    target.Input
	Dry, JSON bool
}

func (*Down) kind() Kind { return KindDown }

// Status selects the running team to inspect.
type Status struct {
	projectOption
	Instance target.Input
	JSON     bool
}

func (*Status) kind() Kind { return KindStatus }

// Transcript selects a team run from its transcript history.
type Transcript struct {
	Instance target.Input
	Run      int
	JSON     bool
}

func (*Transcript) kind() Kind { return KindTranscript }

// Refresh selects members to restart.
type Refresh struct {
	projectOption
	Instance       target.Input
	Member         string
	All, Dry, JSON bool
	Timeout        int
}

func (*Refresh) kind() Kind { return KindRefresh }

// Reprompt selects members to send the bootstrap prompt to again.
type Reprompt struct {
	projectOption
	Instance       target.Input
	Member         string
	All, Dry, JSON bool
}

func (*Reprompt) kind() Kind { return KindReprompt }

// Apply selects changes to apply to a running team.
type Apply struct {
	projectOption
	Instance  target.Input
	Members   []string
	Dry, JSON bool
	Timeout   int
}

func (*Apply) kind() Kind { return KindApply }

// Focus selects the member to focus.
type Focus struct {
	projectOption
	Instance target.Input
	Member   string
}

func (*Focus) kind() Kind { return KindFocus }

// Nudge selects a recipient and carries the message text.
type Nudge struct {
	projectOption
	Instance     target.Input
	Member, Body string
	Dry          bool
}

func (*Nudge) kind() Kind { return KindNudge }

// Stop selects the member whose turn is interrupted.
type Stop struct {
	projectOption
	Instance target.Input
	Member   string
	Dry      bool
}

func (*Stop) kind() Kind { return KindStop }

// Tell carries a recipient, sender, and message.
type Tell struct {
	projectOption
	Instance           target.Input
	Member, Body, From string
	Dry                bool
}

func (*Tell) kind() Kind { return KindTell }

// Hire carries the worker name, purpose, and task.
type Hire struct {
	projectOption
	Instance                  target.Input
	Name, Purpose, Task, From string
	Dry, JSON                 bool
	Timeout                   int
}

func (*Hire) kind() Kind { return KindHire }

// Turns selects a team to watch or read its log.
type Turns struct {
	projectOption
	Instance target.Input
	Log      bool
}

func (*Turns) kind() Kind { return KindTurns }

// TurnDone carries a harness signal from the command line.
type TurnDone struct {
	Instance     target.Input
	Member, Body string
}

func (*TurnDone) kind() Kind { return KindTurnDone }

// Ls lists team templates in the selected project.
type Ls struct {
	projectOption
}

func (*Ls) kind() Kind { return KindLs }

// Show selects a team template to display.
type Show struct {
	projectOption
	Template target.Input
}

func (*Show) kind() Kind { return KindShow }

// New names a starter team template.
type New struct {
	projectOption
	Template target.Input
}

func (*New) kind() Kind { return KindNew }

// Migrate selects a layer and whether to preview its migration.
type Migrate struct {
	projectOption
	Dry, Global bool
}

func (*Migrate) kind() Kind { return KindMigrate }

// Validate checks the settings for a project.
type Validate struct {
	projectOption
}

func (*Validate) kind() Kind { return KindValidate }

// Serve describes the local HTTP listener and browser behavior.
type Serve struct {
	projectOption
	Port   int
	NoOpen bool
}

func (*Serve) kind() Kind { return KindServe }

// Projects names the project directory to add.
type Projects struct {
	Path string
}

func (*Projects) kind() Kind { return KindProjects }

// Version requests the build version.
type Version struct{}

func (*Version) kind() Kind { return KindVersion }

// Cheat selects the human or agent cheatsheet.
type Cheat struct {
	AI bool
}

func (*Cheat) kind() Kind { return KindCheat }

func nudgeWords(o *Nudge, words []string) error {
	if len(words) < 1 {
		return problem("error.one_member", "nudge")
	}
	if len(words) > 2 {
		return problem("error.too_many_args", words)
	}
	o.Member = words[0]
	if len(words) == 2 {
		o.Body = words[1]
	}
	return nil
}

func tellWords(o *Tell, words []string) error {
	if len(words) < 1 || len(words) > 2 {
		return problem("error.tell_needs_body")
	}
	o.Member = words[0]
	if len(words) == 2 {
		o.Body = words[1]
	}
	return nil
}

func hireWords(o *Hire, words []string) error {
	if len(words) != 1 {
		return problem("error.hire_needs_name")
	}
	o.Name = words[0]
	return nil
}

func validateHire(o *Hire, _ arguments) error {
	o.Timeout = startupTimeout(o.Timeout)
	var missing []string
	if o.Purpose == "" {
		missing = append(missing, "--purpose")
	}
	if o.Task == "" {
		missing = append(missing, "--task")
	}
	if len(missing) != 0 {
		return problem("error.hire_needs_flags", strings.Join(missing, ", "))
	}
	return nil
}

func turnDoneWords(o *TurnDone, words []string) error {
	if len(words) < 2 || len(words) > 3 {
		return problem("error.turn_done_needs_names")
	}
	o.Instance, o.Member = target.Unresolved(words[0]), words[1]
	if len(words) == 3 {
		o.Body = words[2]
	}
	return nil
}

func projectsWords(o *Projects, words []string) error {
	if len(words) != 2 || words[0] != projectsAdd {
		return problem("error.projects_needs_add")
	}
	o.Path = words[1]
	return nil
}
