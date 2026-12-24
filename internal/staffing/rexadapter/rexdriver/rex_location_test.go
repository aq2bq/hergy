package rexdriver

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestLocatePaneDistinguishesAbsenceFromResolutionFailure(t *testing.T) {
	const block = "block:01a27827-3a33-7c5c-b1d2-efc82d98023c"
	const session = "session:01a27827-3a32-7de2-8311-7bab3356b0ef"
	const window = "window:01a27827-3a5c-74e5-a45d-90b85942a5e0"
	unreadable := errors.New("could not read Rex")
	for _, tc := range []struct {
		name, response, window string
		found, fails           bool
	}{
		{name: "located", response: `{"results":[{"status":"resolved","target":{"session_id":"` + session + `","window_id":"` + window + `"}}]}`, window: window, found: true},
		{name: "detached", response: `{"results":[{"status":"resolved","target":{"session_id":"` + session + `"}}]}`, found: true},
		{name: "absent", response: `{"results":[{"status":"not_found"}]}`},
		{name: "invalid location", response: `{"results":[{"status":"resolved","target":{}}]}`, fails: true},
		{name: "ambiguous", response: `{"results":[{"status":"ambiguous"}]}`, fails: true},
		{name: "no results", response: `{"results":[]}`, fails: true},
		{name: "unreadable", fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &Rex{ctx: t.Context(), query: func(_ context.Context, method string, input, out any) error {
				want := map[string]any{"kinds": []string{"block"}, "queries": []string{block}}
				if method != "target.resolve" || !reflect.DeepEqual(input, want) {
					t.Fatalf("Rex query = %s %+v", method, input)
				}
				if tc.response == "" {
					return unreadable
				}
				return json.Unmarshal([]byte(tc.response), out)
			}}
			at, found, err := r.LocatePane(block)
			if found != tc.found || (err != nil) != tc.fails {
				t.Fatalf("LocatePane = %+v, %t, %v", at, found, err)
			}
			if found && (at.Session.String() != session || at.Window.String() != tc.window) {
				t.Fatalf("pane location = %+v", at)
			}
		})
	}
}
