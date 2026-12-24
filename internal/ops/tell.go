package ops

import (
	"context"
	"fmt"
	"time"

	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/screenlog"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// TellInput names an unresolved recipient and optional sender. Dry mode keeps
// the existing definition-only contract: it reads neither Rex nor workers.
type TellInput struct {
	MemberInput
	From, Body string
	Now        func() time.Time
}

// TellResult names the observed parties of a completed tell.
type TellResult struct {
	From, To     domainname.Seen
	Human        bool
	Queued       bool
	originPane   string
	originMember staffing.MemberRef
}

// Tell resolves both parties, sends once and records the handoff for the
// watcher. Its existing turn rules apply equally to members and hired workers.
func Tell(ctx context.Context, in TellInput) (TellResult, error) {
	r, read, err := resolveTell(ctx, in)
	if err != nil {
		return TellResult{}, err
	}
	var driver *host.Rex
	if !in.Dry {
		driver, err = operationDriver(ctx, r)
		if err != nil {
			return TellResult{}, err
		}
	}
	parties := tellParties(r, read)
	out := TellResult{Human: turntaking.NamesOutside(in.Member)}
	if !out.Human && in.Body == "" {
		return out, i18n.Errorf("error.tell_needs_body")
	}
	if in.From != "" {
		out.From, err = findTellParty(r.Team.Name.Observation(), parties, in.From)
		if err != nil {
			return out, i18n.Errorf("error.tell_from_unknown", in.From)
		}
	} else if pane := CurrentPane(); !in.Dry && pane != "" {
		observed := make([]staffing.PaneObservation, 0, len(read.Agents))
		for _, agent := range read.Agents {
			if slices.Contains(parties, agent.Name) {
				observed = append(observed, rexadapter.ObservedPane(agent.Name.String(), agent.PaneID.String()))
			}
		}
		origin, accepted := read.state.ResolveTellOrigin(staffing.PaneRef(pane), observed)
		if !accepted {
			return out, i18n.Errorf("error.tell_from_unknown", pane)
		}
		out.From = observedname.Observe(origin.Member().Name)
		out.originPane, out.originMember = pane.String(), origin.Member()
	}

	if out.Human {
		if in.Dry {
			emit(in.Observe, Event{Text: i18n.T("send.dry_human")})
			return out, nil
		}
		if out.From.String() == "" {
			return out, i18n.Errorf("error.tell_human_from_person")
		}
		if err := recordTeamTell(r, func() error { return recordTell(r.Team.Name.Observation(), out, outsideTurnLabel, "", in.Now) }); err != nil {
			return out, err
		}
		emit(in.Observe, Event{Text: i18n.T("send.told_human")})
		return out, nil
	}
	out.To, err = findTellRecipient(r, read, driver, parties, in.Member)
	if err != nil {
		return out, err
	}
	text := sendText(out.From.String(), i18n.AgentText(in.Body))
	if in.Dry {
		emit(in.Observe, Event{Text: fmt.Sprintf(i18n.T("send.dry"), out.To.String(), text)})
		return out, nil
	}
	emit(in.Observe, Event{Text: pluginNote()})
	err = sendTell(r, driver, &out, in, text)

	return out, err
}

func findTellRecipient(r *Resolved, read session, driver *host.Rex, parties []domainname.Seen, raw string) (domainname.Seen, error) {
	party, err := findTellParty(r.Team.Name.Observation(), parties, raw)
	if err == nil || driver == nil {
		return party, err
	}
	for _, hired := range read.state.Workers() {
		worker := observedname.Observe(hired.Name)
		_, workerErr := findTellParty(r.Team.Name.Observation(), []domainname.Seen{worker}, raw)
		if workerErr == nil && recoveringRecipient(r, driver, worker) {
			return worker, nil
		}
	}
	return party, err
}

func sendTell(r *Resolved, driver *host.Rex, out *TellResult, in TellInput, text i18n.AgentText) error {
	return recordTeamTell(r, func() error {
		short := domainname.ShortIn(out.To, r.Team.Name.Observation()).String()
		if err := driver.Prompt(out.To, text); err != nil {
			if (terminal.Is(err, terminal.NoStatus) || terminal.Is(err, terminal.Gone)) && recoveringRecipient(r, driver, out.To) {
				if err := recordTell(r.Team.Name.Observation(), *out, short, string(text), in.Now); err != nil {
					return err
				}
				out.Queued = true
				emit(in.Observe, Event{Text: i18n.Tf("send.recovery_held", out.To.String()) + "\n"})
				return nil
			}
			return err
		}
		emit(in.Observe, Event{Text: fmt.Sprintf(i18n.T("send.sent"), out.To.String(), text)})
		return recordTell(r.Team.Name.Observation(), *out, short, "", in.Now)
	})
}

func findTellParty(team domainname.Seen, parties []domainname.Seen, raw string) (domainname.Seen, error) {
	// The short spelling wins, as it does for definition members.
	for _, p := range parties {
		if domainname.ShortIn(p, team).String() == raw {
			return p, nil
		}
	}
	for _, p := range parties {
		if p.String() == raw {
			return p, nil
		}
	}
	return domainname.Seen{}, i18n.Errorf("error.tell_target_unknown", raw)
}

func resolveTell(ctx context.Context, in TellInput) (*Resolved, session, error) {
	if in.Dry {
		r, err := resolveMember(in.MemberInput, true)
		return r, session{}, err
	}
	read := readNamedSession(ctx, in.Team.String())
	r, err := resolveObservedMember(in.MemberInput, read)
	if err != nil {
		return nil, session{}, err
	}
	return r, read.ByTeam[r.Team.Name.String()], nil
}

// tellParties includes a worker only when current state, worker tab and live
// agent agree. A similarly prefixed foreign pane does not become a sender.
func tellParties(r *Resolved, read session) []domainname.Seen {
	parties := make([]domainname.Seen, 0, len(r.Starts))
	for _, s := range r.Starts {
		parties = append(parties, s.Name.Observation())
	}
	if read.Err != nil || read.state.Generation() != r.generation {
		return parties
	}
	live := map[domainname.Seen]bool{}
	for _, a := range read.Agents {
		live[a.Name] = true
	}
	tabs := map[domainname.Seen]bool{}
	for _, tab := range read.Tabs {
		if _, ok := tab.Label.WorkerIn(r.Team.Name.Observation()); ok {
			tabs[tab.Label] = true
		}
	}
	seen := map[domainname.Seen]bool{}
	for _, hired := range read.state.Workers() {
		worker := observedname.Observe(hired.Name)
		if live[worker] && tabs[observedname.Observe(hired.Tab)] && !seen[worker] {
			parties = append(parties, worker)
			seen[worker] = true
		}
	}
	return parties
}

func recordTell(teamName domainname.Seen, sender TellResult, to, body string, now func() time.Time) error {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	from := ""
	if sender.From.String() != "" {
		from = domainname.ShortIn(sender.From, teamName).String()
	}
	if now == nil {
		now = time.Now
	}
	return turnfile.WriteTell(turnfile.TellDir(dir, teamName.String()), turnfile.Tell{From: from, To: to, At: now(), Body: body, OriginPane: sender.originPane, OriginMember: sender.originMember})
}

func recoveringRecipient(r *Resolved, driver *host.Rex, member domainname.Seen) bool {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return false
	}
	var record recovery.Record
	if recoveryfile.Load(recoveryfile.Path(dir, r.Team.Name.String()), &record) != nil ||
		record.Generation != staffing.LaunchRef(r.generation.String()) || record.Instance == "" {
		return false
	}
	instance, err := driver.Instance()
	return err == nil && record.Pending(staffing.LaunchRef(r.generation.String()), instance, member.String())
}

// Keep the Rex watcher from taking a fast hook before the tell is recorded.
func recordTeamTell(r *Resolved, send func() error) error {
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	applied := false
	err = store.WithGeneration(r.ModelTeamName(), r.generation, func(runningstate.State) error {
		applied = true
		return send()
	})
	if err == nil && !applied {
		return runningstate.ErrRunChanged
	}
	return err
}
