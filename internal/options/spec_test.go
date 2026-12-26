package options

import (
	"slices"
	"sort"
	"testing"
)

// validValue is a value each flag that takes one accepts, so a test can ask
// "does the command take this flag" without tripping on the value.
var validValue = map[string]string{
	"as": "alpha", "fresh": "lead", "resume-from": "lead=conversation", "dir": ".", "team": "t", "profile": "p", "purpose": "x",
	"session": "start", "host": "lab", "workspace": "start", "task": "t", "from": "m", "lang": "en", "timeout": "5000", "port": "8787", "run": "1", "parent": "studio", "pair": "audit",
}

// flagArgs writes a flag the way the command line does: the switch alone, or
// with a value.
func flagArgs(f *Flag) []string {
	if f.Value == nil {
		return []string{"--" + f.Name}
	}
	return []string{"--" + f.Name, validValue[f.Name]}
}

// argvOf fills the required flags and one alternative, excluding skip.
func argvOf(s *Spec, n int, skip *Flag) []string {
	argv := argvWithoutChoice(s, n, skip)
	for _, flag := range s.oneOf {
		if flag != skip {
			return append(argv, flagArgs(flag)...)
		}
	}
	return argv
}

func argvWithoutChoice(s *Spec, n int, skip *Flag) []string {
	argv := []string{s.Name}
	for i := range n {
		if i < len(s.Args) && len(s.Args[i].Choices) > 0 {
			argv = append(argv, s.Args[i].Choices[0])
			continue
		}
		// A word the command is typed with (projects add) is that word.
		if i < len(s.Args) && s.Args[i].Word {
			argv = append(argv, s.Args[i].Name["en"])
			continue
		}
		argv = append(argv, "arg")
	}
	for _, u := range s.Flags {
		if u.Required && u.Flag != skip {
			argv = append(argv, flagArgs(u.Flag)...)
		}
	}
	return argv
}

func accepts(s *Spec, f *Flag) bool {
	for _, list := range [][]Use{s.Flags, common} {
		for _, u := range list {
			if u.Flag == f {
				return true
			}
		}
	}
	return false
}

// TestParserAcceptsExactlyTheTable: for every command and every flag hergy
// reads, the parser takes the flag when the command's row lists it (or it is
// --lang or --help), and refuses it otherwise.
func TestParserAcceptsExactlyTheTable(t *testing.T) {
	for i := range specs {
		s := &specs[i]
		if s.Bare {
			continue
		}
		for _, f := range allFlags {
			if f == flagHelp {
				continue // it stops the parse and prints the command's help: the help tests cover it
			}
			n := len(s.Args)
			for _, a := range s.Args {
				if a.Or == f {
					n-- // --all stands in for <member>; the two together are an error
				}
			}
			base := argvOf(s, n, nil)
			if slices.Contains(s.oneOf, f) {
				base = argvWithoutChoice(s, n, nil)
			}
			argv := append(base, flagArgs(f)...)
			if f == flagJSON && accepts(s, flagDry) {
				argv = append(argv, "--dry") // --json is an error without --dry
			}
			if f == flagHost && accepts(s, flagSession) {
				argv = append(argv, flagArgs(flagSession)...)
			}
			if (f == flagFresh || f == flagResumeFrom) && accepts(s, flagResume) {
				argv = append(argv, "--resume")
			}
			_, err := Parse(argv)
			if want := accepts(s, f); want && err != nil {
				t.Errorf("hergy %s --%s: the table lists it, but Parse refuses it: %v", s.Name, f.Name, err)
			} else if !want && err == nil {
				t.Errorf("hergy %s --%s: the table does not list it, but Parse accepts it", s.Name, f.Name)
			}
		}
	}
}

