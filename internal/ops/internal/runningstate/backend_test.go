package runningstate

import (
	"encoding/json"
	"os"
	"testing"
)

func TestBackendBelongsToLaunch(t *testing.T) {
	store, name := At(t.TempDir()), testName(t, "demo")
	launch := testLaunch(t)
	for _, b := range []Backend{Rex(), Herdr()} {
		launch.Backend = b
		gen, err := store.Begin(name, launch)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Hire(name, gen, Worker{Name: "demo-extra"}); err != nil {
			t.Fatal(err)
		}
		if got := requireState(t, store, name).Launch().Backend; got != b {
			t.Fatalf("read backend %+v, want %+v", got, b)
		}
	}
	raw, err := os.ReadFile(store.Path(name))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["backend"]) != `"herdr"` {
		t.Fatalf("new record omitted backend: %s", raw)
	}
	delete(fields, "backend")
	for _, value := range []string{"", `"other"`, `""`, "null"} {
		if value != "" {
			fields["backend"] = json.RawMessage(value)
		}
		data, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(store.Path(name), data, 0600); err != nil {
			t.Fatal(err)
		}
		if value == "" {
			if requireState(t, store, name).Launch().Backend != Herdr() {
				t.Fatal("legacy launch must stay on herdr")
			}
		} else if _, _, err := store.Read(name); err == nil {
			t.Fatalf("accepted backend %s", value)
		}
	}
}
