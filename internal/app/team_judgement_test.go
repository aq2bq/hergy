package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/activity"
	"github.com/aq2bq/hergy/internal/app/teststate"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func TestWaitingMembersCountsOnlyMembersWaitingForHuman(t *testing.T) {
	for _, tc := range []struct {
		state activity.NodeState
		want  int
	}{
		{activity.Absent, 0},
		{activity.Idle, 0},
		{activity.Active, 0},
		{activity.Blocked, 1},
		{activity.HandedOver, 1},
	} {
		team := activity.Team{
			Nodes: []activity.Node{{State: tc.state}},
			Hired: []activity.Node{{State: activity.Blocked}, {State: activity.HandedOver}},
		}
		if got := display.WaitingMembers(team); got != tc.want {
			t.Errorf("waitingMembers with a %v member = %d, want %d", tc.state, got, tc.want)
		}
	}
}

func TestActivityAndHQReportTheSameWaitingMembers(t *testing.T) {
	f := newFixture(t)
	receiptTeam(t, f)
	root := teststate.RexLaunch(t)
	env := serveEnv(t)
	startRexTestTeam(t, env, "demo")
	in := MemberInput{Env: env, Team: opsTeam(t, "demo"), Now: fixedOpsTime, Timeout: 2000}
	if _, err := Hire(t.Context(), HireInput{MemberInput: in, Name: "helper", From: "a", Purpose: "research", Task: "Review the outline."}); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(os.Getenv("XDG_STATE_HOME"), "hergy")
	run := teamState(t, "demo")
	watcher, err := turnfile.HoldWatcher(dir, run.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = watcher.Close() })
	reader := newActivityRead(env)
	reader.now = fixedOpsTime

	member := testDemoRexBlockID(t, "demo-a")
	worker := testDemoRexBlockID(t, "demo-helper")
	for _, tc := range []struct {
		name, member, worker, from, badge string
		want                              []string
	}{
		{"blocked member and worker", "blocked", "blocked", "a", "waiting-for-permission", []string{"a"}},
		{"blocked worker only", "idle", "blocked", "a", "waiting-for-permission", nil},
		{"member handed over", "idle", "idle", "a", "handed", []string{"a"}},
		{"worker handed over", "idle", "idle", "helper", "handed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, filepath.Join(root, member+".status"), teststate.LaunchStatus(tc.member))
			writeFile(t, filepath.Join(root, worker+".status"), teststate.LaunchStatus(tc.worker))
			state := &turnfile.LegacyState{Team: run.Name().String(), Holder: "human", From: tc.from, Since: activityNow}
			if err := turnfile.WriteLegacy(turnfile.Path(dir, "demo"), state); err != nil {
				t.Fatal(err)
			}

			list := reader.List(t.Context())
			hq := reader.Running(t.Context())
			if !list.Rex.OK || list.Running != 1 || len(list.Items) != 1 || !hq.Rex.OK || len(hq.Teams) != 1 || len(hq.Teams[0].Workers) != 1 {
				t.Fatalf("expected one running team and its worker: activity=%+v, HQ=%+v", list, hq)
			}
			if got := list.Items[0].Summary.State; string(got) != tc.badge {
				t.Fatalf("activity state = %q, want %q", got, tc.badge)
			}
			names := hq.Teams[0].Waiting
			if list.Waiting != len(names) || !slices.Equal(names, tc.want) {
				t.Fatalf("activity waiting = %d, HQ waiting = %v, want %v", list.Waiting, names, tc.want)
			}
		})
	}
}

func TestTurnWording(t *testing.T) {
	previous := i18n.HandedLanguage()
	t.Cleanup(func() { _ = i18n.Use(previous) })
	since := time.Unix(42, 0)
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			// The handed language changes agent text. Both of these readings
			// are for the person, so they stay in English.
			if err := i18n.Use(lang); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name, holder, from, why string
				asked                   int
				activity, status        string
			}{
				{"agent with no ask", "a", "b", "", 0, "turn: a (handed by b)", "a (handed by b)"},
				{"agent from the human", "a", "human", "", 0, "turn: a (handed by the human)", "a (handed by human)"},
				{"asked agent", "a", "b", "", 2, "turn: a (handed by b); asked who it is for", "a (handed by b); asked who it is for"},
				{"asked agent from the human", "a", "human", "", 2, "turn: a (handed by the human); asked who it is for", "a (handed by human); asked who it is for"},
				{"human without reason", "human", "a", "", 0, "turn: the human (from a)", "the human (from a)"},
				{"human with an ask entry", "human", "human", "", 2, "turn: the human (from the human)", "the human (from human)"},
				{"human after silence", "human", "a", string(turntaking.Silent), 0, "turn: the human (from a): it stopped without writing a line", "the human (from a): it stopped without writing a line"},
				{"human after nobody", "human", "a", string(turntaking.Nobody), 0, "turn: the human (from a): it answered nobody", "the human (from a): it answered nobody"},
				{"human after unclear answer", "human", "a", string(turntaking.Unclear), 0, "turn: the human (from a): its answer names no one party", "the human (from a): its answer names no one party"},
				{"human after unanswered question", "human", "a", string(turntaking.Unanswered), 0, "turn: the human (from a): it could not be asked", "the human (from a): it could not be asked"},
				{"human after undelivered message", "human", "a", string(turntaking.DeliveryUndelivered), 0, "turn: the human (from a): the recipient never started", "the human (from a): the recipient never started"},
				{"agent ignores human reason", "a", "b", string(turntaking.Silent), 0, "turn: a (handed by b)", "a (handed by b)"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					st := &turnfile.LegacyState{Holder: tc.holder, From: tc.from, Why: tc.why, Since: since,
						Asked: map[string]turnfile.LegacyQuestion{tc.holder: {Seq: tc.asked}}}
					assertTurnWording(t, st, tc.activity, []display.Field{{Label: "turn", Value: tc.status}})
					st.Opened = map[string][]turnfile.LegacyOpening{"b": {{By: "a"}}, "c": {{By: "b"}}}
					assertTurnWording(t, st, tc.activity+", awaiting: a → b, b → c", []display.Field{
						{Label: "turn", Value: tc.status}, {Label: "awaiting", Value: "a → b, b → c"},
					})
				})
			}
			t.Run("nil state", func(t *testing.T) { assertTurnWording(t, nil, "", nil) })
			t.Run("zero since", func(t *testing.T) {
				assertTurnWording(t, &turnfile.LegacyState{Holder: "human", From: "a", Why: string(turntaking.Silent),
					Opened: map[string][]turnfile.LegacyOpening{"b": {{By: "a"}}}}, "", nil)
			})
		})
	}
}

