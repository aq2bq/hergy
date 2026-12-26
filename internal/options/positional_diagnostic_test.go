package options

import (
	"regexp"
	"testing"
)

func TestPositionalDiagnosticsNameTheirCommand(t *testing.T) {
	useLanguage(t, "en")
	mention := regexp.MustCompile(`\bhergy ([a-z][a-z0-9-]*)\b`)
	for i := range specs {
		s := &specs[i]
		t.Run(s.Name, func(t *testing.T) {
			for n := 0; n <= len(s.Args)+1; n++ {
				argv := argvOf(s, n, nil)
				_, err := Parse(argv)
				if err == nil {
					continue
				}
				commands := mention.FindAllStringSubmatch(err.Error(), -1)
				if !s.Bare && len(s.Args) == 0 && n > 0 && len(commands) == 0 {
					t.Errorf("Parse(%q): positional diagnostic does not name %s: %v", argv, s.Name, err)
				}
				for _, command := range commands {
					if command[1] != s.Name {
						t.Errorf("Parse(%q): diagnostic names hergy %s: %v", argv, command[1], err)
					}
				}
			}
		})
	}
}
