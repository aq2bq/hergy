package app

import (
	"fmt"
	"maps"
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

func (r teamRelay) teamCandidates(run staffing.Run) ([]turntaking.Party, map[staffing.Run]error, error) {
	relations, err := r.store.Relations()
	if err != nil {
		return nil, nil, err
	}
	var choices []turntaking.Party
	var failures map[staffing.Run]error
	others := relations.Of(run)
	for _, role := range []string{"parent", "pair"} {
		for _, other := range others {
			if other.Kind != role {
				continue
			}
			party, err := r.teamCandidate(other.Run)
			if err != nil {
				if failures == nil {
					failures = make(map[staffing.Run]error)
				}
				failures[other.Run] = fmt.Errorf("%s: %w", other.Run.Instance, err)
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
