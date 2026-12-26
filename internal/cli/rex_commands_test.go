package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestRexRefreshAndRepromptDryEndWithNext(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "alias", cliBlock(1, "alias-lead", "idle"), cliBlock(2, "alias-builder", "idle"))
	registerCLIRun(t, f.proj, "alias", "demo", window)
	placeCLIWindows(t, root, window)
	for _, command := range []string{"refresh", "reprompt"} {
		for _, member := range []string{"lead", "--all"} {
			got := mustRun(t, command, member, "--team", "alias", "--dry")
			want := "next: " + command + " " + member + " --team alias\n"
			if !strings.HasSuffix(got, want) {
				t.Errorf("%s %s did not end with %q:\n%s", command, member, want, got)
			}
		}
	}
	onlyCLIRexReads(t, root)
}

func TestRexDownDryPrintsWhatItWouldClose(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	lead, builder := cliBlock(1, "demo-lead", "idle"), cliBlock(2, "demo-builder", "idle")
	window := cliWindow(1, "demo", lead, builder)
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	out := mustRun(t, "down", "demo", "--dry")
	wantCLIContains(t, out, "team instance: demo\n", "team.yaml: .hergy/teams/demo/team.yaml",
		"demo-lead: would close (pane "+lead.ID+")", "demo-builder: would close (pane "+builder.ID+")",
		"would close: 2", "would skip: 0", "next: down demo")
	onlyCLIRexReads(t, root)
}

func TestRexDownDryWithNoRemainingBlocksHasNoNext(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	registerCLIRun(t, f.proj, "demo", "demo")
	out := mustRun(t, "down", "demo", "--dry")
	wantCLIContains(t, out, "nothing to close")
	if strings.Contains(out, "next:") {
		t.Errorf("down offered a next step without any block:\n%s", out)
	}
	onlyCLIRexReads(t, root)
}

func TestRexDownOnlyClosesTheNamedRun(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	alphaLead, betaLead := cliBlock(1, "alpha-lead", "idle"), cliBlock(2, "beta-lead", "idle")
	alpha, beta := cliWindow(1, "alpha", alphaLead), cliWindow(2, "beta", betaLead)
	registerCLIRun(t, f.proj, "alpha", "demo", alpha)
	registerCLIRun(t, f.proj, "beta", "demo", beta)
	placeCLIWindows(t, root, alpha, beta)
	t.Setenv("REX_BLOCK", betaLead.ID)

	out := mustRun(t, "down", "alpha", "-C", f.proj)
	wantCLIContains(t, out, "alpha-lead: closing", "closed: 1", "hergy up demo --as alpha --resume")
	if strings.Contains(out, "beta-") || strings.Contains(out, "role file:") || strings.Contains(out, "member:") {
		t.Errorf("down printed another member or per-member provenance:\n%s", out)
	}
	wantLines(t, readFile(t, filepath.Join(root, "calls")), "close "+alphaLead.ID)
	wantCLIContains(t, mustRun(t, "status", "beta"), "beta-lead: idle")
}

func TestRexCommandsRefuseAnUnregisteredTarget(t *testing.T) {
	f, root := newCLIRex(t)
	workersProject(t, f)
	block := cliBlock(1, "dev-lead", "idle")
	placeCLIWindows(t, root, cliWindow(1, "dev", block))
	t.Setenv("REX_BLOCK", block.ID)
	out, stderr, code := run("down", "dev")
	if code == 0 || out != "" {
		t.Fatalf("down accepted an unregistered window: exit %d, stdout %q", code, out)
	}
	wantCLIContains(t, stderr, "neither a running team instance nor a worker", "hergy status", "next: status")
	_, stderr, code = run("hire", "helper", "--team", "dev", "--purpose", "調査", "--task", "read")
	if code == 0 {
		t.Fatal("hire accepted an unregistered window")
	}
	wantCLIContains(t, stderr, "dev", "running")
	cliRexCaller(t, root)
	_, stderr, code = run("up", "dev")
	if code == 0 {
		t.Fatal("up took over the unregistered partial team")
	}
	wantCLIContains(t, stderr, "dev-lead")
	if _, err := os.Stat(filepath.Join(f.state, "hergy", "teams", "dev.json")); !os.IsNotExist(err) {
		t.Errorf("the refused up registered a run: %v", err)
	}

	onlyCLIRexReads(t, root)
}

func TestRexUpStopsOnABrokenTurnGraph(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	team := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	before, _, _ := strings.Cut(readFile(t, team), "turns:")
	writeFile(t, team, before)
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	for _, args := range [][]string{
		{"up", "demo", "--dry"},
		{"refresh", "lead", "--team", "demo"},
		{"reprompt", "lead", "--team", "demo"},
		{"hire", "helper", "--team", "demo", "--purpose", "review", "--task", "read", "--dry"},
	} {
		stdout, stderr, code := run(args...)
		if code == 0 || stdout != "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
		wantCLIContains(t, stderr, "the human hands the turn to nobody")
	}
	onlyCLIRexReads(t, root)
}

