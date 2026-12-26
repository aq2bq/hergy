package statefile

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
)

const legacyOutcomeFields = `"backend":"rex","generation":"launch","team":"demo","definition":"","project":"","layer":"","team_yaml":"","workspace":{"id":"","label":""},"started_at":"0001-01-01T00:00:00Z","executable":"","lang":"","members":null,"worker_definitions":null,"workers":null`

func TestStartupAndBootstrapKeepTheirSavedValues(t *testing.T) {
	for _, tc := range []struct {
		startup staffing.StartupResult
		receipt staffing.ReceiptResult
		saved   string
	}{
		{staffing.StartupComplete, staffing.ReceiptConfirmed, `,"startup":"complete","bootstrap":[{"member":"member","invocation":"run","pane":"pane","result":"confirmed"}]`},
		{staffing.StartupPartial, staffing.ReceiptUnconfirmed, `,"startup":"partial","bootstrap":[{"member":"member","invocation":"run","pane":"pane","result":"unconfirmed"}]`},
		{staffing.StartupCancelled, staffing.ReceiptRefused, `,"startup":"cancelled","bootstrap":[{"member":"member","invocation":"run","pane":"pane","result":"refused"}]`},
		{"", "", `,"bootstrap":[{"member":"member","invocation":"run","pane":"pane","result":""}]`},
		{"future-startup", "future-receipt", `,"startup":"future-startup","bootstrap":[{"member":"member","invocation":"run","pane":"pane","result":"future-receipt"}]`},
	} {
		outcome := staffing.PromptOutcome{
			Agent:  staffing.AgentRef{Member: staffing.MemberRef{Launch: "launch", Name: "member"}, ID: "run", Pane: "pane"},
			Result: tc.receipt,
		}
		raw := fileWithOutcomes(tc.saved)
		l := staffing.Restore(staffing.Registration{Ref: "launch", Instance: "demo", Startup: tc.startup, Bootstrap: []staffing.PromptOutcome{outcome}})
		assertOutcomeBytes(t, l, raw)
		restored := readOutcomeFile(t, raw)
		got := restored.Registration()
		if got.Startup != tc.startup || len(got.Bootstrap) != 1 || got.Bootstrap[0] != outcome {
			t.Fatalf("startup or bootstrap changed while reading %s: %+v", tc.saved, got)
		}
		assertOutcomeBytes(t, restored, raw)
	}
}

func TestReplacementStagesKeepTheirSavedValuesAndOldPaneOwnership(t *testing.T) {
	for value := range 256 {
		stage := staffing.ReplacementStage(value)
		switch value {
		case 1:
			stage = staffing.ReplacingPane
		case 2:
			stage = staffing.CleanupPending
		case 3:
			stage = staffing.Replaced
		}
		raw := fileWithOutcomes(`,"replacements":{"member":{"previous":{"id":"first","label":"member","kind":"","block_id":"old"},"request":"next","stage":` + strconv.Itoa(value) + `}}`)
		replacement := staffing.Replacement{Previous: staffing.Invocation{ID: "first", Label: "member", Pane: "old"}, Request: "next", Stage: stage}
		l := staffing.Restore(staffing.Registration{Ref: "launch", Instance: "demo", Replacements: map[string]staffing.Replacement{"member": replacement}})
		assertOutcomeBytes(t, l, raw)
		restored := readOutcomeFile(t, raw)
		if got := restored.Registration().Replacements["member"]; got != replacement {
			t.Fatalf("stage %d read as %+v, want %+v", value, got, replacement)
		}
		panes := restored.OwnedInvocations()
		keepsOld := value == 1 || value == 2
		if (len(panes) == 1) != keepsOld || (keepsOld && panes[0].Pane != "old") {
			t.Fatalf("stage %d owns %+v, keep old = %t", value, panes, keepsOld)
		}
		assertOutcomeBytes(t, restored, raw)
	}
}

func fileWithOutcomes(fields string) []byte {
	return []byte(`{` + legacyOutcomeFields + `,"staffing":{` + legacyOutcomeFields + fields + `}}`)
}

func readOutcomeFile(t *testing.T, raw []byte) *staffing.Launch {
	t.Helper()
	l, active, err := Read(raw)
	if err != nil || !active {
		t.Fatalf("read registration: %v, active=%t", err, active)
	}
	return l
}

func assertOutcomeBytes(t *testing.T, l *staffing.Launch, want []byte) {
	t.Helper()
	got, err := json.Marshal(FromLaunch(l))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("registration = %s, err=%v\nwant         = %s", got, err, want)
	}
}
