package statefile

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestWatcherPendingReadingBeforeLegacyImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "team.json")
	legacy := &LegacyState{
		Instance: "fixture", Holder: "recipient",
		Asked:   map[string]LegacyQuestion{"recipient": {Waiting: []string{"sender"}}},
		Pending: map[string][]LegacyMessage{"other": {{From: "sender", Text: "queued"}}},
	}
	watch := Watch{Path: path}
	if err := WriteLegacy(path, legacy); err != nil {
		t.Fatal(err)
	}
	if err := watch.Load(); err != nil {
		t.Fatal(err)
	}
	pending := watch.Pending()
	if pending.QuestionMember != "recipient" || !reflect.DeepEqual(pending.Waiting, []string{"sender"}) || len(pending.Boxed) != 0 {
		t.Fatalf("question reading = %+v", pending)
	}
	legacy.Asked = nil
	if err := WriteLegacy(path, legacy); err != nil {
		t.Fatal(err)
	}
	if err := watch.Load(); err != nil {
		t.Fatal(err)
	}
	if pending = watch.Pending(); pending.QuestionMember != "" || !reflect.DeepEqual(pending.Boxed, []string{"other"}) {
		t.Fatalf("box reading = %+v", pending)
	}
}
