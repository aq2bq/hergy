package options

import (
	"sort"

	target "github.com/aq2bq/hergy/internal/selection"

	"github.com/aq2bq/hergy/internal/words"
)

// Use says one command accepts one flag, and what the flag means there. The
// same flag reads differently from command to command (up --dry prints the boot
// plan, down --dry prints what would close), so the description belongs to the
// command, and there is no description to fall back on: a flag added to a
// command without one fails the tests.
type Use struct {
	Flag     *Flag
	Desc     Text
	Required bool // the command refuses to run without it (hire --purpose, --task)
}

// Arg is one positional argument.
type Arg struct {
	Choices  []string // accepted literal alternatives for a word
	Name     Text     // without the brackets: "definition"
	Desc     Text
	Optional bool  // written [name] rather than <name>
	Word     bool  // typed as it is written, without brackets and without a row of its own in --help: projects add
	Or       *Flag // a flag that stands in for it: refresh <member>|--all
}

// Spec owns command syntax: arguments and accepted flags. Public words are
// references to internal/words. The parser, hergy <command> --help and the cheatsheet's
// command lines all read it.
type Spec struct {
	Kind    Kind
	Name    string // the command word
	Summary Text   // one line; the same sentence as the command's row in hergy --help
	Args    []Arg
	Flags   []Use // the flags of this command, in the order --help shows them; never --lang or --help
	Bare    bool  // version: answers before any flag is read, has no help page of its own
	// Variadic says the last argument may be repeated (apply: any number of
	// members), so the synopsis writes [<member>...] and the parser takes more
	// than the table lists.
	Variadic bool

	input     func(arguments) (Command, error)
	layerHint string
}

// common is what every command but version accepts. It is written once, so a
// command's Flags leaves it out.
var common = []Use{
	{Flag: flagLang, Desc: words.Sentences("flag.lang")},
	{Flag: flagHelp, Desc: words.Sentences("flag.help")},
}

var (
	descDir      = words.Sentences("flag.dir")
	descJSON     = words.Sentences("flag.json")
	descTimeout  = words.Sentences("startup.timeout")
	descTeam     = words.Sentences("team.selection")
	descHireTeam = words.Sentences("hire.team-selection")
)

var flagPort = &Flag{Name: "port", Value: words.Label("value.port"), read: integer("error.port_not_int", false)}

// projectsAdd is the one word hergy projects takes before its directory.
const projectsAdd = "add"

