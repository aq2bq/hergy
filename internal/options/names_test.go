package options

import "testing"

func TestCommandWordsKeepTheirUnresolvedMeaning(t *testing.T) {
	for _, tc := range []struct {
		argv []string
		want string
		read func(Command) string
	}{
		{[]string{"up", "Upper"}, "Upper", func(c Command) string { return c.(*Up).Template.String() }},
		{[]string{"show", "Upper"}, "Upper", func(c Command) string { return c.(*Show).Template.String() }},
		{[]string{"status", "Upper"}, "Upper", func(c Command) string { return c.(*Status).Instance.String() }},
		{[]string{"down", "Upper-1"}, "Upper-1", func(c Command) string { return c.(*Down).Target.String() }},
	} {
		t.Run(tc.argv[0], func(t *testing.T) {
			input, err := Parse(tc.argv)
			if err != nil {
				t.Fatal(err)
			}
			if got := tc.read(input); got != tc.want {
				t.Errorf("Parse(%v) selected %q, want %q", tc.argv, got, tc.want)
			}
		})
	}
}
