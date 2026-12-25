package status

import (
	"fmt"
	"os"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// TestMain loads the messages, so the lines a test reads are the ones a person
// sees.
func TestMain(m *testing.M) {
	if err := i18n.Init(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// TestRowText: one row prints its live state, "not running" when no agent is
// live, and the worker mark on a hired worker.
func TestRowText(t *testing.T) {
	cases := []struct {
		name string
		row  turntaking.StatusLine
		want string
	}{
		{"live", turntaking.StatusLine{Name: "a", Report: "working", Live: true}, "working"},
		{"idle", turntaking.StatusLine{Name: "a", Report: "idle", Live: true}, "idle"},
		{"absent", turntaking.StatusLine{Name: "a", Mark: turntaking.StatusAbsent}, "not running"},
		{"blocked", turntaking.StatusLine{Name: "a", Report: "blocked", Live: true, Mark: turntaking.StatusPermission}, "blocked (waiting for permission)"},
		{"working unchanged", turntaking.StatusLine{Name: "a", Report: "working", Live: true, Mark: turntaking.StatusUnchanged, UnchangedMinutes: new(7)}, "working (unchanged for 7 min)"},
		{"live worker", turntaking.StatusLine{Name: "w", Report: "blocked", Live: true, Worker: true, Mark: turntaking.StatusPermission}, "blocked (waiting for permission) (worker)"},
		{"absent worker", turntaking.StatusLine{Name: "w", Worker: true, Mark: turntaking.StatusAbsent}, "not running (worker)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := rowOf(c.row).Text(); got != c.want {
				t.Fatalf("Text() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestStatusWordsStayEnglish: status wording stays English when agents read Japanese.
func TestStatusWordsStayEnglish(t *testing.T) {
	t.Cleanup(func() { _ = i18n.Use(i18n.Fallback) })
	if err := i18n.Use("ja"); err != nil {
		t.Fatal(err)
	}
	if got, want := rowOf(turntaking.StatusLine{Name: "b", Mark: turntaking.StatusAbsent}).Text(), "not running"; got != want {
		t.Fatalf("absent text with ja configured = %q, want %q", got, want)
	}
	if got, want := rowOf(turntaking.StatusLine{Name: "a", Report: "blocked", Live: true, Mark: turntaking.StatusPermission}).Text(), "blocked (waiting for permission)"; got != want {
		t.Fatalf("blocked text with ja configured = %q, want %q", got, want)
	}
	if got, want := rowOf(turntaking.StatusLine{Name: "a", Report: "working", Live: true, Mark: turntaking.StatusUnchanged, UnchangedMinutes: new(9)}).Text(), "working (unchanged for 9 min)"; got != want {
		t.Fatalf("unchanged text with ja configured = %q, want %q", got, want)
	}
}
