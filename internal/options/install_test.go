package options

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestInstallInput(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		rex  bool
		dry  bool
		bad  bool
	}{
		{name: "list"},
		{name: "apply", args: []string{"rex"}, rex: true},
		{name: "preview", args: []string{"rex", "--dry"}, rex: true, dry: true},
		{name: "unknown target", args: []string{"unknown"}, bad: true},
		{name: "list cannot preview", args: []string{"--dry"}, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(append([]string{"install"}, tc.args...))
			if tc.bad {
				const want = "Use hergy install or hergy install rex [--dry]"
				if err == nil || err.Error() != want {
					t.Fatalf("Parse error = %v, want %q", err, want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if input := got.(*Install); got.kind() != KindInstall || (input.Target == InstallRex) != tc.rex || input.Dry != tc.dry {
				t.Errorf("install input = %+v, want Rex %t and dry %t", got, tc.rex, tc.dry)
			}
		})
	}
}
