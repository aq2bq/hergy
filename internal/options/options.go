// Package options turns the hergy command line into a command and its flags.
package options

import (
	"errors"
	"strings"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
)

// Kind is the command.
type Kind int

const (
	// Up boots (or, with --dry, prints) a team.
	Up Kind = iota
	// Down closes the panes of a live team's members.
	Down
	// Status reports each member's and worker's live state, and who is stuck.
	Status
	// Transcript reads the native session records for a team run.
	Transcript
	// Refresh restarts a member: it ends the agent and starts it again.
	Refresh
	// Reprompt re-submits a bootstrap prompt, keeping the conversation.
	Reprompt
	// Apply puts the saved definition's drift into a running team.
	Apply
	// Focus moves a person's focus to a member's pane.
	Focus
	// Nudge pushes a member that has stopped to carry on.
	Nudge
	// Stop interrupts a member's current turn, keeping the conversation.
	Stop
	// Tell sends one member a message from a person or another member.
	Tell
	// Hire starts one worker.
	Hire
	// Turns watches a running team and hands each stopped member's turn on
	// along the definition's turns (r-bc26).
	Turns
	// TurnDone is what a member's harness calls when a turn ends (r-378e):
	// its Stop hook, notify or plugin, wired by hergy up.
	TurnDone
	// Ls lists visible teams.
	Ls
	// Show prints the effective config and where it came from.
	Show
	// New writes a starter team's files.
	New
	// Validate checks every settings file and reports each broken one.
	Validate
	// Migrate explicitly converts legacy prose definitions.
	Migrate
	// Serve opens the web UI: a small server on 127.0.0.1 for this machine.
	Serve
	// Projects lists one directory's project in config.yaml's projects:.
	Projects
	// Help prints usage.
	Help
	// Version prints which hergy this is.
	Version
	// Cheat prints a cheatsheet: for people, or, with --ai, for an agent.
	Cheat

	// Install manages integration settings.
	Install

	// kindEnd is not a command: it ends the list, so a test can count the kinds.
	kindEnd
)

// Options is a parsed command line.
type Options struct {
	Kind Kind

	InstallRex bool

	Definition Input  // up/show/new: an unresolved definition word
	Team       Input  // an unresolved team word
	Target     Input  // down: an unresolved team or worker word
	Member     string // refresh/reprompt/focus/nudge/stop positional, and tell's target
	// Members are the members apply acts on, by short member name or Rex
	// name; none means every member with drift.
	Members []string
	Body    string // nudge/tell positional: the message text
	Path    string // projects add positional: the directory to list
	All     bool   // refresh/reprompt --all
	Log     bool   // turns --log: print the watcher's log and stop
	Run     int    // transcript --run: zero selects the latest recorded run

	Name        string // hire positional
	Destination domainplace.StartDestination
	As          string // up only: the team name to boot under (defaults to the team definition name)

	Purpose string
	Task    string
	From    string // hire: the hiring member; tell: who the message is from (default: the pane's member, else the human)

	Global          bool // migrate: explicitly select the global layer
	Dry             bool
	ResumeOverrides []ResumeOverride
	Resume          bool   // up only: resume members from their recorded sessions
	JSON            bool   // --json: print the command result as JSON
	AI              bool   // --ai: cheat prints the agent cheatsheet
	Dir             string // -C: the project root to resolve against
	Timeout         int    // milliseconds
	Lang            string // --lang: the language for this run
	Port            int    // serve: the port to listen on (0: the operating system picks one)
	NoOpen          bool   // serve --no-open: print the URL and open no browser

	HelpText string

	// Argv is the command line as it was typed, without the program name. A
	// failure prints the hergy up that was run as it was typed, so a person can
	// run it again from what the message says.
	Argv []string

	session, host string
	seen          map[string]bool
}

const (
	// DefaultTimeoutMS is the startup timeout when --timeout is not given.
	DefaultTimeoutMS = 30000
	// DefaultPort is where hergy serve listens when --port is not given.
	DefaultPort  = 8787
	minTimeoutMS = 3001
	maxTimeoutMS = 300000
	maxPort      = 65535
)

// Usage is the help text in the language in use.
func Usage() string { return i18n.T("usage") }

// ScanLang finds --lang in argv before the full parse, so messages printed
// during the parse already use the chosen language. The full parse still
// rejects a malformed --lang.
func ScanLang(argv []string) string {
	for i := range argv {
		arg := argv[i]
		if arg == "--lang" {
			if i+1 < len(argv) {
				return argv[i+1]
			}
			return ""
		}
		if value, ok := strings.CutPrefix(arg, "--lang="); ok {
			return value
		}
	}
	return ""
}

