package options

import (
	"testing"
)

func TestCommandWordsKeepTheirUnresolvedMeaning(t *testing.T) {
	for _, tc := range []struct {
		argv                     []string
		definition, team, target string
	}{
		{[]string{"up", "Upper"}, "Upper", "", ""},
		{[]string{"show", "Upper"}, "Upper", "", ""},
		{[]string{"status", "Upper"}, "", "Upper", ""},
		{[]string{"down", "Upper-1"}, "", "", "Upper-1"},
	} {
		o, err := Parse(tc.argv)
		if err != nil {
			t.Fatalf("%v: %v", tc.argv, err)
		}
		var definition, team, target string
		switch input := o.(type) {
		case *Up:
			definition = input.Definition.String()
		case *Show:
			definition = input.Definition.String()
		case *Status:
			team = input.Team.String()
		case *Down:
			target = input.Target.String()
		}
		if definition != tc.definition || team != tc.team || target != tc.target {
			t.Fatalf("%v: definition=%q team=%q target=%q", tc.argv, definition, team, target)
		}
	}
}
