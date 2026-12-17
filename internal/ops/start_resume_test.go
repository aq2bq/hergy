package ops

import (
	"slices"
	"testing"

	"github.com/aq2bq/hergy/internal/options"
)

func TestRexUpForwardsResumeSelections(t *testing.T) {
	in := StartInput{Resume: true, ResumeOverrides: []options.ResumeOverride{
		{Member: "lead", ID: "native-session"},
		{Member: "builder"},
	}, TimeoutSpecified: true, Timeout: 5000}
	want := []string{"hergy", "up", "demo", "--as", "alias", "--resume", "--resume-from", "lead=native-session", "--fresh", "builder", "--timeout", "5000"}
	if got := rexUpCommand("hergy", "demo", "alias", "", in); !slices.Equal(got, want) {
		t.Fatalf("remote argv = %q, want %q", got, want)
	}
}