// Parse reads argv (without the program name).
func Parse(argv []string) (*Options, error) {
	if len(argv) == 0 {
		return &Options{Kind: Help, HelpText: Usage()}, nil
	}
	cmd := argv[0]
	o := &Options{Timeout: DefaultTimeoutMS, Port: DefaultPort, Argv: append([]string(nil), argv...), seen: map[string]bool{}}
	switch cmd {
	case "help", "-h", "--help":
		return &Options{Kind: Help, HelpText: Usage()}, nil
	case "version", "--version":
		return &Options{Kind: Version}, nil
	}
	spec := specNamed(cmd)
	if spec == nil {
		return nil, i18n.Errorf("error.unknown_command", cmd)
	}
	o.Kind = spec.Kind

	positionals, err := parseFlags(argv[1:], o)
	if errors.Is(err, errHelp) {
		return &Options{Kind: Help, HelpText: CommandHelp(o.Kind)}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := assignPositionals(o, positionals); err != nil {
		return nil, err
	}
	if err := validate(o); err != nil {
		return nil, err
	}
	return o, nil
}

func parseFlags(args []string, o *Options) ([]string, error) {
	var positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		name := strings.TrimLeft(arg, "-")
		value := ""
		hasValue := false
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			value = name[eq+1:]
			name = name[:eq]
			hasValue = true
		}
		f := lookupFlag(name)
		if f == nil {
			return nil, i18n.Errorf("error.unknown_option", arg, commandName(o.Kind))
		}
		if f.Value != nil && !hasValue {
			i++
			if i >= len(args) {
				return nil, i18n.Errorf("error.flag_needs_value", f.Name)
			}
			value = args[i] //nolint:gosec // G602: i < len(args) is checked just above
		}
		if err := f.Set(o, value); err != nil {
			return nil, err
		}
		o.seen[f.Name] = true
	}
	return positionals, nil
}

// noArgsError is the sentence each command that takes no positional argument
// refuses one with.
var noArgsError = map[Kind]string{
	Ls:       "error.ls_no_args",
	Validate: "error.validate_no_args",
	Migrate:  "error.validate_no_args",
	Serve:    "error.serve_no_args",
	Cheat:    "error.cheat_no_args",
}

func assignPositionals(o *Options, positionals []string) error {
	switch o.Kind {
	case Up, Down, Status, Transcript, Show, New, Turns:
		if len(positionals) > 1 {
			return i18n.Errorf("error.too_many_args", positionals)
		}
		if len(positionals) == 1 {
			o.assignSelection(positionals[0])
		}
	case Refresh, Reprompt:
		if len(positionals) > 1 {
			return i18n.Errorf("error.too_many_args", positionals)
		}
		if len(positionals) == 1 {
			o.Member = positionals[0]
		}
	case Apply:
		o.Members = append([]string(nil), positionals...)
	case Focus, Nudge, Stop, Tell:
		return assignMemberPositionals(o, positionals)
	case Hire:
		if len(positionals) != 1 {
			return i18n.Errorf("error.hire_needs_name")
		}
		o.Name = positionals[0]
	case TurnDone:
		if len(positionals) < 2 || len(positionals) > 3 {
			return i18n.Errorf("error.turn_done_needs_names")
		}
		o.Team, o.Member = Input{raw: positionals[0]}, positionals[1]
		if len(positionals) == 3 {
			o.Body = positionals[2]
		}
	case Install:
		if len(positionals) > 1 || len(positionals) == 1 && positionals[0] != "rex" {
			return i18n.Errorf("install.error.syntax")
		}
		o.InstallRex = len(positionals) == 1
	case Ls, Validate, Migrate, Serve, Cheat:
		if len(positionals) != 0 {
			return i18n.Errorf(noArgsError[o.Kind], positionals)
		}
	case Projects:
		if len(positionals) != 2 || positionals[0] != projectsAdd {
			return i18n.Errorf("error.projects_needs_add")
		}
		o.Path = positionals[1]
	default:
		// help and version take no positionals; they are handled before parsing.
	}
	return nil
}

// assignMemberPositionals reads the positionals of the commands that act on one
// member: focus and stop take exactly one member name, nudge takes a member and
// an optional body, and tell takes a member and the body to send.
func assignMemberPositionals(o *Options, positionals []string) error {
	switch o.Kind {
	case Focus, Stop:
		if len(positionals) != 1 {
			return i18n.Errorf("error.one_member", commandName(o.Kind))
		}
		o.Member = positionals[0]
	case Nudge:
		if len(positionals) < 1 {
			return i18n.Errorf("error.one_member", commandName(o.Kind))
		}
		if len(positionals) > 2 {
			return i18n.Errorf("error.too_many_args", positionals)
		}
		o.Member = positionals[0]
		if len(positionals) == 2 {
			o.Body = positionals[1]
		}
	case Tell:
		// The body is checked by the command: a tell to the human carries none.
		if len(positionals) < 1 || len(positionals) > 2 {
			return i18n.Errorf("error.tell_needs_body")
		}
		o.Member = positionals[0]
		if len(positionals) == 2 {
			o.Body = positionals[1]
		}
	default:
		// unreachable: the caller only sends the four kinds above.
	}
	return nil
}

