package app

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// TestPrintTurnsLogPrintsTheFileOrSaysThereIsNone covers hergy turns --log.
func TestPrintTurnsLogPrintsTheFileOrSaysThereIsNone(t *testing.T) {
	inJapanese(t)
	path := t.TempDir() + "/demo.log"
	var out bytes.Buffer
	if err := printTurnsLog("demo", path, &out); err != nil || !strings.Contains(out.String(), "has no watcher log yet") {
		t.Fatalf("missing log: %q, %v", out.String(), err)
	}
	out.Reset()
	f, err := turnfile.OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("21:29:11 dev → 人間\n")
	_ = f.Close()
	if err := printTurnsLog("demo", path, &out); err != nil || out.String() != "21:29:11 dev → 人間\n" {
		t.Fatalf("log = %q, %v", out.String(), err)
	}
}

func TestWatcherBandDisplaysReadinessAndPending(t *testing.T) {
	const status = " demo   unknown ·  working \x1b[32m●\x1b[0m  permission \x1b[33m◐\x1b[0m  idle ○  done ○  unrecognized ·  \x1b[2m│\x1b[0m turn: human"
	var members []turntaking.PaneReading
	for _, member := range []struct {
		name      string
		readiness turntaking.Readiness
	}{
		{"unknown", turntaking.Unknown},
		{"working", turntaking.Working},
		{"permission", turntaking.WaitingForPermission},
		{"idle", turntaking.Idle},
		{"done", turntaking.Done},
		{"unrecognized", turntaking.Readiness(255)},
	} {
		members = append(members, turntaking.PaneReading{
			Agent:     staffing.AgentRef{Member: staffing.MemberRef{Name: "demo-" + member.name}},
			Readiness: member.readiness,
		})
	}

	for _, tc := range []struct {
		name      string
		members   []turntaking.PaneReading
		pending   turntaking.PendingReading
		width     int
		wantFirst string
		wantThird string
	}{
		{name: "all marks", members: members, width: 120, wantFirst: status},
		{
			name: "boxed", members: members, width: 120, wantFirst: status,
			pending:   turntaking.PendingReading{Boxed: []string{"idle", "done"}},
			wantThird: " boxed for: idle, done",
		},
		{
			name: "clipped question", width: 13,
			pending:   turntaking.PendingReading{QuestionMember: "界界", Waiting: []string{"idle"}, Boxed: []string{"done"}},
			wantFirst: " demo   \x1b[2m│\x1b[0m tur",
			wantThird: " \x1b[1;33m?\x1b[0m asking 界",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			band := turnrex.NewBand("demo", func() int { return tc.width }, &out)
			band.Seen(tc.members)
			band.Draw(turntaking.DisplayReading{Holder: "human"}, tc.pending)
			want := "\x1b[?25l\x1b[2J\x1b[H" + tc.wantFirst + "\x1b[K\r\n \x1b[K\r\n" + tc.wantThird + "\x1b[K"
			if got := out.String(); got != want {
				t.Errorf("Draw = %q, want %q", got, want)
			}
		})
	}
}
