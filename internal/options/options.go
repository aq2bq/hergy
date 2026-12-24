// Package options turns a command line into a checked, command-specific input.
package options

import (
	"errors"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Kind identifies a command in help and the cheatsheets.
type Kind int

// Command kinds identify each row of the help table.
const (
	KindUp Kind = iota
	KindDown
	KindStatus
	KindTranscript
	KindRefresh
	KindReprompt
	KindApply
	KindFocus
	KindNudge
	KindStop
	KindTell
	KindHire
	KindTurns
	KindTurnDone
	KindLs
	KindShow
	KindNew
	KindValidate
	KindMigrate
	KindServe
	KindProjects
	KindHelp
	KindVersion
	KindCheat
	KindInstall
	kindEnd
)

// Default CLI timeout and listener port, with the accepted bounds.
const (
	DefaultTimeoutMS = staffing.DefaultStartupTimeoutMS
	DefaultPort      = 8787
	minTimeoutMS     = staffing.MinStartupTimeoutMS
	maxTimeoutMS     = staffing.MaxStartupTimeoutMS
	maxPort          = 65535
)

// Command is the checked input of one command.
type Command interface {
	kind() Kind
}

// projectOption holds a CLI directory override where a command accepts -C.
type projectOption struct{ Dir string }

func (p projectOption) ProjectDir() string { return p.Dir }

// Help retains the command whose help was requested. Rendering happens after
// language selection, just like parse diagnostics.
type Help struct {
	For Kind
}

func (*Help) kind() Kind { return KindHelp }

// Text renders the requested help in the current language.
func (h *Help) Text() string {
	if h.For == KindHelp {
		return Usage()
	}
	return CommandHelp(h.For)
}

// Usage is the help text in the language in use.
func Usage() string { return i18n.T("usage") }

// Invocation contains the input and language observations from one argv walk.
type Invocation struct {
	command Command
	err     error
	first   languageScan
	parsed  string
}

// Command returns the checked input or its parse error.
func (i Invocation) Command() (Command, error) { return i.command, i.err }

// ExplicitLanguage is the first literal language spelling anywhere in argv.
func (i Invocation) ExplicitLanguage() string { return i.first.value }

// ParsedLanguage is the last language value accepted by the command grammar.
func (i Invocation) ParsedLanguage() string { return i.parsed }

// Parse reads argv without choosing a language.
func Parse(argv []string) (Command, error) { return Read(argv).Command() }

// ScanLang exposes the first literal language spelling, even past a point
// where command parsing would stop or treat the word as data.
func ScanLang(argv []string) string { return Read(argv).ExplicitLanguage() }

type languageScan struct {
	value   string
	found   bool
	pending bool
}

func (scan *languageScan) observe(word string) {
	if scan.pending {
		scan.value, scan.pending, scan.found = word, false, true
	}
	if scan.found {
		return
	}
	if word == "--lang" {
		scan.pending = true
	} else if value, ok := strings.CutPrefix(word, "--lang="); ok {
		scan.value, scan.found = value, true
	}
}

type suppliedFlag struct {
	flag  *Flag
	value flagValue
}

type arguments struct {
	argv  []string
	words []string
	flags []suppliedFlag
	last  map[*Flag]flagValue
}

func (a arguments) has(flag *Flag) bool {
	_, found := a.last[flag]
	return found
}

func startupTimeout(timeout int) int {
	return staffing.StartupTimeout(timeout)
}

type argumentReader struct {
	spec     *Spec
	args     arguments
	pending  *Flag
	verbatim bool
}

func (r *argumentReader) take(word string) error {
	if r.pending != nil {
		flag := r.pending
		r.pending = nil
		return r.save(flag, word)
	}
	if !r.verbatim && word == "--" {
		r.verbatim = true
		return nil
	}
	if r.verbatim || !strings.HasPrefix(word, "-") || word == "-" {
		r.args.words = append(r.args.words, word)
		return nil
	}
	name, value, joined := strings.Cut(strings.TrimLeft(word, "-"), "=")
	flag := lookupFlag(name)
	if flag == nil {
		return problem("error.unknown_option", word, r.spec.Name)
	}
	if flag.Value != nil && !joined {
		r.pending = flag
		return nil
	}
	return r.save(flag, value)
}

var errHelp = errors.New("help")

func (r *argumentReader) save(flag *Flag, value string) error {
	if flag == flagHelp {
		return errHelp
	}
	decoded, err := flag.decode(value)
	if err != nil {
		return err
	}
	r.args.flags = append(r.args.flags, suppliedFlag{flag, decoded})
	r.args.last[flag] = decoded
	return nil
}

// Read advances the command grammar and the literal language scan together.
// The latter keeps reading even if the command grammar already stopped.
func Read(argv []string) Invocation {
	var result Invocation
	if len(argv) == 0 {
		result.command = &Help{For: KindHelp}
		return result
	}
	reader := argumentReader{args: arguments{argv: argv, last: make(map[*Flag]flagValue)}}
	switch argv[0] {
	case "help", "-h", "--help":
		result.command = &Help{For: KindHelp}
	case "version", "--version":
		result.command = &Version{}
	default:
		reader.spec = specNamed(argv[0])
		if reader.spec == nil {
			result.err = problem("error.unknown_command", argv[0])
		}
	}
	result.first.observe(argv[0])
	for _, word := range argv[1:] {
		result.first.observe(word)
		if reader.spec != nil && result.err == nil && result.command == nil {
			result.err = reader.take(word)
			if errors.Is(result.err, errHelp) {
				result.command, result.err = &Help{For: reader.spec.Kind}, nil
			}
		}
	}
	if result.err != nil || result.command != nil {
		return result
	}
	if reader.pending != nil {
		result.err = problem("error.flag_needs_value", reader.pending.Name)
		return result
	}
	result.command, result.err = reader.spec.input(reader.args)
	result.parsed = reader.args.last[flagLang].text
	return result
}

// parseMessage delays formatting until the caller has selected the language.
type parseMessage struct {
	key  string
	args []any
	tail string
}

func problem(key string, args ...any) error {
	return parseMessage{key: key, args: args}
}

func (m parseMessage) Error() string {
	text := i18n.Tf(m.key, m.args...)
	if m.tail != "" {
		text += "\n" + i18n.T(m.tail)
	}
	return text
}
