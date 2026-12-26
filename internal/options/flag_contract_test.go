package options

import (
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestEveryOwnFlagReachesTheCheckedCommand(t *testing.T) {
	for i := range specs {
		spec := &specs[i]
		t.Run(spec.Name, func(t *testing.T) {
			for _, use := range spec.Flags {
				t.Run(use.Flag.Name, func(t *testing.T) {
					before, after := flagContractLines(spec, use)
					without := checkedInput(t, before)
					with := checkedInput(t, after)
					if reflect.DeepEqual(without, with) {
						t.Errorf("the checked input did not change from %q to %q", before, after)
					}
				})
			}
		})
	}
}

func flagContractLines(spec *Spec, use Use) (before, after []string) {
	flag := use.Flag
	if slices.Contains(spec.oneOf, flag) {
		base := argvWithoutChoice(spec, len(spec.Args), nil)
		return append(slices.Clone(base), "--"+flag.Name, "previous"), append(base, flagArgs(flag)...)
	}
	if use.Required {
		base := argvOf(spec, len(spec.Args), flag)
		return append(append([]string(nil), base...), "--"+flag.Name, "previous"), append(base, flagArgs(flag)...)
	}
	count := len(spec.Args)
	var companions []string
	switch flag {
	case flagAll:
		count-- // --all takes the place of the member word.
	case flagJSON:
		if spec.accepts(flagDry) {
			companions = append(companions, "--dry")
		}
	case flagHost:
		companions = flagArgs(flagSession)
	case flagFresh, flagResumeFrom:
		companions = []string{"--resume"}
	}
	before = append(argvOf(spec, len(spec.Args), nil), companions...)
	after = append(argvOf(spec, count, nil), companions...)
	value := flagArgs(flag)
	if flag == flagPort {
		value = []string{"--port", strconv.Itoa(DefaultPort - 1)}
	}
	return before, append(after, value...)
}

func checkedInput(t *testing.T, argv []string) Command {
	t.Helper()
	got, err := Parse(argv)
	if err != nil {
		t.Fatalf("Parse(%q): %v", argv, err)
	}
	if up, ok := got.(*Up); ok {
		up.Argv = nil // Retaining raw argv alone does not bind a flag.
	}
	return got
}

func TestFlagRulesCoverTheSpecsThatAcceptThoseFlags(t *testing.T) {
	useLanguage(t, i18n.English)
	for i := range specs {
		spec := &specs[i]
		t.Run(spec.Name, func(t *testing.T) {
			if spec.accepts(flagJSON) && spec.accepts(flagDry) {
				wantFlagError(t, spec, []string{"--json"}, i18n.T("error.json_needs_dry"))
			}
			if spec.accepts(flagTimeout) {
				wantFlagError(t, spec, []string{"--timeout", "1"}, i18n.Tf("error.timeout_range", minTimeoutMS, maxTimeoutMS))
			}
			if spec.accepts(flagPort) {
				wantFlagError(t, spec, []string{"--port", "-1"}, i18n.Tf("error.port_range", maxPort))
			}
		})
	}
}

func wantFlagError(t *testing.T, spec *Spec, flags []string, want string) {
	t.Helper()
	argv := append(argvOf(spec, len(spec.Args), nil), flags...)
	_, err := Parse(argv)
	if err == nil || err.Error() != want {
		t.Errorf("Parse(%q) error = %v, want %q", argv, err, want)
	}
}