func TestRexUpCreatesDistinctNamedRunsAndReportsAnUnlistedProject(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	cliRexCaller(t, root)
	other, config := f.listOther(t)
	alphaOut, alphaErr, alphaCode := run("up", "demo", "--as", "alpha")
	if alphaCode != 0 {
		t.Fatalf("start alpha: %s%s", alphaOut, alphaErr)
	}
	wantCLIContains(t, alphaOut, "team instance: alpha (from demo)", "submitted: alpha-lead", "submitted: alpha-builder")
	wantCLIContains(t, alphaErr, "hergy projects add .")
	if strings.Contains(alphaOut, "role file:") || strings.Contains(alphaOut, "member:") {
		t.Errorf("up prints per-member provenance:\n%s", alphaOut)
	}

	t.Chdir(other)
	betaOut, betaErr, betaCode := run("up", "demo", "--as", "beta", "-C", f.proj)
	if betaCode != 0 {
		t.Fatalf("start beta: %s%s", betaOut, betaErr)
	}
	wantCLIContains(t, betaOut, "team instance: beta (from demo)", "submitted: beta-lead", "submitted: beta-builder")
	wantCLIContains(t, betaErr, "hergy projects add "+f.proj)
	t.Chdir(f.proj)
	if out := mustRun(t, "up", "demo", "--as", "preview", "--dry"); strings.Contains(out, "hergy projects add") {
		t.Errorf("dry up reports an actual project launch: %s", out)
	}
	wantCLIContains(t, mustRun(t, "ls"), "running: alpha, beta")
	windows, err := filepath.Glob(filepath.Join(root, "window:*"))
	if err != nil || len(windows) != 2 {
		t.Fatalf("Rex windows: %v, %v", windows, err)
	}
	wantLines(t, readFile(t, windows[0])+readFile(t, windows[1]), "alpha", "beta")
	writeFile(t, config, readFile(t, config)+"  - "+f.proj+"\n")
	checkRexUpNoProjectNote(t, "listed")
	writeFile(t, config, "version: 1\n")
	checkRexUpNoProjectNote(t, "unrestricted")

}

func TestRexUpFailureNamesTheMemberAndTheRemainingRun(t *testing.T) {
	_, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	cliRexCaller(t, root)
	writeFile(t, filepath.Join(root, "fail-start"), "demo-builder\n")
	out, stderr, code := run("up", "demo")
	if code == 0 {
		t.Fatalf("failed member did not fail the launch: %s", out)
	}
	wantCLIContains(t, stderr, "demo-builder failed to start", "Started: demo-lead", "Left behind:", "hergy down demo")
	if strings.Contains(stderr, `"block_ids"`) {
		t.Errorf("up showed the raw Rex reply: %s", stderr)
	}
}

func TestRexDownRemovesTheTurnRecord(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	block := cliBlock(1, "demo-lead", "idle")
	window := cliWindow(1, "demo", block)
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	t.Setenv("REX_BLOCK", cliBlock(2, "caller", "").ID)
	paths := cliTurnFiles(t, f)
	mustRun(t, "down", "demo")
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("down left turn data at %s: %v", path, err)
		}
	}
}

func TestRexStatusNamesTheBrokenTemplate(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	window := cliWindow(1, "demo", cliBlock(1, "demo-lead", "idle"))
	registerCLIRun(t, f.proj, "demo", "demo", window)
	placeCLIWindows(t, root, window)
	path := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	text := readFile(t, path)
	prefix, description, found := strings.Cut(text, "description:")
	if !found {
		t.Fatal("starter template does not contain a description")
	}
	_, next, _ := strings.Cut(description, "\n")
	writeFile(t, path, prefix+next)

	wantCLIContains(t, mustRun(t, "status"), i18n.Tf("error.description_missing", ".hergy/teams/demo/team.yaml"))
}

func checkRexUpNoProjectNote(t *testing.T, team string) {
	t.Helper()
	out, stderr, code := run("up", "demo", "--as", team)
	if code != 0 || strings.Contains(out+stderr, "hergy projects add") {
		t.Errorf("start %s: exit %d, stdout %q, stderr %q", team, code, out, stderr)
	}
}

func TestRexTellUsesProfileRulesInTheRegisteredProject(t *testing.T) {
	f, root := newCLIRex(t)
	mustRun(t, "new", "demo")
	writeFile(t, filepath.Join(f.cfg, "hergy", "profiles.yaml"), "version: 1\nprofiles:\n  extra-model:\n    kind: agy\n    model: example-model\n    effort: high\n")
	sender := cliBlock(1, "alias-lead", "idle")
	recipient := cliBlock(2, "alias-builder", "idle")
	window := cliWindow(1, "alias", sender, recipient)
	registerCLIRun(t, f.proj, "alias", "demo", window)
	placeCLIWindows(t, root, window)
	t.Setenv("REX_BLOCK", sender.ID)
	t.Chdir(t.TempDir())

	// Pinning the registered project already bypasses the catalog rebuild.
	wantCLIContains(t, mustRun(t, "tell", "builder", "control", "-C", f.proj), "sent to alias-builder")
	out, stderr, code := run("tell", "alias-builder", "first line\nsecond line")
	if code != 0 || stderr != "" {
		t.Fatalf("tell from the other directory: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	wantCLIContains(t, out, "sent to alias-builder", "From alias-lead: first line", "second line")
}
