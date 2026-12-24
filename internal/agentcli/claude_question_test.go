package agentcli

import (
	"errors"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestClaudeReadyPrefersReportedState(t *testing.T) {
	driver := Lookup(agentkind.FromProfile("claude"))
	if got, err := driver.Ready(rexclient.StatusIdle, func() (string, error) {
		t.Fatal("capture called with a Rex state")
		return "", nil
	}); got != rexclient.StatusIdle || err != nil {
		t.Fatalf("Ready = %v, %v, want idle", got, err)
	}
	wantErr := errors.New("screen unavailable")
	if got, err := driver.Ready(rexclient.StatusAbsent, func() (string, error) { return "", wantErr }); got != rexclient.StatusAbsent || !errors.Is(err, wantErr) {
		t.Fatalf("Ready = %v, %v, want capture error", got, err)
	}
}
