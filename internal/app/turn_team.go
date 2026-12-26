package app

import (
	"fmt"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

func (w *turnWatcher) applyTeamCandidates(launch *staffing.Launch) {
	if w.relay == nil {
		return
	}
	instance := w.watch.Instance()
	choices, failures, err := w.relay.teamCandidates(staffing.Run{Instance: w.team.String(), Launch: launch.Ref()})
	w.reportTeamCandidateErrors(failures, err)
	byMember := make(map[staffing.MemberRef][]turntaking.Party)
	for _, member := range instance.Members() {
		if slices.Contains(w.graph.DefinedDestinations(member.Name), w.graph.Human.ID()) {
			byMember[member.Ref()] = choices
		}
	}
	instance.SetTeamCandidates(byMember)
}

func (w *turnWatcher) reportTeamCandidateErrors(failures []error, relationsErr error) {
	if relationsErr != nil {
		line := i18n.Tf("turns.read_error", "relations", relationsErr.Error())
		if line != w.relationsReadError {
			fmt.Fprint(w.out, line)
			w.relationsReadError = line
		}
		return
	}
	w.relationsReadError = ""
	var current []string
	for _, err := range failures {
		line := i18n.Tf("turns.read_error", "relations", err.Error())
		if !slices.Contains(w.teamCandidateErrors, line) {
			fmt.Fprint(w.out, line)
		}
		current = append(current, line)
	}
	w.teamCandidateErrors = current
}

func (r teamRelay) teamCandidates(run staffing.Run) ([]turntaking.Party, []error, error) {
	relations, err := r.store.Relations()
	if err != nil {
		return nil, nil, err
	}
	var choices []turntaking.Party
	var failures []error
	others := relations.Of(run)
	for _, role := range []string{"parent", "pair"} {
		for _, other := range others {
			if other.Kind != role {
				continue
			}
			party, err := r.teamCandidate(other.Run)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", other.Run.Instance, err))
			} else if party != (turntaking.Party{}) {
				choices = append(choices, party)
			}
		}
	}
	return choices, failures, nil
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
