package options

import (
	"testing"
)

func TestCommandWordsKeepTheirUnresolvedMeaning(t *testing.T) {
	for _, tc := range []struct {
		argv                   []string
		template, team, target string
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
		var template, team, target string
		switch input := o.(type) {
		case *Up:
			template = input.Template.String()
		case *Show:
			template = input.Template.String()
		case *Status:
			team = input.Instance.String()
		case *Down:
			target = input.Target.String()
		}
		if template != tc.template || team != tc.team || target != tc.target {
			t.Fatalf("%v: definition=%q team=%q target=%q", tc.argv, template, team, target)
		}
	}
}
