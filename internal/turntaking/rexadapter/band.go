package rexadapter

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// The band is what the watcher shows in its own pane (r-4e04, d-1a54ca): three
// lines, redrawn in place, so a person reads the relay at a glance and the pane
// stays small. The sentences the watcher used to print there go to the team's
// log file instead (statefile.LogPath), stamped with the time; this file only reads
// the state and the actions and draws.
//
//	 sig   lead ○   dev ●   spec ○  │ turn: dev (from lead) │ waiting: lead → dev
//	 21:28:47 lead→dev →   21:29:11 dev→human ✓
//	 ? asking dev (lead waiting)
//
// Line 1: the team, each member's state (● working, ○ stopped, ◐ blocked,
// · unknown), who holds the turn and from whom, who waits for whose answer.
// Line 2: the latest handoffs, oldest left, as many as fit; each is the time,
// from→to and a mark (→ handed, ✓ to the human, ? asked, ⟲ rested, ✗ not
// delivered, unclear or silent). Line 3: only while hergy asks or waits, or
// when a read failed.

const (
	// bandLines is how many lines the band draws; hergy up cuts the watcher's
	// pane to bandRows (the lines and one spare, so writing the last line never
	// scrolls the first away).
	bandLines = 3
	// bandEvents is how many handoffs the band remembers; fewer may fit.
	bandEvents = 12
	// bandDefaultWidth is used when the pane's width cannot be read.
	bandDefaultWidth = 100
)

// bandEvent is one handoff as the band shows it.
type bandEvent struct {
	At       time.Time
	From, To string
	Mark     string
}

// Band is the watcher's picture of the relay.
type Band struct {
	team    string
	members []turntaking.PaneReading
	events  []bandEvent
	problem string // the last read error, until the next good read
	width   func() int
	screen  screen
}

// NewBand prepares the pane display. A nil writer keeps the display off.
func NewBand(team string, width func() int, out io.Writer) *Band {
	if width == nil {
		width = func() int { return bandDefaultWidth }
	}
	return &Band{team: team, width: width, screen: screen{out: out}}
}

// Seen records the current member readings and clears the last read error.
func (b *Band) Seen(now []turntaking.PaneReading) {
	b.members = now
	b.problem = ""
}

// Failed shows a read error until the next good observation.
func (b *Band) Failed(text string) { b.problem = strings.TrimSpace(text) }

// Note records a display mark for an event the watcher has logged.
func (b *Band) Note(from, to, mark string, at time.Time) {
	b.events = append(b.events, bandEvent{At: at, From: from, To: to, Mark: mark})
	if len(b.events) > bandEvents {
		b.events = b.events[len(b.events)-bandEvents:]
	}
}

// Draw refreshes the watcher's pane.
func (b *Band) Draw(display turntaking.DisplayReading, pending turntaking.PendingReading) {
	if b.screen.out != nil {
		b.screen.draw(b.render(display, pendingLine(pending), b.width()))
	}
}

// End restores the cursor after the pane display stops.
func (b *Band) End() { b.screen.end() }

// render draws the band as bandLines plain lines, each at most width cells.
func (b *Band) render(display turntaking.DisplayReading, pending string, width int) []string {
	if b.problem != "" {
		pending = " ! " + b.problem
	}
	lines := []string{b.statusLine(display), b.eventsLine(width), pending}
	for i := range lines {
		lines[i] = clip(lines[i], width)
	}
	return lines
}

func (b *Band) statusLine(display turntaking.DisplayReading) string {
	var sb strings.Builder
	sb.WriteString(" " + b.team + "  ")
	for _, m := range b.members {
		sb.WriteString(" " + domainname.ShortIn(domainname.Observe(m.Agent.Member.Name), domainname.Observe(b.team)).String() + " " + stateMark(m.Readiness) + " ")
	}
	sb.WriteString(" │ turn: " + bandParty(display.Holder))
	if display.From != "" && display.From != display.Holder {
		sb.WriteString(" (from " + bandParty(display.From) + ")")
	}
	if len(display.Waits) > 0 {
		sb.WriteString(" │ waiting: " + strings.Join(display.Waits, ", "))
	}
	return sb.String()
}

