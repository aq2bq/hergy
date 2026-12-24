package turns

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

var at = time.Date(2026, 11, 6, 21, 20, 0, 0, time.UTC)

func TestLoadSaveAndClearKeepAndForgetTheTurn(t *testing.T) {
	dir := t.TempDir()
	path := Path(dir, "demo")
	st, err := Load(path, fixtureSeen("demo"))
	if err != nil || st.Holder != Human || st.Team != "demo" {
		t.Fatalf("Load of nothing = %+v, %v, want the human holding demo's turn", st, err)
	}
	st.Holder, st.From, st.Since = "lead", Human, at
	st.Pending = map[string][]turnfile.LegacyMessage{"spec": {{From: "dev", At: at, Text: "x"}}}
	st.Opened = map[string][]Opening{"dev": {{By: "lead", At: at}}}
	st.Asked = map[string]Question{"spec": {Seq: 2, At: at, Text: "y", Candidates: []string{"lead"}}}
	st.Handed = map[string]int{"dev": 3}
	if err := Save(path, st); err != nil {
		t.Fatal(err)
	}
	back, err := Load(path, fixtureSeen("demo"))
	if err != nil || back.Holder != "lead" || back.Pending["spec"][0].Text != "x" || back.Opened["dev"][0].By != "lead" || back.Asked["spec"].Text != "y" || back.Handed["dev"] != 3 {
		t.Errorf("Load after Save = %+v, %v", back, err)
	}
	if err := WriteTell(TellDir(dir, "demo"), Tell{From: "lead", To: "dev", At: at}); err != nil {
		t.Fatal(err)
	}
	if err := Clear(dir, "demo"); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{path, SignalDir(dir, "demo"), TellDir(dir, "demo")} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s is still there after Clear", gone)
		}
	}
	if _, err := Load(filepath.Join(dir, "turns", "other.json"), fixtureSeen("other")); err != nil {
		t.Fatal(err)
	}
}

func TestTellsAreTakenOldestFirstAndOnce(t *testing.T) {
	dir := TellDir(t.TempDir(), "demo")
	if got, err := TakeTells(dir); err != nil || len(got) != 0 {
		t.Fatalf("TakeTells(no dir) = %v, %v", got, err)
	}
	for _, tell := range []Tell{{From: "dev", To: "lead", At: at.Add(time.Second)}, {To: "dev", At: at}} {
		if err := WriteTell(dir, tell); err != nil {
			t.Fatal(err)
		}
	}
	got, err := TakeTells(dir)
	if err != nil || len(got) != 2 || got[0].From != "" || got[0].To != "dev" || got[1].From != "dev" {
		t.Fatalf("TakeTells = %+v, %v; want the person's first, then dev's", got, err)
	}
	if again, err := TakeTells(dir); err != nil || len(again) != 0 {
		t.Fatalf("TakeTells again = %+v, %v; want none", again, err)
	}
}

func TestIsHumanReadsTheAnswerWords(t *testing.T) {
	for _, word := range []string{"人間", "human", "Human", " 外側 ", "outside"} {
		if !IsHuman(word) {
			t.Errorf("IsHuman(%q) = false, want true", word)
		}
	}
	for _, word := range []string{"lead", "humans", "", "誰にも"} {
		if IsHuman(word) {
			t.Errorf("IsHuman(%q) = true, want false", word)
		}
	}
}
