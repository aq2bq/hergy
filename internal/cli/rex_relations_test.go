package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexRelationCommands(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "review")
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", other, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Chdir(other)
	mustRun(t, "new", "review")

	studio := cliWindow(1, "studio", cliBlock(1, "studio-lead", "idle"))
	audit := cliWindow(2, "audit", cliBlock(2, "audit-lead", "idle"))
	design := cliWindow(3, "design", cliBlock(3, "design-lead", "idle"))
	worker := cliBlock(4, "studio-helper", "idle")
	workers := cliWindow(4, "worker:studio/helper", worker)
	registerCLIRun(t, f.proj, "studio", "review", studio, workers)
	registerCLIRun(t, other, "audit", "review", audit)
	registerCLIRun(t, other, "design", "review", design)
	if err := teststate.Hire("studio", teststate.Worker{Name: worker.Label, From: "lead"}); err != nil {
		t.Fatal(err)
	}
	placeCLIWindows(t, root, studio, audit, design, workers)

	reject := func(want string, args ...string) {
		t.Helper()
		if _, stderr, code := run(args...); code == 0 || !strings.Contains(stderr, want) {
			t.Fatalf("%v: exit %d, stderr %q, want %q", args, code, stderr, want)
		}
	}
	baselineText := mustRun(t, "status", "audit")
	baselineJSON := mustRun(t, "status", "audit", "--json")
	if strings.Contains(baselineJSON, "relations") {
		t.Fatalf("unlinked status has relations: %s", baselineJSON)
	}
	reject("--parent and --host cannot be used together", "up", "review", "--parent", "studio", "--session", "review", "--host", "elsewhere")
	reject("Choose exactly one", "link", "audit")
	reject("Choose exactly one", "link", "audit", "--parent", "studio", "--pair", "design")
	reject("is not a running team instance", "link", "audit", "--parent", "missing")

	t.Setenv("REX_BLOCK", worker.ID)
	reject("studio is not one of the two team instances", "link", "audit", "--pair", "design")
	mustRun(t, "link", "audit", "--parent", "studio")
	wantCLIContains(t, mustRun(t, "status", "audit"), "parent: studio\n")
	wantCLIContains(t, mustRun(t, "status"), "  child: audit\n")
	var status statusJSONInstance
	if err := json.Unmarshal([]byte(mustRun(t, "status", "audit", "--json")), &status); err != nil {
		t.Fatal(err)
	}
	if want := []statusRelationJSON{{Kind: "parent", Team: "studio"}}; !reflect.DeepEqual(status.Relations, want) {
		t.Fatalf("status relations = %v, want %v", status.Relations, want)
	}

	t.Setenv("REX_BLOCK", design.Blocks[0].ID)
	reject("design cannot start a child of studio", "up", "review", "--as", "inspection", "--parent", "studio")
	reject("design is not one of the two team instances", "unlink", "audit", "studio")
	t.Setenv("REX_BLOCK", worker.ID)
	mustRun(t, "unlink", "studio", "audit")
	reject("These team instances have no relation", "unlink", "studio", "audit")
	if got := mustRun(t, "status", "audit"); got != baselineText {
		t.Fatalf("unlink did not restore status text: %s", got)
	}
	if got := mustRun(t, "status", "audit", "--json"); got != baselineJSON {
		t.Fatalf("unlink did not restore status JSON: %s", got)
	}

	cliRexCaller(t, root)
	mustRun(t, "link", "audit", "--pair", "studio")
	wantCLIContains(t, mustRun(t, "status", "audit"), "pair: studio\n")
	onlyCLIRexReads(t, root)
	mustRun(t, "down", "studio")
	if got := mustRun(t, "status", "audit", "--json"); got != baselineJSON {
		t.Fatalf("down did not restore survivor status: %s", got)
	}
	if _, err := os.Stat(filepath.Join(root, audit.Blocks[0].ID)); err != nil {
		t.Fatalf("down affected the other team's pane: %v", err)
	}
}

func TestRexRelationCallerRegistrationReadFailure(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "review")
	studio := cliWindow(1, "studio", cliBlock(1, "studio-lead", "idle"))
	audit := cliWindow(2, "audit", cliBlock(2, "audit-lead", "idle"))
	registerCLIRun(t, f.proj, "studio", "review", studio)
	registerCLIRun(t, f.proj, "audit", "review", audit)
	placeCLIWindows(t, root, studio, audit)
	cliRexCaller(t, root)
	writeFile(t, filepath.Join(f.state, "hergy", "teams", "design.json"), "{")

	if _, stderr, code := run("link", "audit", "--pair", "studio"); code == 0 || !strings.Contains(stderr, "unexpected end of JSON") {
		t.Fatalf("corrupt caller inventory did not stop link: exit %d, %q", code, stderr)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	relations, err := store.Relations()
	if err != nil || len(relations.All()) != 0 {
		t.Fatalf("relations changed after caller read failure: %v, %v", relations.All(), err)
	}
}

func TestRexParentDownNamesTheRemainingChildren(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "review")
	studio := cliWindow(1, "studio", cliBlock(1, "studio-lead", "idle"))
	audit := cliWindow(2, "audit", cliBlock(2, "audit-lead", "idle"))
	registerCLIRun(t, f.proj, "studio", "review", studio)
	registerCLIRun(t, f.proj, "audit", "review", audit)
	placeCLIWindows(t, root, studio, audit)
	cliRexCaller(t, root)
	mustRun(t, "link", "audit", "--parent", "studio")
	wantCLIContains(t, mustRun(t, "down", "studio"), "Child team instances still running: audit\n")
	got := mustRun(t, "status", "audit")
	if strings.Contains(got, "parent: studio") {
		t.Fatalf("down left a relation to the stopped parent: %s", got)
	}
	if _, err := os.Stat(filepath.Join(root, audit.Blocks[0].ID)); err != nil {
		t.Fatalf("down affected the child pane: %v", err)
	}
}