// specs is every command, in cheatsheet order.
var specs = []Spec{
	upSpec(),
	commandSpec[Down](Spec{
		Name:    "down",
		Summary: words.Label("down.summary"),
		Args: []Arg{{
			Name: words.Label("argument.team-or-worker"), Optional: true,
			Desc: words.Label("argument.down-target"),
		}},
	}, optionalWord(func(o *Down, value string) { o.Target = target.Unresolved(value) }), nil,
		toggle(flagDry, words.Sentences("flag.dry.down"), func(o *Down) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Down) *bool { return &o.JSON }),
		word(flagDir, descDir, func(o *Down) *string { return &o.Dir }),
	),
	commandSpec[Status](Spec{
		Name:    "status",
		Summary: words.Label("status.summary"),
		Args: []Arg{{
			Name: words.Label("argument.team"), Optional: true,
			Desc: words.Label("argument.status-team"),
		}},
	}, optionalWord(func(o *Status, value string) { o.Instance = target.Unresolved(value) }), nil,
		toggle(flagJSON, words.Sentences("flag.json.status"), func(o *Status) *bool { return &o.JSON }),
		word(flagDir, descDir, func(o *Status) *string { return &o.Dir }),
	),
	commandSpec[Transcript](Spec{
		Name:    "transcript",
		Summary: words.Label("transcript.summary"),
		Args:    []Arg{{Name: words.Label("argument.team"), Desc: words.Label("argument.team-name")}},
	}, optionalWord(func(o *Transcript, value string) { o.Instance = target.Unresolved(value) }), func(o *Transcript, _ arguments) error { return requireInstance(o.Instance, KindTranscript) },
		number(&Flag{Name: "run", Value: words.Label("value.run"), read: integer("transcript.run_positive", true)}, words.Sentences("flag.run.transcript"), func(o *Transcript) *int { return &o.Run }),
		toggle(flagJSON, words.Sentences("flag.json.transcript"), func(o *Transcript) *bool { return &o.JSON }),
	),
	commandSpec[Refresh](Spec{
		Name:    "refresh",
		Summary: words.Label("refresh.summary"),
		Args: []Arg{{
			Name: words.Label("argument.member"), Or: flagAll,
			Desc: words.Label("argument.refresh-member"),
		}},
	}, optionalWord(func(o *Refresh, value string) { o.Member = value }), func(o *Refresh, _ arguments) error {
		o.Timeout = startupTimeout(o.Timeout)
		return memberOrAll("refresh", o.Member, o.All)
	},
		toggle(flagAll, words.Sentences("flag.all.refresh"), func(o *Refresh) *bool { return &o.All }),
		selection(flagTeam, descTeam, func(o *Refresh) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.refresh"), func(o *Refresh) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Refresh) *bool { return &o.JSON }),
		number(flagTimeout, descTimeout, func(o *Refresh) *int { return &o.Timeout }),
		word(flagDir, descDir, func(o *Refresh) *string { return &o.Dir }),
	),
	commandSpec[Reprompt](Spec{
		Name:    "reprompt",
		Summary: words.Label("reprompt.summary"),
		Args: []Arg{{
			Name: words.Label("argument.member"), Or: flagAll,
			Desc: words.Label("argument.reprompt-member"),
		}},
	}, optionalWord(func(o *Reprompt, value string) { o.Member = value }), func(o *Reprompt, _ arguments) error { return memberOrAll("reprompt", o.Member, o.All) },
		toggle(flagAll, words.Sentences("flag.all.reprompt"), func(o *Reprompt) *bool { return &o.All }),
		selection(flagTeam, descTeam, func(o *Reprompt) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.reprompt"), func(o *Reprompt) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Reprompt) *bool { return &o.JSON }),
		word(flagDir, descDir, func(o *Reprompt) *string { return &o.Dir }),
	),
	commandSpec[Apply](Spec{
		Name: "apply", Variadic: true,
		Summary: words.Label("apply.summary"),
		Args: []Arg{{
			Name: words.Label("argument.member"), Optional: true,
			Desc: words.Label("argument.apply-members"),
		}},
	}, func(o *Apply, words []string) error { o.Members = words; return nil }, func(o *Apply, _ arguments) error { o.Timeout = startupTimeout(o.Timeout); return nil },
		selection(flagTeam, descTeam, func(o *Apply) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.apply"), func(o *Apply) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Apply) *bool { return &o.JSON }),
		number(flagTimeout, descTimeout, func(o *Apply) *int { return &o.Timeout }),
		word(flagDir, descDir, func(o *Apply) *string { return &o.Dir }),
	),
	commandSpec[Focus](Spec{
		Name:    "focus",
		Summary: words.Label("focus.summary"),
		Args: []Arg{{
			Name: words.Label("argument.member"),
			Desc: words.Label("argument.focus-member"),
		}},
	}, memberWord("focus", func(o *Focus) *string { return &o.Member }), nil,
		selection(flagTeam, descTeam, func(o *Focus) *target.Input { return &o.Instance }),
		word(flagDir, descDir, func(o *Focus) *string { return &o.Dir }),
	),
	commandSpec[Nudge](Spec{
		Name:    "nudge",
		Summary: words.Label("nudge.summary"),
		Args: []Arg{
			{
				Name: words.Label("argument.member"),
				Desc: words.Label("argument.nudge-member"),
			},
			{
				Name: words.Label("argument.text"), Optional: true,
				Desc: words.Label("argument.nudge-text"),
			},
		},
	}, nudgeWords, nil,
		selection(flagTeam, descTeam, func(o *Nudge) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.nudge"), func(o *Nudge) *bool { return &o.Dry }),
		word(flagDir, descDir, func(o *Nudge) *string { return &o.Dir }),
	),
	commandSpec[Stop](Spec{
		Name:    "stop",
		Summary: words.Label("stop.summary"),
		Args: []Arg{{
			Name: words.Label("argument.member"),
			Desc: words.Label("argument.stop-member"),
		}},
	}, memberWord("stop", func(o *Stop) *string { return &o.Member }), nil,
		selection(flagTeam, descTeam, func(o *Stop) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.stop"), func(o *Stop) *bool { return &o.Dry }),
		word(flagDir, descDir, func(o *Stop) *string { return &o.Dir }),
	),
	commandSpec[Tell](Spec{
		Name:    "tell",
		Summary: words.Label("tell.summary"),
		Args: []Arg{
			{
				Name: words.Label("argument.name"),
				Desc: words.Label("argument.tell-recipient"),
			},
			{
				Name: words.Label("argument.text"), Optional: true,
				Desc: words.Label("argument.tell-text"),
			},
		},
	}, tellWords, nil,
		word(flagFrom, words.Sentences("flag.from.tell"), func(o *Tell) *string { return &o.From }),
		selection(flagTeam, descTeam, func(o *Tell) *target.Input { return &o.Instance }),
		toggle(flagDry, words.Sentences("flag.dry.tell"), func(o *Tell) *bool { return &o.Dry }),
		word(flagDir, descDir, func(o *Tell) *string { return &o.Dir }),
	),
	commandSpec[Hire](Spec{
		Name:    "hire",
		Summary: words.Label("hire.summary"),
		Args: []Arg{{
			Name: words.Label("argument.name"),
			Desc: words.Label("argument.hire-name"),
		}},
	}, hireWords, validateHire,
		required(word(&Flag{Name: "purpose", Value: words.Label("value.purpose")}, words.Sentences("flag.purpose.hire"), func(o *Hire) *string { return &o.Purpose })),
		required(word(&Flag{Name: "task", Value: words.Label("value.task")}, words.Sentences("flag.task.hire"), func(o *Hire) *string { return &o.Task })),
		word(flagFrom, words.Sentences("flag.from.hire"), func(o *Hire) *string { return &o.From }),
		selection(flagTeam, descHireTeam, func(o *Hire) *target.Input { return &o.Instance }),
		number(flagTimeout, descTimeout, func(o *Hire) *int { return &o.Timeout }),
		toggle(flagDry, words.Sentences("flag.dry.hire"), func(o *Hire) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Hire) *bool { return &o.JSON }),
		word(flagDir, descDir, func(o *Hire) *string { return &o.Dir }),
	),
	commandSpec[Turns](Spec{
		Name:    "turns",
		Summary: words.Label("turns.summary"),
		Args: []Arg{{
			Name: words.Label("argument.team"), Optional: true,
			Desc: words.Label("argument.turns-team"),
		}},
	}, optionalWord(func(o *Turns, value string) { o.Instance = target.Unresolved(value) }), nil,
		toggle(&Flag{Name: "log"}, words.Sentences("flag.log.turns"), func(o *Turns) *bool { return &o.Log }),
		word(flagDir, descDir, func(o *Turns) *string { return &o.Dir }),
	),
	commandSpec[TurnDone](Spec{
		Name:    "turn-done",
		Summary: words.Label("turn-done.summary"),
		Args: []Arg{
			{Name: words.Label("argument.team"), Desc: words.Label("argument.team-name")},
			{Name: words.Label("argument.member"), Desc: words.Label("argument.turn-done-member")},
			{Name: words.Label("argument.payload"), Optional: true, Desc: words.Label("argument.turn-done-payload")},
		},
	}, turnDoneWords, nil,
	),
	installSpec(),
	commandSpec[Ls](Spec{
		Name:    "ls",
		Summary: words.Label("ls.summary"),
	}, noPositionals[*Ls]("error.ls_no_args"), nil,
		word(flagDir, descDir, func(o *Ls) *string { return &o.Dir }),
	),
	commandSpec[Show](Spec{
		Name:    "show",
		Summary: words.Label("show.summary"),
		Args: []Arg{{
			Name: words.Label("argument.definition"),
			Desc: words.Label("argument.show-definition"),
		}},
	}, optionalWord(func(o *Show, value string) { o.Template = target.Unresolved(value) }), func(o *Show, _ arguments) error {
		if o.Template.String() == "" {
			return problem("error.show_needs_team")
		}
		return nil
	},
		word(flagDir, descDir, func(o *Show) *string { return &o.Dir }),
	),
	commandSpec[New](Spec{
		Name:    "new",
		Summary: words.Label("new.summary"),
		Args: []Arg{{
			Name: words.Label("argument.definition"),
			Desc: words.Label("argument.new-definition"),
		}},
		layerHint: "error.new_writes",
	}, optionalWord(func(o *New, value string) { o.Template = target.Unresolved(value) }), func(o *New, _ arguments) error {
		if o.Template.String() == "" {
			return problem("error.new_needs_name")
		}
		return nil
	},
		word(flagDir, descDir, func(o *New) *string { return &o.Dir }),
	),
	commandSpec[Migrate](Spec{
		Name: "migrate", Summary: words.Label("migrate.summary"),
	}, noPositionals[*Migrate]("error.validate_no_args"), nil,
		toggle(flagDry, words.Sentences("flag.dry.migrate"), func(o *Migrate) *bool { return &o.Dry }),
		toggle(flagGlobal, words.Sentences("flag.global.migrate"), func(o *Migrate) *bool { return &o.Global }),
		word(flagDir, descDir, func(o *Migrate) *string { return &o.Dir }),
	),
	commandSpec[Validate](Spec{
		Name:    "validate",
		Summary: words.Label("validate.summary"),
	}, noPositionals[*Validate]("error.validate_no_args"), nil,
		word(flagDir, descDir, func(o *Validate) *string { return &o.Dir }),
	),
	commandSpec[Serve](Spec{
		Name:    "serve",
		Summary: words.Label("serve.summary"),
	}, noPositionals[*Serve]("error.serve_no_args"), func(o *Serve, args arguments) error {
		if !args.has(flagPort) {
			o.Port = DefaultPort
		}
		return nil
	},
		number(flagPort, words.Sentences("flag.port.serve"), func(o *Serve) *int { return &o.Port }),
		toggle(&Flag{Name: "no-open"}, words.Sentences("flag.no-open.serve"), func(o *Serve) *bool { return &o.NoOpen }),
		word(flagDir, descDir, func(o *Serve) *string { return &o.Dir }),
	),
	commandSpec[Projects](Spec{
		Name:    "projects",
		Summary: words.Label("projects.summary"),
		Args: []Arg{
			{Name: Text{"en": projectsAdd, "ja": projectsAdd}, Word: true},
			{Name: words.Label("argument.directory"), Desc: words.Label("argument.projects-directory")},
		},
	}, projectsWords, nil,
	),
	commandSpec[Version](Spec{
		Name: "version", Bare: true,
		Summary: words.Label("version.summary"),
	}, nil, nil,
	),
	commandSpec[Cheat](Spec{
		Name:    "cheat",
		Summary: words.Label("cheat.summary"),
	}, noPositionals[*Cheat]("error.cheat_no_args"), nil,
		toggle(&Flag{Name: "ai"}, words.Sentences("flag.ai.cheat"), func(o *Cheat) *bool { return &o.AI }),
	),
}

// allowed is the flags each command accepts, read from specs and kept as a
// lookup. Anything else is an error, so a flag that belongs to another command
// never gets silently ignored.
var allowed = buildAllowed()

func buildAllowed() map[Kind]map[string]bool {
	out := map[Kind]map[string]bool{}
	for _, s := range specs {
		if s.Bare {
			continue
		}
		names := map[string]bool{}
		for _, u := range s.Flags {
			names[u.Flag.Name] = true
		}
		for _, u := range common {
			names[u.Flag.Name] = true
		}
		out[s.Kind] = names
	}
	return out
}

// Kinds lists every command kind, Help aside, in the order the cheatsheet shows
// them. It comes from specs, so a command added there is picked up by the
// cheatsheet tests.
var Kinds = kindsOf(specs)

func kindsOf(list []Spec) []Kind {
	kinds := make([]Kind, len(list))
	for i, s := range list {
		kinds[i] = s.Kind
	}
	return kinds
}

// specOf is the table row of a command kind, or nil for Help.
func specOf(kind Kind) *Spec {
	for i := range specs {
		if specs[i].Kind == kind {
			return &specs[i]
		}
	}
	return nil
}

// specNamed is the table row for a command word, or nil.
func specNamed(name string) *Spec {
	for i := range specs {
		if specs[i].Name == name {
			return &specs[i]
		}
	}
	return nil
}

// Commands returns every command word, in the order Kinds lists them.
func Commands() []string {
	names := make([]string, len(specs))
	for i, s := range specs {
		names[i] = s.Name
	}
	return names
}

// Flags returns the flags one command accepts, --lang and --help included: the
// names the parser lets through. A cheatsheet test checks it names every flag.
// The names are the long spellings, without the leading dashes, sorted.
func Flags(kind Kind) []string {
	out := make([]string, 0, len(allowed[kind]))
	for name := range allowed[kind] {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// OwnFlags returns the flags that belong to one command, without the --lang
// and --help every command has. It is what the command's own line in a
// cheatsheet has to name.
func OwnFlags(kind Kind) []string {
	s := specOf(kind)
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.Flags))
	for _, u := range s.Flags {
		out = append(out, u.Flag.Name)
	}
	sort.Strings(out)
	return out
}

func commandName(kind Kind) string {
	if s := specOf(kind); s != nil {
		return s.Name
	}
	return "help"
}
