package transcript

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ReceivedPrompt reports whether the referenced session contains this input
// after the send began.
func (l Locations) ReceivedPrompt(ctx context.Context, agent, kind, id string, sentAt time.Time, prompt string) bool {
	if ctx.Err() != nil || strings.TrimSpace(prompt) == "" {
		return false
	}
	records, err := l.Read(ctx, agent, kind, id)
	return err == nil && ctx.Err() == nil && slices.ContainsFunc(records.Events, func(event Event) bool {
		return event.Kind == Received && event.At.After(sentAt) && matchesPrompt(agent, event.Body, prompt)
	})
}

var claudePasteOpen = regexp.MustCompile(`^<pasted_content id="([[:xdigit:]]+)">$`)

func matchesPrompt(agent, body, prompt string) bool {
	body, prompt = strings.TrimSpace(body), strings.TrimSpace(prompt)
	if body == prompt {
		return true
	}
	if agent != "claude" {
		return false
	}
	// Claude can enclose a multi-line paste in matching pasted_content
	// markers. Match the recorded envelope as a whole.
	open, rest, found := strings.Cut(body, "\n")
	if !found {
		return false
	}
	match := claudePasteOpen.FindStringSubmatch(open)
	if match == nil {
		return false
	}
	content, closed := strings.CutSuffix(rest, "\n</pasted_content id=\""+match[1]+"\">")
	return closed && strings.TrimSpace(content) == prompt
}
