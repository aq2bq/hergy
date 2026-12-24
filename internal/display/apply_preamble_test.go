package display

import (
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TestPreambleSaysWhatChangedAndWhatToDo: a send with changes is headed with the
// reason, each change, and the words that make the text the new bootstrap prompt
// without restarting the work. A send with no change gets no preamble.
func TestPreambleSaysWhatChangedAndWhatToDo(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	if got := Preamble(nil); got != "" {
		t.Errorf("a send with no change is headed with %q, want nothing", got)
	}
	got := Preamble([]DeliveryChange{{Kind: staffing.DocumentChanged, Handed: "L1 を直した"}, {Kind: staffing.RosterChanged, Handed: "名簿が変わった"}})
	for _, want := range []string{
		string(i18n.Handed("apply.preamble_lead")),
		"- L1 を直した",
		"- 名簿が変わった",
		string(i18n.Handed("apply.preamble_close")),
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("preamble = %q, want %q", got, want)
		}
	}
}
