package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"slices"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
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
	var driver *rexdriver.Rex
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
		out.From, err = turnrex.FindTellParty(r.Team.Name.Observation(), parties, in.From)
		if err != nil {
			return out, i18n.Errorf("error.tell_from_unknown", in.From)
		}
	} else if pane := CurrentPane(); !in.Dry && pane != "" {
		if err := inferTellOrigin(&out, read, parties, pane); err != nil {
			return out, err
		}
	}

	if out.Human {
		if in.Dry {
			emit(in.Observe, Event{Text: i18n.T("send.dry_human")})
			return out, nil
		}
		if out.From.String() == "" {
			return out, i18n.Errorf("error.tell_human_from_person")
		}
		if err := recordTeamTell(r, func(staffingfile.Reading) error {
			return recordTell(r.Team.Name.Observation(), out, outsideTurnLabel, "", in.Now)
		}); err != nil {
			return out, err
		}
		emit(in.Observe, Event{Text: i18n.T("send.told_human")})
		return out, nil
	}
	out.To, err = findTellRecipient(r, read, driver, parties, in.Member)
	if err != nil {
		return out, err
	}
	if err := read.refuseMovedPane(out.To.String()); err != nil {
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

func inferTellOrigin(out *TellResult, read session, parties []domainname.Seen, pane domainname.PaneID) error {
	for _, invocation := range read.state.Staffing().Invocations() {
		if invocation.Pane == staffing.PaneRef(pane) {
			if err := read.refuseMovedPane(invocation.Label); err != nil {
				return err
			}
			break
		}
	}
	observed := make([]staffing.PaneObservation, 0, len(read.Agents))
	for _, agent := range read.Agents {
		if slices.Contains(parties, agent.Name) {
			observed = append(observed, rexadapter.ObservedPane(agent.Name.String(), agent.PaneID.String()))
		}
	}
	origin, accepted := read.state.ResolveTellOrigin(staffing.PaneRef(pane), observed)
	if !accepted {
		return i18n.Errorf("error.tell_from_unknown", pane)
	}
	out.From = domainname.Observe(origin.Member().Name)
	out.originPane, out.originMember = pane.String(), origin.Member()
	return nil
}

func findTellRecipient(r *Resolved, read session, driver *rexdriver.Rex, parties []domainname.Seen, raw string) (domainname.Seen, error) {
	party, err := turnrex.FindTellParty(r.Team.Name.Observation(), parties, raw)
	if err == nil || driver == nil {
		return party, err
	}
	for _, hired := range read.state.Workers() {
		worker := domainname.Observe(hired.Name)
		_, workerErr := turnrex.FindTellParty(r.Team.Name.Observation(), []domainname.Seen{worker}, raw)
		if workerErr == nil {
			disposition, _ := recoveringRecipient(r, driver, read.state.Staffing(), worker)
			if disposition.Valid() {
				return worker, nil
			}
		}
	}
	return party, err
}

func sendTell(r *Resolved, driver *rexdriver.Rex, out *TellResult, in TellInput, text i18n.AgentText) error {
	return recordTeamTell(r, func(run staffingfile.Reading) error {
		short := domainname.ShortIn(out.To, r.Team.Name.Observation()).String()
		if err := driver.Prompt(out.To, text); err != nil {
			observation := turnrex.DeliveryObservation(err)
			if !observation.NeedsRecipientDisposition() {
				return err
			}
			disposition, paneRemains := recoveringRecipient(r, driver, run.Staffing(), out.To)
			if disposition.ReplacementRuledOut() {
				message := i18n.Tf("send.recovery_not_held", out.To.String())
				message += tellRecoveryHint(r, driver, disposition.Agent(), paneRemains)
				return errors.New(message)
			}
			if !observation.HoldsTellDuringRecovery(disposition) {
				return err
			}
			if err := recordTell(r.Team.Name.Observation(), *out, short, string(text), in.Now); err != nil {
				return err
			}
			out.Queued = true
			emit(in.Observe, Event{Text: i18n.Tf("send.recovery_held", out.To.String()) + "\n"})
			return nil
		}
		emit(in.Observe, Event{Text: fmt.Sprintf(i18n.T("send.sent"), out.To.String(), text)})
		return recordTell(r.Team.Name.Observation(), *out, short, "", in.Now)
	})
}

// tellRecoveryHint suggests only a restart supported by the observed placement.
func tellRecoveryHint(r *Resolved, driver *rexdriver.Rex, recipient staffing.AgentRef, paneRemains bool) string {
	member := recipient.Member.Name
	if _, err := r.Member(member); err != nil {
		return ""
	}
	team := r.Team.Name.String()
	if paneRemains {
		return " " + i18n.Tf("send.recovery_refresh", member, team)
	}
	if _, found, err := driver.LocatePane(recipient.Pane); err == nil && !found {
		return " " + i18n.Tf("send.recovery_apply", member, team)
	}
	return ""
}

func resolveTell(ctx context.Context, in TellInput) (*Resolved, session, error) {
	if in.Dry {
		r, err := resolveMember(in.MemberInput, true)
		return r, session{}, err
	}
	read := readLocatedSession(ctx, in.Team.String())
	r, err := resolveObservedMember(in.MemberInput, read)
	if err != nil {
		return nil, session{}, err
	}
	return r, read.ByTeam[r.Team.Name.String()], nil
}

// tellParties selects configured members and registered workers. A moved
// worker stays selectable so tell can explain how to return its pane.
func tellParties(r *Resolved, read session) []domainname.Seen {
	parties := make([]domainname.Seen, 0, len(r.Starts))
	for _, s := range r.Starts {
		parties = append(parties, s.Name.Observation())
	}
	if read.Err != nil || read.state.Generation() != r.generation {
		return parties
	}
	launch := read.state.Staffing()
	if launch == nil {
		return parties
	}
	parties = append(parties, rexadapter.TellWorkers(launch, read.Agents)...)
	for _, hire := range launch.Hires() {
		if _, moved := read.movedPane(hire.Name); moved {
			parties = append(parties, domainname.Observe(hire.Name))
		}
	}
	return parties
}

func recordTell(teamName domainname.Seen, sender TellResult, to, body string, now func() time.Time) error {
	dir, err := statefile.DefaultDir()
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

func recoveringRecipient(r *Resolved, driver *rexdriver.Rex, launch *staffing.Launch, member domainname.Seen) (recovery.RecipientDisposition, bool) {
	agent, registered := launch.Agent(member.String())
	if !registered {
		return recovery.RecipientDisposition{}, false
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return recovery.RecipientDisposition{}, false
	}
	var record recovery.Record
	if recoveryfile.Load(recoveryfile.Path(dir, r.Team.Name.String()), &record) != nil ||
		record.Generation != agent.Ref.Member.Launch || record.Instance == "" {
		return recovery.RecipientDisposition{}, false
	}
	instance, err := driver.Instance()
	if err != nil {
		return recovery.RecipientDisposition{}, false
	}
	paneRemains := false
	disposition := record.RecipientDisposition(recovery.ServerInstance(instance), agent.Ref, func() recovery.Presence {
		presence, found := recoveryrex.NewPaneReader(driver).RecipientPresence(agent.Ref)
		paneRemains = found
		return presence
	})
	return disposition, paneRemains
}

// Keep the Rex watcher from taking a fast hook before the tell is recorded.
func recordTeamTell(r *Resolved, send func(staffingfile.Reading) error) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	applied := false
	err = store.WithGeneration(r.ModelTeamName(), r.generation, func(run staffingfile.Reading) error {
		applied = true
		return send(run)
	})
	if err == nil && !applied {
		return staffingfile.ErrRunChanged
	}
	return err
}
