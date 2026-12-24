package turns

import "time"

// Signal is a harness's own word that a member's turn ended (r-378e): hergy
// turn-done writes one when Claude Code's Stop hook, Codex's notify or
// opencode's plugin calls it, with the turn's last reply. The watcher reads
// signals after checking the run: a signal ends the turn independently of status,
// and its text is what is handed on (d-ef1d).
type Signal struct {
	// Member is the short name of the member or worker whose turn ended.
	Member string    `json:"member"`
	At     time.Time `json:"at"`
	// Text is the last reply of the turn, as the harness gave it.
	Text string `json:"text"`
	// Source is which harness spoke: claude, codex or opencode.
	Source     string `json:"source"`
	Generation string `json:"generation,omitempty"`
	Attempt    string `json:"attempt,omitempty"`
	Block      string `json:"block,omitempty"`
}

// SignalGrace is how long a wired member's stop, as Rex sees it, waits for
// the harness's signal before the pane is read instead (d-5f1a): the signal is
// written before the harness goes idle, so it is normally there first, and one
// that is not within this time is not coming.
const SignalGrace = 5 * time.Second
