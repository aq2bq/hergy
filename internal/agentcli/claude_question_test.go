package agentcli

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestClaudeReadyPrefersReportedState(t *testing.T) {
	driver := Lookup(agentkind.FromProfile("claude"))
	if got, err := driver.Ready("idle", func() (string, error) {
		t.Fatal("capture called with a Rex state")
		return "", nil
	}); got != "idle" || err != nil {
		t.Fatalf("Ready = %q, %v, want idle", got, err)
	}
	wantErr := errors.New("screen unavailable")
	if got, err := driver.Ready("", func() (string, error) { return "", wantErr }); got != "" || !errors.Is(err, wantErr) {
		t.Fatalf("Ready = %q, %v, want capture error", got, err)
	}
}
