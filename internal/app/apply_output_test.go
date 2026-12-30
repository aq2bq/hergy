package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func TestRexApplyKeepsListAndDryRunOutput(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)

	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	statePath := store.Path(teamState(t, "demo").Name())
	saved := readFile(t, statePath)
	statusPath := filepath.Join(root, testDemoRexBlockID(t, "demo-lead")+".status")
	role := filepath.Join(f.proj, ".hergy", "roles", "lead.md")
	originalRole := readFile(t, role)

	const (
		oldNote = "the running process fingerprints are unknown, so a change to a profile cannot be told here"
		wait    = "lead is working or waiting for permission, so hergy cannot apply it now"
		envWhy  = "lead's environment changed, so hergy cannot apply it. env is fixed when a pane is made. After editing env, run hergy down then hergy up."
	)
	for _, tc := range []struct {
		name           string
		status         string
		receipt        string
		editPrompt     bool
		how, why, note string
		changes        []string
	}{
		{name: "unchanged", status: "idle"},
		{name: "prompt", status: "idle", editPrompt: true, how: "resend", changes: []string{"document"}},
		{name: "working", status: "working", editPrompt: true, how: "cannot", why: wait, changes: []string{"document"}},
		{name: "permission", status: "blocked", editPrompt: true, how: "cannot", why: wait, changes: []string{"document"}},
		{name: "unobserved", status: "future-status", editPrompt: true, how: "cannot", why: wait, changes: []string{"document"}},
		{name: "start", status: "idle", receipt: "start", how: "restart", changes: []string{"start"}},
		{name: "environment overrides start and readiness", status: "working", receipt: "both", how: "cannot", why: envWhy, changes: []string{"start", "env"}},
		{name: "legacy record", status: "idle", receipt: "old", editPrompt: true, how: "resend", note: oldNote, changes: []string{"document"}},
		{name: "legacy fingerprints alone", status: "idle", receipt: "old"},
		{name: "legacy with an environment fingerprint", status: "idle", receipt: "partial", how: "cannot", why: envWhy, note: oldNote, changes: []string{"env"}},
		{name: "receipt absent", status: "idle", receipt: "missing", editPrompt: true},
		{name: "empty prompt in receipt", status: "idle", receipt: "empty", how: "resend", changes: []string{"no_record"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var file staffingfile.File
			if err := json.Unmarshal([]byte(saved), &file); err != nil {
				t.Fatal(err)
			}
			members := file.Staffing.Members
			i := slices.IndexFunc(members, func(r staffingfile.Receipt) bool { return r.Name == "demo-lead" })
			switch tc.receipt {
			case "start":
				members[i].Start = "previous start"
			case "both":
				members[i].Start, members[i].Env = "previous start", "previous env"
			case "old":
				members[i].Start, members[i].Env = "", ""
			case "partial":
				members[i].Start, members[i].Env = "", "previous env"
			case "missing":
				members = slices.Delete(members, i, i+1)
			case "empty":
				members[i].Prompt = ""
			}
			file.Staffing.Members = members
			data, err := json.Marshal(file)
			if err != nil {
				t.Fatal(err)
			}
			next := statePath + ".next"
			writeFile(t, next, string(data))
			if err := os.Rename(next, statePath); err != nil {
				t.Fatal(err)
			}

			body := originalRole
			if tc.editPrompt {
				body += "\n- Read the revised outline.\n"
			}
			writeFile(t, role, body)
			writeFile(t, statusPath, teststate.LaunchStatus(tc.status))

			reader := NewReader(ReaderInput{Env: env, Context: t.Context(), Now: fixedOpsTime})
			t.Cleanup(reader.Close)
			list := reader.Apply(t.Context())
			plain, _, plainCode := run("apply", "--dry")
			raw, _, jsonCode := run("apply", "--dry", "--json")
			var wire struct {
				Count     int `json:"Count"`
				Instances []struct {
					Notes   []string `json:"Notes"`
					Members []struct {
						Name             string                `json:"Name"`
						How              string                `json:"How"`
						CanApply         bool                  `json:"can_apply"`
						WhyNot           string                `json:"why_not"`
						Changes          []display.ApplyChange `json:"Changes"`
						ConversationLost bool                  `json:"conversation_lost"`
					} `json:"Members"`
				} `json:"teams"`
			}
			if err := json.Unmarshal([]byte(raw), &wire); err != nil {
				t.Fatalf("dry JSON = %q: %v", raw, err)
			}
			if tc.how == "" {
				if !list.Rex.OK || list.Count != 0 || len(list.Instances) != 0 || wire.Count != 0 || len(wire.Instances) != 0 ||
					plainCode != 0 || jsonCode != 0 || plain != "there is no change to apply\n" {
					t.Fatalf("empty apply: list=%+v, text=(%d) %q, JSON=(%d) %s", list, plainCode, plain, jsonCode, raw)
				}
				return
			}

			if !list.Rex.OK || list.Count != 1 || len(list.Instances) != 1 || len(list.Instances[0].Members) != 1 ||
				wire.Count != 1 || len(wire.Instances) != 1 || len(wire.Instances[0].Members) != 1 {
				t.Fatalf("apply list = %+v, dry JSON = %s", list, raw)
			}
			row, jsonRow := list.Instances[0].Members[0], wire.Instances[0].Members[0]
			wantNotes := []string{}
			if tc.note != "" {
				wantNotes = append(wantNotes, tc.note)
			}
			if !reflect.DeepEqual(list.Instances[0].Notes, wantNotes) || !reflect.DeepEqual(wire.Instances[0].Notes, wantNotes) {
				t.Fatalf("notes = %q, JSON notes = %q, want %q", list.Instances[0].Notes, wire.Instances[0].Notes, wantNotes)
			}
			canApply, lost := tc.why == "", tc.how == "restart"
			if row.Name != "demo-lead" || display.ApplyHow(row.How) != tc.how ||
				row.CanApply != canApply || row.WhyNot != tc.why || row.ConversationLost != lost ||
				jsonRow.Name != row.Name || jsonRow.How != tc.how || jsonRow.CanApply != canApply ||
				jsonRow.WhyNot != tc.why || jsonRow.ConversationLost != lost {
				t.Fatalf("apply row = %+v, dry JSON = %s", row, raw)
			}
			if got := display.ApplyChanges(row.Changes); !reflect.DeepEqual(got, jsonRow.Changes) {
				t.Fatalf("list changes = %+v, dry JSON changes = %+v", got, jsonRow.Changes)
			}
			var kinds []string
			for _, item := range jsonRow.Changes {
				kinds = append(kinds, item.Kind)
			}
			if !slices.Equal(kinds, tc.changes) {
				t.Fatalf("changes = %v, want %v", kinds, tc.changes)
			}
			wantLine, wantCode := "lead: resend (the conversation stays)", 0
			if lost {
				wantLine = "lead: restart (the conversation goes)"
			}
			if !canApply {
				wantLine, wantCode = "lead was left: "+tc.why, 1
			}
			if plainCode != wantCode || jsonCode != wantCode || !strings.Contains(plain, wantLine+"\n") ||
				(tc.note != "" && !strings.Contains(plain, tc.note+"\n")) {
				t.Fatalf("dry run = (%d) %q, dry JSON = (%d) %s", plainCode, plain, jsonCode, raw)
			}
		})
	}
}

func TestApplyReportsGenericPromptChangeWhenRebuildFails(t *testing.T) {
	f := newFixture(t)
	mustRun(t, "new", "demo")
	teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeamWithLegacyReceipts(t, env)
	reader := newActivityRead(env)
	t.Cleanup(reader.Close)
	teams := reader.teamsOf(reader.readActivity())
	if len(teams) != 1 || teams[0].Built == nil {
		t.Fatalf("built teams = %+v", teams)
	}
	running := teams[0]
	// Keep the successful build, but make its rule unavailable to the rebuild.
	if err := os.Remove(filepath.Join(f.proj, ".hergy", "roles", "lead.md")); err != nil {
		t.Fatal(err)
	}
	const label = "demo-lead"
	comparison := compareDelivery(running, running.Catalog)[label]
	plan := running.state.Staffing().PlanApply(label, comparison, true, staffing.MemberStopped)
	changes := display.RenderDeliveryChanges(plan.Changes(), false)
	if !plan.Changed() || plan.Action() != staffing.Reprompt || len(changes) != 1 ||
		changes[0].Kind != "prompt" || changes[0].Text != "the prompt changed" {
		t.Fatalf("rebuild failure = %+v, changes = %+v", plan, changes)
	}
}
