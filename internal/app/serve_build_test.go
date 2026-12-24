package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
