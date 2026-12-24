package turntaking

import (
	"slices"

	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TellSource describes how a command attributes its sender.
type TellSource uint8

// Sender sources describe the observation used for attribution.
const (
	TellFromOutside TellSource = iota
	TellFromName
	TellFromPane
)

// TellRequest is the input needed to choose a tell's parties and route.
type TellRequest struct {
	From, To, Body string
	Pane           staffing.PaneRef
	Dry            bool
}

// TellPlan determines which observations a tell needs before sending.
type TellPlan struct {
	Source      TellSource
	Outside     bool
	MissingBody bool
	preview     bool
}

// Plan chooses the explicit sender before using a live caller pane.
func (r TellRequest) Plan() TellPlan {
	p := TellPlan{Outside: NamesOutside(r.To), preview: r.Dry}
	p.MissingBody = !p.Outside && r.Body == ""
	switch {
	case r.From != "":
		p.Source = TellFromName
	case !r.Dry && r.Pane != "":
		p.Source = TellFromPane
	}
	return p
}

// NeedsSender reports whether handing to the human requires a member sender.
func (p TellPlan) NeedsSender(from string) bool {
	return p.Outside && !p.preview && from == ""
}

// TellPartyName is a known party's long and short spelling.
type TellPartyName struct{ Full, Short string }

// TellParties lists the parties available to a command in selection order.
type TellParties []TellPartyName

// Find prefers a short name to a complete name, preserving order within each.
func (p TellParties) Find(raw string) (string, bool) {
	for _, party := range p {
		if party.Short == raw {
			return party.Full, true
		}
	}
	for _, party := range p {
		if party.Full == raw {
			return party.Full, true
		}
	}
	return "", false
}

// Recipient also admits a matching registered hire with a known Recovery
// disposition. Reads are requested only for matching hires, in their order.
func (p TellParties) Recipient(raw string, hires TellParties, disposition func(string) recovery.RecipientDisposition) (string, bool) {
	if party, found := p.Find(raw); found {
		return party, true
	}
	for _, hire := range hires {
		if (hire.Short == raw || hire.Full == raw) && disposition(hire.Full).Valid() {
			return hire.Full, true
		}
	}
	return "", false
}

// TellOrigin carries the registered label to check for relocation and the
// attribution from Staffing's caller checks.
type TellOrigin struct {
	RegisteredLabel string
	Accepted        staffing.AcceptedTellOrigin
}

// Origin limits caller inference to the parties of this tell. Staffing still
// decides whether the pane belongs to the invocation it identifies.
func (p TellParties) Origin(launch *staffing.Launch, pane staffing.PaneRef, observed []staffing.PaneObservation) TellOrigin {
	var origin TellOrigin
	for _, invocation := range launch.Invocations() {
		if invocation.Pane == pane {
			origin.RegisteredLabel = invocation.Label
			break
		}
	}
	var candidates []staffing.PaneObservation
	for _, observation := range observed {
		if slices.ContainsFunc(p, func(party TellPartyName) bool { return party.Full == observation.Label }) {
			candidates = append(candidates, observation)
		}
	}
	origin.Accepted, _ = launch.ResolveTellOrigin(pane, candidates)
	return origin
}