// TestPositionalsMatchTable: the parser counts positional arguments in a branch
// of its own, with an error message for each command. The count agrees with the
// Args of the table: all of them are taken, one more is refused, a required one
// cannot be left out, and an optional one can.
func TestPositionalsMatchTable(t *testing.T) {
	for i := range specs {
		s := &specs[i]
		if s.Bare {
			continue
		}
		required := 0
		var or *Arg
		for j := range s.Args {
			switch {
			case s.Args[j].Or != nil:
				or = &s.Args[j]
			case !s.Args[j].Optional:
				required++
			}
		}
		if _, err := Parse(argvOf(s, len(s.Args), nil)); err != nil {
			t.Errorf("hergy %s with all %d positional argument(s) of the table: %v", s.Name, len(s.Args), err)
		}
		if !s.Variadic {
			if _, err := Parse(argvOf(s, len(s.Args)+1, nil)); err == nil {
				t.Errorf("hergy %s has %d positional argument(s) in the table, but Parse accepts one more", s.Name, len(s.Args))
			}
		}
		if required > 0 {
			if _, err := Parse(argvOf(s, required-1, nil)); err == nil {
				t.Errorf("hergy %s requires %d positional argument(s) in the table, but Parse accepts %d", s.Name, required, required-1)
			}
		}
		if or == nil {
			if _, err := Parse(argvOf(s, required, nil)); err != nil {
				t.Errorf("hergy %s requires only %d positional argument(s) in the table, but Parse refuses that many: %v", s.Name, required, err)
			}
			continue
		}
		if _, err := Parse(argvOf(s, required, nil)); err == nil {
			t.Errorf("hergy %s needs <%s> or --%s in the table, but Parse accepts neither", s.Name, or.Name["en"], or.Or.Name)
		}
		if _, err := Parse(append(argvOf(s, required, nil), flagArgs(or.Or)...)); err != nil {
			t.Errorf("hergy %s --%s stands in for <%s> in the table, but Parse refuses it: %v", s.Name, or.Or.Name, or.Name["en"], err)
		}
	}
}

// TestRequiredFlagsMatchTable: a flag the table marks required is one the
// command cannot run without, and every other flag it can.
func TestRequiredFlagsMatchTable(t *testing.T) {
	for i := range specs {
		s := &specs[i]
		if s.Bare {
			continue
		}
		for _, u := range s.Flags {
			_, err := Parse(argvOf(s, len(s.Args), u.Flag))
			if u.Required && err == nil {
				t.Errorf("hergy %s: the table requires --%s, but Parse runs without it", s.Name, u.Flag.Name)
			}
			if !u.Required && err != nil {
				t.Errorf("hergy %s: the table does not require --%s, but Parse refuses the command without it: %v", s.Name, u.Flag.Name, err)
			}
		}
	}
}

func TestRequiredAlternativesMatchTable(t *testing.T) {
	for i := range specs {
		s := &specs[i]
		if len(s.oneOf) == 0 {
			continue
		}
		base := argvWithoutChoice(s, len(s.Args), nil)
		if _, err := Parse(base); err == nil {
			t.Errorf("hergy %s accepts none of the required alternatives", s.Name)
		}
		var combined []string
		for _, flag := range s.oneOf {
			combined = append(combined, flagArgs(flag)...)
		}
		if _, err := Parse(append(base, combined...)); err == nil {
			t.Errorf("hergy %s accepts all of the required alternatives", s.Name)
		}
	}
}

// Flags returns the flags one command accepts, --lang and --help included: the
// names the parser lets through. A cheatsheet test checks it names every flag.
// The names are the long spellings, without the leading dashes, sorted.
func Flags(command string) []string {
	s := specNamed(command)
	if s == nil || s.Bare {
		return nil
	}
	out := OwnFlags(command)
	for _, u := range common {
		out = append(out, u.Flag.Name)
	}
	sort.Strings(out)
	return out
}

// OwnFlags returns the flags that belong to one command, without the --lang
// and --help every command has. It is what the command's own line in a
// cheatsheet has to name.
func OwnFlags(command string) []string {
	s := specNamed(command)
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