// eventsLine fits the latest events in from the right: the newest is always
// shown, older ones as the width allows.
func (b *Band) eventsLine(width int) string {
	var parts []string
	used := 1
	for _, v := range slices.Backward(b.events) {
		part := eventText(v)
		w := cells(part)
		if len(parts) > 0 && used+3+w > width {
			break
		}
		if len(parts) == 0 {
			used += w
		} else {
			used += 3 + w
		}
		parts = append([]string{part}, parts...)
	}
	return " " + strings.Join(parts, "   ")
}

func pendingLine(pending turntaking.PendingReading) string {
	if pending.QuestionMember != "" {
		return bandQuestionLine(pending.QuestionMember, pending.Waiting)
	}
	return bandBoxLine(pending.Boxed)
}

func bandQuestionLine(member string, waiting []string) string {
	return " ? asking " + member + " (" + strings.Join(waiting, ", ") + " waiting)"
}

func bandBoxLine(members []string) string {
	if len(members) == 0 {
		return ""
	}
	return " boxed for: " + strings.Join(members, ", ")
}

func eventText(ev bandEvent) string {
	who := ""
	switch {
	case ev.From != "" && ev.To != "":
		who = bandParty(ev.From) + "→" + bandParty(ev.To)
	case ev.From != "":
		who = bandParty(ev.From)
	default:
		who = bandParty(ev.To)
	}
	return ev.At.Format("15:04:05") + " " + who + " " + ev.Mark
}

func stateMark(status turntaking.Readiness) string {
	switch status {
	case turntaking.Working:
		return "●"
	case turntaking.WaitingForPermission:
		return "◐"
	case turntaking.Idle, turntaking.Done:
		return "○"
	case turntaking.Unknown:
		return "·"
	}
	return "·"
}

// bandParty is a name as the band writes it. The band's own words (turn,
// waiting, human, asking) are English in every language: they are labels a
// person reads at a glance, and a translated label reads worse than the word
// they already know (d-1a54ca's follow-up, 2026-11-10).
func bandParty(name string) string { return name }

// cells is how many terminal cells a string takes: East Asian wide runes two,
// the rest one. Close enough for a band that is clipped, not aligned.
func cells(s string) int {
	n := 0
	for _, r := range s {
		n += runeCells(r)
	}
	return n
}

func runeCells(r rune) int {
	switch {
	case r < 0x1100:
		return 1
	case r >= 0x3000 && r <= 0x30FF: // CJK punctuation, hiragana, katakana (the prolonged sound mark among them)
		return 2
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hangul, r):
		return 2
	case r >= 0xFF00 && r <= 0xFF60, r >= 0xFFE0 && r <= 0xFFE6: // fullwidth forms
		return 2
	}
	return 1 // box drawing and the marks ● ○ ◐ ✓ ✗ ⟲: one cell in most terminals
}

// clip cuts a string to width cells.
func clip(s string, width int) string {
	if width <= 0 {
		return ""
	}
	n := 0
	for i, r := range s {
		w := runeCells(r)
		if n+w > width {
			return s[:i]
		}
		n += w
	}
	return s
}

// screen draws the band in place: it clears the pane once, then rewrites the
// same lines from the top on every draw, and never ends the last line, so the
// pane does not scroll.
type screen struct {
	out   io.Writer
	begun bool
}

func (s *screen) draw(lines []string) {
	if !s.begun {
		fmt.Fprint(s.out, "\x1b[?25l\x1b[2J")
		s.begun = true
	}
	var sb strings.Builder
	sb.WriteString("\x1b[H")
	for i, line := range lines {
		sb.WriteString(styled(line) + "\x1b[K")
		if i < len(lines)-1 {
			sb.WriteString("\r\n")
		}
	}
	fmt.Fprint(s.out, sb.String())
}

// end shows the cursor again when the watcher stops.
func (s *screen) end() {
	if s.begun {
		fmt.Fprint(s.out, "\x1b[?25h\r\n")
	}
}

// styled colours the marks and dims the separators; the text itself is left
// as it is, so the plain line is what render measured.
func styled(line string) string {
	r := strings.NewReplacer(
		"●", "\x1b[32m●\x1b[0m",
		"◐", "\x1b[33m◐\x1b[0m",
		"│", "\x1b[2m│\x1b[0m",
		" ? ", " \x1b[1;33m?\x1b[0m ",
		" ✗", " \x1b[31m✗\x1b[0m",
		" ! ", " \x1b[31m!\x1b[0m ",
	)
	return r.Replace(line)
}
