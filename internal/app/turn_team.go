package app

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func (w *turnWatcher) applyTeamCandidates(run staffing.Run) (staffing.Relations, error) {
	if w.relay == nil {
		return staffing.Relations{}, nil
	}
	relations, err := w.relay.store.Relations()
	var choices turntaking.TeamCandidates
	var failures map[staffing.Run]error
	if err == nil {
		choices, failures = w.relay.teamCandidates(run, relations)
	}
	w.reportTeamCandidateErrors(failures, err)
	instance := w.watch.Instance()
	byMember := make(map[staffing.MemberRef]turntaking.TeamCandidates)
	for _, member := range instance.Members() {
		if slices.Contains(w.graph.DefinedDestinations(member.Name), w.graph.Human.ID()) {
			byMember[member.Ref()] = choices
		}
	}
	_, hasParent := relations.ParentOf(run)
	instance.SetTeamCandidates(byMember, hasParent)
	return relations, err
}

func (w *turnWatcher) returnMissingTeamHolder(run staffing.Run, relations staffing.Relations, at time.Time) {
	if w.relay == nil {
		return
	}
	instance := w.watch.Instance()
	held := instance.DisplayTurn()
	address, recipient, ok := held.TeamRecipient()
	if !ok {
		return
	}
	if _, linked := relations.Between(run, recipient); linked {
		return
	}
	// A down retires the relation before removing the registration. Wait
	// for the recipient's name lock before distinguishing a down from unlink.
	why := turntaking.RecipientExited
	err := w.relay.store.WithGeneration(address.Instance, recipient.Launch, func(staffingfile.Reading) error {
		why = ""
		return nil
	})
	if err != nil {
		return
	}
	relations, err = w.relay.store.Relations()
	if err != nil {
		return
	}
	if _, linked := relations.Between(run, recipient); !linked && instance.ReturnTurnFromTeam(held, why, at) {
		w.teamReturnLog = i18n.Tf("turns.team_holder_returned", address)
	}
}

func (w *turnWatcher) reportTeamCandidateErrors(failures map[staffing.Run]error, relationsErr error) {
	if relationsErr != nil {
		w.reportTeamReadError(staffing.Run{}, relationsErr)
		return
	}
	maps.DeleteFunc(w.teamReadErrors, func(run staffing.Run, _ []string) bool { return failures[run] == nil })
	for run, err := range failures {
		w.reportTeamReadError(run, err)
	}
}

func (w *turnWatcher) reportTeamReadError(run staffing.Run, err error) {
	line := i18n.Tf("turns.read_error", "relations", err.Error())
	if slices.Contains(w.teamReadErrors[run], line) {
		return
	}
	if w.teamReadErrors == nil {
		w.teamReadErrors = make(map[staffing.Run][]string)
	}
	w.teamReadErrors[run] = append(w.teamReadErrors[run], line)
	fmt.Fprint(w.out, line)
}

func (r teamRelay) teamCandidates(run staffing.Run, relations staffing.Relations) (turntaking.TeamCandidates, map[staffing.Run]error) {
	var choices turntaking.TeamCandidates
	failures := make(map[staffing.Run]error)
	for _, other := range relations.Of(run) {
		var destination *turntaking.Party
		switch other.Kind {
		case "parent":
			destination = &choices.Parent
		case "pair":
			destination = &choices.Pair
		default:
			continue
		}
		party, err := r.teamCandidate(other.Run)
		if err != nil {
			failures[other.Run] = fmt.Errorf("%s: %w", other.Run.Instance, err)
		} else {
			*destination = party
		}
	}
	return choices, failures
}

func (r teamRelay) teamCandidate(run staffing.Run) (turntaking.Party, error) {
	instance, err := name.ParseInstanceName(run.Instance)
	if err != nil {
		return turntaking.Party{}, err
	}
	reading, err := r.endpointRun(instance, run.Launch)
	if err != nil {
		return turntaking.Party{}, err
	}
	entry, err := entryMember(r.cat, reading)
	if err != nil {
		return turntaking.Party{}, err
	}
	for _, part := range reading.Staffing().Participations() {
		if part.Label == entry.String() {
			return turntaking.OutsideMember(staffing.TeamAddress{Instance: instance}, part.Member), nil
		}
	}
	return turntaking.Party{}, nil
}

func (w *turnWatcher) sendTeamAnswer(reply turntaking.TeamReply) error {
	run, err := w.relay.endpointRun(w.team, reply.Sender.Launch)
	if err != nil {
		return err
	}
	part, ok := participation(run, reply.Sender)
	if !ok {
		return staffing.ErrRunChanged
	}
	from, err := w.relay.endpoint(run, part)
	if err != nil {
		return err
	}
	to := teamEndpoint{address: reply.Address, member: reply.Recipient}
	return w.relay.deposit(from, to, reply.Text, reply.At)
}