func assertTurnWording(t *testing.T, st *turnfile.LegacyState, activityText string, statusFields []display.Field) {
	t.Helper()
	var reading *turntaking.DisplayReading
	if st != nil {
		display := st.DisplayReading()
		reading = &display
	}
	if got := display.ActivityTurnFrom(reading); activityText == "" {
		if got != nil {
			t.Errorf("Activity turn = %+v, want nil", got)
		}
	} else if want := (display.ActivityTurn{Holder: st.Holder, From: st.From, Why: st.Why, Text: activityText}); got == nil || *got != want {
		t.Errorf("Activity turn = %+v, want %+v", got, want)
	}

	for _, watching := range []bool{true, false} {
		wantNotice := ""
		if !watching {
			wantNotice = "no watcher is running; hergy turns demo starts it\n"
		}
		fields, notice := display.StatusTurn(fixtureSeen("demo"), reading, watching)
		if !slices.Equal(fields, statusFields) || notice != wantNotice {
			t.Errorf("Status turn (watching %t) = %+v, %q, want %+v, %q", watching, fields, notice, statusFields, wantNotice)
		}
	}
}

func TestTurnDisplayReadsTheModelBeforeRollbackKeys(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	name := fixtureSeen("demo")
	path := turnfile.Path(filepath.Join(stateHome, "hergy"), name.String())
	at := time.Unix(42, 0)
	team := turntaking.NewTeam("launch")
	team.SetParticipations([]staffing.Participation{
		{Label: "a", Member: staffing.MemberRef{Launch: "launch", Name: "a"}},
		{Label: "b", Member: staffing.MemberRef{Launch: "launch", Name: "b"}},
	}, at)
	if tell := team.RecordLegacyTell("a", "b", "check the result", at, recovery.RecipientDisposition{}); tell == nil {
		t.Fatal("could not record the fixture handoff")
	}
	if err := turnfile.Write(path, name.String(), team); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	wire["holder"] = json.RawMessage(`"human"`)
	wire["from"] = json.RawMessage(`"old-member"`)
	wire["opened"] = json.RawMessage(`{}`)
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	turn, watching := readTeamTurn(name, true)
	if !watching || turn == nil {
		t.Fatalf("recorded model turn missing: watching=%t, turn=%+v", watching, turn)
	}
	if got, want := display.ActivityTurnFrom(turn), (&display.ActivityTurn{
		Holder: "b", From: "a", Text: "turn: b (handed by a), awaiting: a → b",
	}); got == nil || *got != *want {
		t.Errorf("Activity turn = %+v, want %+v", got, want)
	}
	fields, notice := display.StatusTurn(name, turn, watching)
	want := []display.Field{{Label: "turn", Value: "b (handed by a)"}, {Label: "awaiting", Value: "a → b"}}
	if !slices.Equal(fields, want) || notice != "" {
		t.Errorf("status turn = %+v, %q, want %+v and no notice", fields, notice, want)
	}
}

func TestLegacyOutsideHolderWithoutSinceStillAffectsActivity(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	name := fixtureSeen("demo")
	path := turnfile.Path(filepath.Join(stateHome, "hergy"), name.String())
	turn, watching := readTeamTurn(name, true)
	if turn != nil || !watching {
		t.Fatalf("missing file: got (%+v, %t), want (nil, true)", turn, watching)
	}
	if err := turnfile.WriteLegacy(path, &turnfile.LegacyState{Team: name.String(), Holder: "human", From: "a"}); err != nil {
		t.Fatal(err)
	}
	turn, watching = readTeamTurn(name, true)
	input := activity.Input{Team: name, Watching: watching, Turn: turn}
	if got := activity.Of(input); got.State != turntaking.WaitingTurn || got.Last != "a" {
		t.Errorf("legacy outside holder activity = %+v, want a reply to a", got)
	}
	if got := display.ActivityTurnFrom(turn); got != nil {
		t.Errorf("turn line without since = %+v, want nil", got)
	}
}
