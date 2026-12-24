package statefile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func TestTurnStatePathsAndQueuedNoteWire(t *testing.T) {
	root := t.TempDir()
	paths := map[string]string{
		Path(root, "fixture"):      "turns/fixture.json",
		LogPath(root, "fixture"):   "turns/fixture.log",
		TellDir(root, "fixture"):   "turns/fixture.tells",
		SignalDir(root, "fixture"): "turns/fixture.signals",
	}
	if len(paths) != 4 {
		t.Fatalf("turn paths overlap: %v", paths)
	}
	for got, want := range paths {
		if want := filepath.Join(root, want); got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
	}

	at := time.Unix(123, 0).UTC()
	tell := Tell{
		From: "sender", To: "recipient", Body: "go ahead", At: at, OriginPane: "pane",
		OriginMember: staffing.MemberRef{Launch: "launch", Name: "fixture-sender", Hire: staffing.HireRef{Name: "fixture-sender", At: at}},
	}
	if err := WriteTell(TellDir(root, "fixture"), tell); err != nil {
		t.Fatal(err)
	}
	assertNoteWire(t, filepath.Join(root, "turns", "fixture.tells", "123000000000-recipient.json"),
		`{"from":"sender","to":"recipient","body":"go ahead","at":"1970-01-01T00:02:03Z","origin_pane":"pane","origin_member":{"Launch":"launch","Name":"fixture-sender","Hire":{"Name":"fixture-sender","At":"1970-01-01T00:02:03Z"}}}`)

	signal := Signal{Member: "recipient", At: at, Text: "finished", Source: "codex", Generation: "launch", Attempt: "invoke", Block: "pane"}
	if err := WriteSignal(SignalDir(root, "fixture"), signal); err != nil {
		t.Fatal(err)
	}
	assertNoteWire(t, filepath.Join(root, "turns", "fixture.signals", "123000000000-recipient.json"),
		`{"member":"recipient","at":"1970-01-01T00:02:03Z","text":"finished","source":"codex","generation":"launch","attempt":"invoke","block":"pane"}`)
}

func assertNoteWire(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var gotJSON, wantJSON any
	if err := json.Unmarshal(data, &gotJSON); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &wantJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Fatalf("note wire = %s, want %s", data, want)
	}
}
