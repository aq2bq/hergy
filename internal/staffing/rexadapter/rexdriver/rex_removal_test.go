package rexdriver

import (
	"fmt"
	"testing"
)

func TestRexFeedRemovalDuringStatusRead(t *testing.T) {
	event := fmt.Sprintf(`{"type":"event","seq":1,"payload":{"type":"session_event","payload":{"session_id":%q,"event":{"type":"block_event","payload":{"block_id":%q,"creator_name":"com.superlogical.terminal","name":"program_status_removed","payload":{"ids":[""],"reason":"clear"}}}}}}`, feedSession, feedBlock)
	late := feedReply(0, `{"records":[{"id":"","app":"codex","owner":{"pid":7,"name":"codex"},"state":"blocked","title":"old","updated_at":"2026-12-22T00:00:00Z"}]}`)
	endpoint := feedSocket(t, []feedScript{
		{"session.attach", []string{feedReply(0, `{"view":`+feedView(1, "demo")+`}`)}},
		processStep(0),
		{"com.superlogical.terminal.program_status", []string{event, late}},
		{"com.superlogical.terminal.program_status", []string{feedReply(1, `{"records":[]}`)}},
	})
	feed, err := feedTeam(t).TurnFeed(t.Context(), endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer feed.Close()
	got, _, err := feed.Current(t.Context())
	if err != nil || len(got.Agents) != 1 {
		t.Fatalf("agents=%d err=%v", len(got.Agents), err)
	}
	agent := got.Agents[0]
	if agent.Status != "" || agent.Title != "" || !agent.StatusAt.IsZero() {
		t.Fatalf("removed report still visible: state=%q title=%q at=%v", agent.Status, agent.Title, agent.StatusAt)
	}
}
