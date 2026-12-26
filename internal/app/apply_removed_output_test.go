package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/staffing"
)

func TestRexApplyKeepsRemovedMemberOutput(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	block := testDemoRexBlockID(t, "demo-builder")
	team := filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")
	body := readFile(t, team)
	body = strings.NewReplacer(
		"  - name: builder\n    role: builder\n    profile: claude-default\n", "",
		"  - lead -> builder\n", "",
		"  - builder -> lead\n", "",
	).Replace(body)
	writeFile(t, team, body)

	const why = "builder is no longer in the topology. Stop the team instance and start it again to apply this (hergy down, then hergy up)"
	checkList := func(wantRemoved bool) {
		t.Helper()
		r := newActivityRead(env)
		t.Cleanup(r.Close)
		list := r.Apply(t.Context())
		if !list.Rex.OK || len(list.Instances) != 1 {
			t.Fatalf("apply list = %+v", list)
		}
		members := list.Instances[0].Members
		i := slices.IndexFunc(members, func(row ApplyMember) bool { return row.Name == "demo-builder" })
		if (i >= 0) != wantRemoved {
			t.Fatalf("removed member included = %t, want %t, list = %+v", i >= 0, wantRemoved, list)
		}
		if i >= 0 {
			row := members[i]
			if row.Short != "builder" || row.How != staffing.Cannot || row.CanApply || row.ConversationLost ||
				row.WhyNot != why || row.Changes == nil || len(row.Changes) != 0 {
				t.Fatalf("removed member = %+v", row)
			}
		}
	}
	checkList(true)

	plain, _, code := run("apply", "--dry")
	if code != 1 || !strings.Contains(plain, " was left: "+why+"\n") {
		t.Fatalf("dry run = (%d) %q", code, plain)
	}
	out, _, code := run("apply", "--dry", "--json")
	var wire struct {
		Instances []struct {
			Members []struct {
				Name             string          `json:"Name"`
				How              string          `json:"How"`
				CanApply         bool            `json:"can_apply"`
				WhyNot           string          `json:"why_not"`
				Changes          json.RawMessage `json:"Changes"`
				ConversationLost bool            `json:"conversation_lost"`
			} `json:"Members"`
		} `json:"teams"`
	}
	if err := json.Unmarshal([]byte(out), &wire); err != nil || code != 1 || len(wire.Instances) != 1 {
		t.Fatalf("dry JSON = (%d) %s, decode error = %v", code, out, err)
	}
	found := false
	for _, row := range wire.Instances[0].Members {
		if row.WhyNot == why {
			found = true
			if row.Name != "" || row.How != "cannot" || row.CanApply || row.ConversationLost || string(row.Changes) != "null" {
				t.Fatalf("removed member JSON = %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("dry JSON missed removed member: %s", out)
	}

	// The same receipt does not put a removed member in the plan once it is absent.
	if err := os.Remove(filepath.Join(root, block)); err != nil {
		t.Fatal(err)
	}
	checkList(false)
}
