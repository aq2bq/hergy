package cli

import (
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/web"
)

func TestRexApplyNamesAStartWithAnEmptyChangesList(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	read := app.NewReader(app.ReaderInput{Env: serveEnv(t), Context: t.Context()})
	defer read.Close()
	out := web.ApplyDTO(read.Apply(t.Context()))
	if out.Count == 0 || len(out.Instances) != 1 {
		t.Fatalf("apply plan has no pending start: %+v", out)
	}
	for _, member := range out.Instances[0].Members {
		if member.Name != "demo-builder" {
			continue
		}
		data, err := json.Marshal(member)
		if err != nil {
			t.Fatal(err)
		}
		wantCLIContains(t, string(data), `"how":"start"`, `"changes":[]`)
		onlyCLIRexReads(t, root)
		return
	}
	t.Fatalf("apply plan did not name the missing member: %+v", out)
}
