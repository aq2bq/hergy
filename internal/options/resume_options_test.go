package options

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestUpParsesRepeatableResumeChoices(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	opts, err := Parse([]string{"up", "demo", "--resume", "--resume-from", "lead=id-old", "--fresh", "builder", "--resume-from=review=other"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.(*Up).Resume {
		t.Fatal("resume selection lost")
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"up", "demo", "--fresh", "lead"}, "--fresh needs --resume"},
		{[]string{"up", "demo", "--resume-from", "lead=id-old"}, "--resume-from needs --resume"},
		{[]string{"up", "demo", "--resume", "--resume-from", "lead="}, "--resume-from needs a value; write the value after the option"},
	} {
		if _, err := Parse(tc.args); err == nil || err.Error() != tc.want {
			t.Errorf("Parse(%q) = %v, want %q", tc.args, err, tc.want)
		}
	}
}
