package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

type teamRelay struct {
	store staffingfile.Store
	dir   string
	cat   *catalog.Catalog
}

type teamEndpoint struct {
	address staffing.TeamAddress
	member  staffing.MemberRef
}

func (p teamEndpoint) run() staffing.Run {
	return staffing.Run{Instance: p.address.Instance.String(), Launch: p.member.Launch}
}

func registeredTemplate(cat *catalog.Catalog, run staffingfile.Reading) (*templatefile.File, error) {
	cat, err := topologyCatalog(catalogOfRun(cat, run.Launch()), run)
	if err != nil {
		return nil, err
	}
	launch := run.Launch()
	def, err := cat.Template(launch.Template.String(), launch.Layer.String())
	if err != nil {
		return nil, err
	}
	if def.TeamYAML.Project().Compare(launch.TeamYAML) != place.Same {
		return nil, catalog.ErrNotFound
	}
	return def, nil
}

func entryMember(cat *catalog.Catalog, run staffingfile.Reading) (name.MemberName, error) {
	def, err := registeredTemplate(cat, run)
	if err != nil {
		return name.MemberName{}, err
	}
	for _, edge := range def.Graph.Out(def.Graph.Human.ID()) {
		if member, ok := def.Graph.Member(edge.To.Name); ok && member.ID() == edge.To {
			return member.Name, nil
		}
	}
	return name.MemberName{}, nil
}

func participation(run staffingfile.Reading, member staffing.MemberRef) (staffing.Participation, bool) {
	if run.Generation() != member.Launch || run.Generation() == "" {
		return staffing.Participation{}, false
	}
	for _, part := range run.Staffing().Participations() {
		if part.Member == member {
			return part, true
		}
	}
	return staffing.Participation{}, false
}

func (r teamRelay) endpoint(run staffingfile.Reading, part staffing.Participation) (teamEndpoint, error) {
	entry, err := entryMember(r.cat, run)
	if err != nil {
		return teamEndpoint{}, err
	}
	short, err := name.ParseMemberName(part.Label)
	if err != nil {
		return teamEndpoint{}, err
	}
	address := staffing.TeamAddress{Instance: run.Name()}
	if short != entry {
		address.Member = short
	}
	return teamEndpoint{address: address, member: part.Member}, nil
}

func (r teamRelay) recipient(run staffingfile.Reading, address staffing.TeamAddress) (teamEndpoint, error) {
	short := address.Member
	if short == (name.MemberName{}) {
		var err error
		short, err = entryMember(r.cat, run)
		if err != nil {
			return teamEndpoint{}, err
		}
		if short == (name.MemberName{}) {
			return teamEndpoint{}, i18n.Errorf("error.team_tell_no_entry", address.Instance)
		}
	}
	for _, part := range run.Staffing().Participations() {
		if part.Label == short.String() {
			return r.endpoint(run, part)
		}
	}
	return teamEndpoint{}, i18n.Errorf("error.tell_target_unknown", address.String())
}

func (r teamRelay) endpointRun(instance name.InstanceName, generation staffing.LaunchRef) (staffingfile.Reading, error) {
	run, exists, err := r.store.Read(instance)
	if err == nil && (!exists || run.Generation() != generation) {
		err = staffing.ErrRunChanged
	}
	return run, err
}

func (r teamRelay) related(from, to staffing.Run) error {
	relations, err := r.store.Relations()
	if err != nil {
		return err
	}
	if _, ok := relations.Between(from, to); !ok {
		return i18n.Errorf("error.team_tell_unrelated", from.Instance, to.Instance, to.Instance, from.Instance)
	}
	return nil
}

func (r teamRelay) deposit(from, to teamEndpoint, body string, at time.Time) error {
	matched := false
	err := r.store.WithGeneration(to.address.Instance, to.member.Launch, func(recipient staffingfile.Reading) error {
		matched = true
		if err := r.related(from.run(), to.run()); err != nil {
			return err
		}
		sender, _, err := r.store.Read(from.address.Instance)
		if err != nil {
			return err
		}
		if _, ok := participation(sender, from.member); !ok {
			return staffing.ErrRunChanged
		}
		if _, ok := participation(recipient, to.member); !ok {
			return staffing.ErrRunChanged
		}
		dir := turnfile.InboxDir(r.dir, to.address.Instance.String())
		reading, err := turnfile.InboxWatching(dir)
		if err != nil {
			return err
		}
		if !reading && turnfile.Watching(r.dir, to.address.Instance) {
			return i18n.Errorf("error.team_tell_old_watcher", to.address.Instance)
		}
		short := name.ShortIn(name.Observe(from.member.Name), from.address.Instance.Observation())
		text := string(i18n.Handedf("send.team_heading", from.address.Instance, short, from.address, body))
		return turnfile.WriteInbox(dir, turntaking.TeamMessage{
			Address: from.address, Sender: from.member, Recipient: to.member, At: at, Text: text,
		})
	})
	if err == nil && !matched {
		return staffing.ErrRunChanged
	}
	return err
}

