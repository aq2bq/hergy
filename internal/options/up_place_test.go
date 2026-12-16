package options

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestUpRejectsIncompatibleDestinations(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"both places", []string{"--session", "trial", "--workspace", "elsewhere"}, "--session and --workspace cannot be used together"},
		{"host alone", []string{"--host", "lab"}, "--host needs --session"},
		{"host with workspace", []string{"--host", "lab", "--workspace", "trial"}, "--host needs --session"},
		{"empty label", []string{"--session="}, "--session needs a value; write the value after the option"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(append([]string{"up"}, tc.args...))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("Parse: %v, want %q", err, tc.want)
			}
		})
	}
}
