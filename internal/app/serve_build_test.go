package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/source"
)

func TestServeRebuildsOnTheNextReadAfterDefinitionReplacement(t *testing.T) {
	f := newActivityFixture(t)
	activityRex(t, f)
	reader := NewReader(ReaderInput{Env: serveEnv(t), Source: source.NewMemo(), Context: t.Context()})
	t.Cleanup(reader.Close)
	read := func() *Resolved {
		t.Helper()
		teams := reader.teamsOf(reader.readActivity())
		if len(teams) != 1 || teams[0].Built == nil {
			t.Fatalf("running teams = %+v", teams)
		}
		return teams[0].Built
	}
	before := read()
	if got := read(); got != before {
		t.Fatal("same input was built twice")
	}

	path := filepath.Join(f.proj, ".hergy", "teams", "core", "team.yaml")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	text := readFile(t, path)
	next := strings.Replace(text, "注文 API", "請求 API", 1)
	if next == text || len(next) != len(text) {
		t.Fatal("fixture replacement must preserve file size")
	}
	tmp := path + ".tmp"
	writeFile(t, tmp, next)
	if err := os.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	if after := read(); after == before || !strings.Contains(after.Team.Definition.Description, "請求 API") {
		t.Fatalf("replacement did not rebuild: %q", after.Team.Definition.Description)
	}
}

func TestServeApplyInvalidatesMemoWhenTheReceiptChanges(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")

	reader := NewReader(ReaderInput{Env: env, Source: source.NewMemo(), Context: t.Context(), Now: fixedOpsTime})
	t.Cleanup(reader.Close)
	check := func(wantDrift bool) {
		t.Helper()
		got := reader.Apply(t.Context())
		if !got.Rex.OK || (got.Count != 0) != wantDrift {
			t.Fatalf("Apply = %+v, want drift=%t", got, wantDrift)
		}
	}
	check(false)
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	writeFile(t, role, readFile(t, role)+"\n- Read the synthetic outline first.\n")
	check(true)
	check(true)

	input := MemberInput{Env: env, Team: opsTeam(t, "demo"), Member: "lead", Timeout: 2000, Now: fixedOpsTime}
	if _, err := Reprompt(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	check(false)
}
