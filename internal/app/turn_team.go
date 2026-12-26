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
	choices, err := w.relay.teamCandidates(staffing.Run{Instance: w.team.String(), Launch: launch.Ref()})
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "relations", err.Error()))
	}
	byMember := make(map[staffing.MemberRef][]turntaking.Party)
	for _, member := range instance.Members() {
		if slices.Contains(w.graph.DefinedDestinations(member.Name), w.graph.Human.ID()) {
			byMember[member.Ref()] = choices
		}
	}
	instance.SetTeamCandidates(byMember)
}

func (r teamRelay) teamCandidates(run staffing.Run) ([]turntaking.Party, error) {
	relations, err := r.store.Relations()
	if err != nil {
		return nil, err
	}
	var choices []turntaking.Party
	others := relations.Of(run)
	for _, role := range []string{"parent", "pair"} {
		for _, other := range others {
			if other.Kind != role {
				continue
			}
			instance, err := name.ParseInstanceName(other.Run.Instance)
			if err != nil {
				return nil, err
			}
			reading, err := r.endpointRun(instance, other.Run.Launch)
			if err != nil {
				return nil, err
			}
			entry, err := entryMember(r.cat, reading)
			if err != nil {
				return nil, err
			}
			for _, part := range reading.Staffing().Participations() {
				if part.Label == entry.String() {
					choices = append(choices, turntaking.OutsideMember(staffing.TeamAddress{Instance: instance}, part.Member))
					break
				}
			}
		}
	}
	return choices, nil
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
