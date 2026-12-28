package app

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// TellInput names an unresolved recipient and optional sender. Dry mode
// resolves the plan from files without querying Rex.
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
	if out, handled, err := teamTellRoute(ctx, &in); handled {
		return out, err
	}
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
	pane := CurrentPane()
	plan := (turntaking.TellRequest{From: in.From, To: in.Member, Body: in.Body, Pane: staffing.PaneRef(pane), Dry: in.Dry}).Plan()
	out := TellResult{Human: plan.Outside}
	if plan.MissingBody {
		return out, i18n.Errorf("error.tell_needs_body")
	}
	switch plan.Source {
	case turntaking.TellFromName:
		from, found := parties.Find(in.From)
		if !found {
			return out, i18n.Errorf("error.tell_from_unknown", in.From)
		}
		out.From = domainname.Observe(from)
	case turntaking.TellFromOutside:
		// No sender observation is needed.
	case turntaking.TellFromPane:
		if err := inferTellOrigin(&out, read, parties, pane); err != nil {
			return out, err
		}
	}

	if out.Human {
		return out, tellHuman(r, out, in, plan)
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

func tellHuman(r *Resolved, out TellResult, in TellInput, plan turntaking.TellPlan) error {
	if in.Dry {
		run := staffing.Run{Instance: r.Instance.Name.String(), Launch: r.generation}
		if err := checkHumanHandoff(run); err != nil {
			return err
		}
		emit(in.Observe, Event{Text: i18n.T("send.dry_human")})
		return nil
	}
	if plan.NeedsSender(out.From.String()) {
		return i18n.Errorf("error.tell_human_from_person")
	}
	if err := recordInstanceTell(r, func(read staffingfile.Reading) error {
		if err := checkHumanHandoff(read.Run()); err != nil {
			return err
		}
		return recordTell(r.Instance.Name.Observation(), out, outsideTurnLabel, "", in.Now)
	}); err != nil {
		return err
	}
	emit(in.Observe, Event{Text: i18n.T("send.told_human")})
	return nil
}

func checkHumanHandoff(run staffing.Run) error {
	if run.Launch == "" {
		return nil
	}
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	relations, err := store.Relations()
	if err != nil {
		// An unavailable relation snapshot cannot identify a parent.
		return nil
	}
	parent, ok := relations.ParentOf(run)
	if !ok {
		return nil
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	model, _, err := turnfile.ReadInstance(turnfile.Path(dir, run.Instance))
	if err == nil && model != nil && model.Launch() == run.Launch && model.DirectHumanActive() {
		return nil
	}
	return i18n.Errorf("error.tell_human_with_parent", parent.Instance)
}

func inferTellOrigin(out *TellResult, read session, parties turntaking.TellParties, pane domainname.PaneID) error {
	observed := make([]staffing.PaneObservation, 0, len(read.Agents))
	for _, agent := range read.Agents {
		observed = append(observed, rexadapter.ObservedPane(agent.Name.String(), agent.PaneID.String()))
	}
	origin := parties.Origin(read.state.Staffing(), staffing.PaneRef(pane), observed)
	if origin.RegisteredLabel != "" {
		if err := read.refuseMovedPane(origin.RegisteredLabel); err != nil {
			return err
		}
	}
	if !origin.Accepted.Valid() {
		return i18n.Errorf("error.tell_from_unknown", pane)
	}
	out.From = domainname.Observe(origin.Accepted.Member().Name)
	out.originPane, out.originMember = pane.String(), origin.Accepted.Member()
	return nil
}

func findTellRecipient(r *Resolved, read session, driver *rexdriver.Rex, parties turntaking.TellParties, raw string) (domainname.Seen, error) {
	var hires turntaking.TellParties
	if driver != nil {
		for _, hire := range read.state.Workers() {
			hires = append(hires, tellPartyName(r.Instance.Name.Observation(), domainname.Observe(hire.Name)))
		}
	}
	party, found := parties.Recipient(raw, hires, func(worker string) recovery.RecipientDisposition {
		disposition, _ := recoveringRecipient(r, driver, read.state.Staffing(), domainname.Observe(worker))
		return disposition
	})
	if !found {
		return domainname.Seen{}, i18n.Errorf("error.tell_target_unknown", raw)
	}
	return domainname.Observe(party), nil
}

func sendTell(r *Resolved, driver *rexdriver.Rex, out *TellResult, in TellInput, text i18n.AgentText) error {
	return recordInstanceTell(r, func(run staffingfile.Reading) error {
		short := domainname.ShortIn(out.To, r.Instance.Name.Observation()).String()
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
			if err := recordTell(r.Instance.Name.Observation(), *out, short, string(text), in.Now); err != nil {
				return err
			}
			out.Queued = true
			emit(in.Observe, Event{Text: i18n.Tf("send.recovery_held", out.To.String()) + "\n"})
			return nil
		}
		emit(in.Observe, Event{Text: fmt.Sprintf(i18n.T("send.sent"), out.To.String(), text)})
		return recordTell(r.Instance.Name.Observation(), *out, short, "", in.Now)
	})
}

// tellRecoveryHint suggests only a restart supported by the observed placement.
func tellRecoveryHint(r *Resolved, driver *rexdriver.Rex, recipient staffing.AgentRef, paneRemains bool) string {
	member := recipient.Member.Name
	if _, err := r.Member(member); err != nil {
		return ""
	}
	teamInstance := r.Instance.Name.String()
	if paneRemains {
		return " " + i18n.Tf("send.recovery_refresh", member, teamInstance)
	}
	if _, found, err := driver.LocatePane(recipient.Pane); err == nil && !found {
		return " " + i18n.Tf("send.recovery_apply", member, teamInstance)
	}
	return ""
}

func resolveTell(ctx context.Context, in TellInput) (*Resolved, session, error) {
	if in.Dry {
		r, err := resolveMember(in.MemberInput, true)
		return r, session{}, err
	}
	read := readLocatedSession(ctx, in.Instance.String())
	r, err := resolveObservedMember(in.MemberInput, read)
	if err != nil {
		return nil, session{}, err
	}
	return r, read.ByInstance[r.Instance.Name.String()], nil
}

// tellParties supplies configured members and registered workers. A moved
// worker stays selectable so tell can explain how to return its pane.
func tellParties(r *Resolved, read session) turntaking.TellParties {
	teamInstance := r.Instance.Name.Observation()
	parties := make(turntaking.TellParties, 0, len(r.Starts))
	for _, s := range r.Starts {
		parties = append(parties, tellPartyName(teamInstance, s.Name.Observation()))
	}
	if read.Err != nil || read.state.Generation() != r.generation {
		return parties
	}
	launch := read.state.Staffing()
	if launch == nil {
		return parties
	}
	for _, worker := range rexadapter.TellWorkers(launch, read.Agents) {
		parties = append(parties, tellPartyName(teamInstance, worker))
	}
	for _, hire := range launch.Hires() {
		if _, moved := read.movedPane(hire.Name); moved {
			parties = append(parties, tellPartyName(teamInstance, domainname.Observe(hire.Name)))
		}
	}
	return parties
}

func tellPartyName(teamInstance, label domainname.Seen) turntaking.TellPartyName {
	return turntaking.TellPartyName{Full: label.String(), Short: domainname.ShortIn(label, teamInstance).String()}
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
	if recoveryfile.Load(recoveryfile.Path(dir, r.Instance.Name.String()), &record) != nil ||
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
func recordInstanceTell(r *Resolved, send func(staffingfile.Reading) error) error {
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	applied := false
	err = store.WithGeneration(r.ModelInstanceName(), r.generation, func(run staffingfile.Reading) error {
		applied = true
		return send(run)
	})
	if err == nil && !applied {
		return staffingfile.ErrRunChanged
	}
	return err
}