func validate(o *Options) error {
	if err := validateValues(o); err != nil {
		return err
	}
	return validateKind(o)
}

// validateValues checks what every command's flags must hold, whatever the
// command is.
func validateValues(o *Options) error {
	// --local, --global and --profile are gone (段 3, 段 6b): a team definition
	// name resolves to the project's own first, then the global one (I11), and
	// a worker's profile comes from the workers: entry (I12c), so nobody chooses
	// either. The flags are still read, so a person who types one is told what
	// happened rather than "unknown option".
	for _, flag := range []string{"global", "local"} {
		if o.seen[flag] && (flag != "global" || o.Kind != Migrate) {
			msg := i18n.Tf("error.layer_flag_gone", flag, flag)
			if o.Kind == New {
				// new is told where it writes, on a second line (段 7, H6).
				msg += "\n" + i18n.T("error.new_writes")
			}
			return errors.New(msg)
		}
	}
	if o.seen["profile"] {
		return i18n.Errorf("error.profile_flag_gone")
	}
	for name := range o.seen {
		if !allowed[o.Kind][name] {
			return i18n.Errorf("error.flag_not_allowed", name, commandName(o.Kind))
		}
	}
	if o.Timeout < minTimeoutMS || o.Timeout > maxTimeoutMS {
		return i18n.Errorf("error.timeout_range", minTimeoutMS, maxTimeoutMS)
	}
	if o.Port < 0 || o.Port > maxPort {
		return i18n.Errorf("error.port_range", maxPort)
	}
	if o.JSON && !o.Dry && o.Kind != Status && o.Kind != Transcript {
		return i18n.Errorf("error.json_needs_dry")
	}
	return nil
}

// validateKind checks what only some commands need: the member a refresh or a
// reprompt acts on, the flags hire needs, and the name a show or a new needs.
func validateKind(o *Options) error {
	switch o.Kind {
	case Install:
		if o.Dry && !o.InstallRex {
			return i18n.Errorf("install.error.syntax")
		}
	case Up:
		if !o.Resume && len(o.ResumeOverrides) > 0 {
			return i18n.Errorf("up.resume.override_needs_resume", o.ResumeOverrides[0].flag())
		}
		return o.selectUpDestination()
	case Refresh, Reprompt:
		switch {
		case o.All && o.Member != "":
			return i18n.Errorf("error.member_and_all", commandName(o.Kind))
		case !o.All && o.Member == "":
			return i18n.Errorf("error.needs_member", commandName(o.Kind))
		}
	case Transcript:
		if o.Team.String() == "" {
			return errors.New(Synopsis(Transcript, i18n.English))
		}
	case Hire:
		return validateHire(o)
	case Show:
		if o.Definition.String() == "" {
			return i18n.Errorf("error.show_needs_team")
		}
	case New:
		if o.Definition.String() == "" {
			return i18n.Errorf("error.new_needs_name")
		}
	default:
		// the other commands have nothing to check beyond the shared flags above.
	}
	return nil
}

// RemoteUp reports whether -C and the definition belong to a different machine.
func (o *Options) RemoteUp() bool {
	session, ok := o.Destination.(domainplace.RexSession)
	return ok && session.Server() != ""
}

// TimeoutSpecified reports whether the caller set the startup timeout.
func (o *Options) TimeoutSpecified() bool { return o.seen[flagTimeout.Name] }

func (o *Options) selectUpDestination() error {
	session, host := o.seen["session"], o.seen["host"]
	if host && !session {
		return i18n.Errorf("up.destination.host_requires_session")
	}
	for _, option := range []struct{ name, value string }{
		{"session", o.session}, {"host", o.host},
	} {
		if o.seen[option.name] && strings.TrimSpace(option.value) == "" {
			return i18n.Errorf("error.flag_needs_value", option.name)
		}
	}
	if session {
		o.Destination = domainplace.NewRexSession(o.session, o.host)
	}
	if o.Dry && o.RemoteUp() {
		return i18n.Errorf("error.flag_not_allowed", "host", "up --dry")
	}
	return nil
}

// validateHire checks the two flags hire cannot work without.
func validateHire(o *Options) error {
	var missing []string
	if o.Purpose == "" {
		missing = append(missing, "--purpose")
	}
	if o.Task == "" {
		missing = append(missing, "--task")
	}
	if len(missing) > 0 {
		return i18n.Errorf("error.hire_needs_flags", strings.Join(missing, ", "))
	}
	return nil
}

// assignSelection keeps the command's unresolved meanings in separate fields.
func (o *Options) assignSelection(raw string) {
	switch o.Kind {
	case Up, Show, New:
		o.Definition = Input{raw: raw}
	case Down:
		o.Target = Input{raw: raw}
	default:
		o.Team = Input{raw: raw}
	}
}
