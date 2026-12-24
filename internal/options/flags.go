package options

import (
	"strconv"

	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/words"
)

// Text is a sentence keyed by language.
type Text = words.Text

// Flag holds the spellings and value grammar shared by parsing and help.
// A command's Spec binds the decoded value to its own input.
type Flag struct {
	Name  string
	Short string
	Alias []string
	Value Text
	read  func(string) (flagValue, error)
}

func (f *Flag) names() []string {
	names := []string{f.Name}
	if f.Short != "" {
		names = append(names, f.Short)
	}
	return append(names, f.Alias...)
}

type flagValue struct {
	text   string
	number int
	resume startrequest.ResumeOverride
}

func (f *Flag) decode(raw string) (flagValue, error) {
	if f.read != nil {
		return f.read(raw)
	}
	return flagValue{text: raw}, nil
}

func integer(label string, positive bool) func(string) (flagValue, error) {
	return func(raw string) (flagValue, error) {
		n, err := strconv.Atoi(raw)
		if positive && (err != nil || n < 1) {
			return flagValue{}, problem(label)
		}
		if err != nil {
			return flagValue{}, problem(label, raw)
		}
		return flagValue{number: n}, nil
	}
}

var (
	flagDry     = &Flag{Name: "dry", Alias: []string{"dry-run"}}
	flagJSON    = &Flag{Name: "json"}
	flagAll     = &Flag{Name: "all"}
	flagDir     = &Flag{Name: "dir", Short: "C", Value: words.Label("value.dir")}
	flagTeam    = &Flag{Name: "team", Value: words.Label("value.team")}
	flagFrom    = &Flag{Name: "from", Value: words.Label("value.member")}
	flagTimeout = &Flag{Name: "timeout", Value: words.Label("value.timeout"), read: integer("error.timeout_not_int", false)}
	flagLang    = &Flag{Name: "lang", Value: words.Label("value.lang")}
	flagHelp    = &Flag{Name: "help", Short: "h"}

	// Keep the retired spellings and their arity, so their old diagnostics
	// still take precedence over ordinary permission checks.
	flagGlobal  = &Flag{Name: "global"}
	flagLocal   = &Flag{Name: "local"}
	flagProfile = &Flag{Name: "profile", Value: words.Label("value.profile")}
)

var allFlags = commandFlags()

func commandFlags() []*Flag {
	flags := []*Flag{flagGlobal, flagLocal, flagProfile}
	seen := map[*Flag]bool{flagGlobal: true, flagLocal: true, flagProfile: true}
	add := func(uses []Use) {
		for _, use := range uses {
			if !seen[use.Flag] {
				seen[use.Flag] = true
				flags = append(flags, use.Flag)
			}
		}
	}
	add(common)
	for _, spec := range specs {
		add(spec.Flags)
	}
	return flags
}

var flagsByName = func() map[string]*Flag {
	flags := make(map[string]*Flag)
	for _, flag := range allFlags {
		for _, name := range flag.names() {
			flags[name] = flag
		}
	}
	return flags
}()

func lookupFlag(name string) *Flag { return flagsByName[name] }