// teamTellRoute leaves native local tell resolution in place for unqualified
// addresses, including historical names that cannot be used in @ addresses.
func teamTellRoute(ctx context.Context, in *TellInput) (TellResult, bool, error) {
	pane := CurrentPane()
	explicit := strings.HasPrefix(in.Member, "@")
	if !explicit && (in.Dry || pane.String() == "" || in.Instance.String() == "") {
		return TellResult{}, false, nil
	}
	store, err := staffingfile.Open()
	if err != nil {
		return TellResult{}, true, err
	}
	caller, err := store.Caller(staffing.PaneRef(pane))
	if err != nil {
		return TellResult{}, true, err
	}
	address, handled, err := tellTeamAddress(*in, caller, explicit)
	if err != nil || !handled {
		return TellResult{}, handled, err
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return TellResult{}, true, err
	}
	r := teamRelay{store: store, dir: dir, cat: in.Env.Catalog(source.Disk{})}
	run, exists, err := store.Read(address.Instance)
	if err != nil {
		return TellResult{}, true, err
	}
	if !exists {
		return TellResult{}, true, i18n.Errorf("error.team_not_running", address.Instance)
	}
	if caller.Run() != run.Run() {
		if err := r.related(caller.Run(), run.Run()); err != nil {
			return TellResult{}, true, err
		}
	}
	if !explicit {
		address, err = legacyTellAddress(run, in.Member)
		if err != nil {
			return TellResult{}, true, err
		}
	}
	to, err := r.recipient(run, address)
	if err != nil {
		return TellResult{}, true, err
	}
	if caller.Run() == run.Run() {
		in.Instance = selection.Unresolved(run.Name().String())
		in.Member = to.member.Name
		return TellResult{}, false, nil
	}
	out, err := r.sendCLI(ctx, *in, caller, to, pane)
	return out, true, err
}

func tellTeamAddress(in TellInput, caller staffingfile.Reading, explicit bool) (staffing.TeamAddress, bool, error) {
	var address staffing.TeamAddress
	if explicit {
		if err := address.UnmarshalText([]byte(in.Member)); err != nil {
			return address, true, err
		}
	} else {
		target, err := name.ParseInstanceName(in.Instance.String())
		if err != nil || caller.Generation() == "" || caller.Name() == target {
			return address, false, nil
		}
		if turntaking.NamesOutside(in.Member) {
			return address, true, i18n.Errorf("error.team_tell_human")
		}
		address.Instance = target
	}
	if address.Member != (name.MemberName{}) && turntaking.NamesOutside(address.Member.String()) {
		return address, true, i18n.Errorf("error.team_tell_human")
	}
	if caller.Generation() == "" {
		return address, true, i18n.Errorf("error.team_tell_sender")
	}
	return address, true, nil
}

func legacyTellAddress(run staffingfile.Reading, raw string) (staffing.TeamAddress, error) {
	var short string
	for _, part := range run.Staffing().Participations() {
		if part.Label == raw {
			short = part.Label
			break
		}
		if part.Member.Name == raw {
			short = part.Label
		}
	}
	if short == "" {
		return staffing.TeamAddress{}, i18n.Errorf("error.tell_target_unknown", raw)
	}
	member, err := name.ParseMemberName(short)
	return staffing.TeamAddress{Instance: run.Name(), Member: member}, err
}

func (r teamRelay) sendCLI(ctx context.Context, in TellInput, caller staffingfile.Reading, to teamEndpoint, pane name.PaneID) (TellResult, error) {
	var out TellResult
	if strings.TrimSpace(in.Body) == "" {
		return out, i18n.Errorf("error.tell_needs_body")
	}
	parts := caller.Staffing().Participations()
	index := slices.IndexFunc(parts, func(part staffing.Participation) bool { return part.Agent.Pane == staffing.PaneRef(pane) })
	if index < 0 {
		return out, i18n.Errorf("error.tell_from_unknown", pane)
	}
	part := parts[index]
	if !in.Dry {
		read := readLocatedSession(ctx, caller.Name().String())
		if read.Err != nil {
			return out, read.Err
		}
		view := read.forRun(caller)
		if view.Err != nil {
			return out, view.Err
		}
		if err := view.refuseMovedPane(part.Member.Name); err != nil {
			return out, err
		}
		var observed TellResult
		parties := turntaking.TellParties{{Full: part.Member.Name, Short: part.Label}}
		if err := inferTellOrigin(&observed, view, parties, pane); err != nil {
			return out, err
		}
		if observed.originMember != part.Member {
			return out, i18n.Errorf("error.tell_from_unknown", pane)
		}
	}
	from, err := r.endpoint(caller, part)
	if err != nil {
		return out, err
	}
	out.From, out.To = name.Observe(from.address.String()), name.Observe(to.address.String())
	if in.Dry {
		emit(in.Observe, Event{Text: i18n.Tf("send.dry", to.address, in.Body)})
		return out, nil
	}
	at := time.Now()
	if in.Now != nil {
		at = in.Now()
	}
	if err := r.deposit(from, to, in.Body, at); err != nil {
		return out, err
	}
	out.Queued = true
	err = r.store.WithGeneration(caller.Name(), caller.Generation(), func(staffingfile.Reading) error {
		return turnfile.WriteTell(turnfile.TellDir(r.dir, caller.Name().String()), turnfile.Tell{
			From: part.Label, To: "human", At: at, OriginPane: pane.String(), OriginMember: part.Member,
			TeamAddress: to.address, TeamMember: to.member,
		})
	})
	emit(in.Observe, Event{Text: i18n.Tf("send.team_queued", to.address)})
	return out, err
}
