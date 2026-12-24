package ops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
	"github.com/aq2bq/hergy/internal/ops/internal/team"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

const (
	handoffLines = 80
	// deliverWaitMS is how long a delivery waits to see the recipient working
	// before it counts as not landed.
	deliverWaitMS = 5000
)

// WatchInput selects the team and presentation sink for its watcher.
type WatchInput struct {
	Env  Environment
	Team target.Input

	Log     bool
	Width   func() int
	Observe func(Event)
}

// WatchTurns feeds Rex observations and queued notes into the turn rules,
// then performs the resulting actions and records them in the run's log.
func WatchTurns(ctx context.Context, in WatchInput) error {
	env := in.Env
	stdout := eventWriter{in.Observe}
	r, err := resolveTeam(env.Catalog(source.Disk{}), env.ProjectRoot, in.Team)
	if err != nil {
		return err
	}
	run, err := readTurnRun(r.ModelTeamName())
	if err != nil {
		return err
	}
	if run.Generation() != r.generation {
		return host.ErrUnbound
	}
	bound, err := host.Open(ctx, run)
	if err != nil {
		return err
	}
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	if in.Log {
		return printTurnsLog(r.Team.Name.String(), turns.LogPath(dir, r.Team.Name.String()), stdout)
	}
	logFile, err := openTurnsLog(turns.LogPath(dir, r.Team.Name.String()))
	if err != nil {
		return err
	}
	defer func() { _ = logFile.Close() }()
	w := newTurnWatcher(r.ModelTeamName(), r.Team.Definition.Graph, bound, turns.Path(dir, r.Team.Name.String()), &stampWriter{out: logFile, clock: time.Now})
	w.generation = run.Generation()
	store, err := runningstate.Open()
	if err != nil {
		return err
	}
	w.recovery = &turnRecovery{resolved: r, out: w.out, driver: bound, store: store,
		path:         recoveryfile.Path(dir, w.team.String()),
		lookupResume: func(kind agentkind.Kind) (harness.Resume, bool) { return harness.Lookup(kind).Resume() }}
	if err := recoveryfile.Load(w.recovery.path, &w.recovery.record); err != nil {
		return err
	}
	defer w.recovery.unlock()
	w.screen = &screen{out: stdout}
	if in.Width != nil {
		w.band.width = in.Width
	}
	defer w.screen.end()
	w.sessions = startSessionRecorder(r, w.clock, in.Observe)
	w.signals = turns.SignalDir(dir, r.Team.Name.String())
	w.tells = turns.TellDir(dir, r.Team.Name.String())
	var wired []string
	for _, start := range r.Starts {
		if start.Signal.Wired {
			wired = append(wired, start.Short.String())
		}
	}
	if err := w.load(); err != nil {
		return err
	}
	lock, err := turns.HoldWatcher(dir, w.team)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if pane := CurrentPane(); pane.String() != "" {
		registered, _ := run.RexAttempt(w.team.Observation().Watcher().String())
		if pane.String() != registered.BlockID {
			if block, err := rexid.ParseBlock(pane.String()); err == nil {
				defer turns.HoldWatcherPane(dir, w.team, block)()
			}
		}
	}
	fmt.Fprint(w.out, i18n.Tf("turns.watching", w.team, "Rex", w.state.Holder))
	if len(wired) > 0 {
		slices.Sort(wired)
		fmt.Fprint(w.out, i18n.Tf("turns.wired", strings.Join(wired, ", ")))
	}
	w.draw()
	return w.watchRex(ctx, bound)
}

// openTurnsLog opens the team's log for appending, making the directory.
func openTurnsLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// printTurnsLog prints the team's log as it stands (hergy turns --log).
func printTurnsLog(teamName, path string, stdout io.Writer) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprint(stdout, i18n.Tf("turns.log_missing", teamName, path))
		return nil
	}
	if err != nil {
		return err
	}
	_, err = stdout.Write(raw)
	return err
}

func hirersIn(state runningstate.State) (map[string]string, map[string]domainname.Seen) {
	out := map[string]string{}
	names := map[string]domainname.Seen{}
	for _, member := range state.Members() {
		names[member.Short] = observedname.Observe(member.Name)
	}
	for _, worker := range state.Workers() {
		name := observedname.Observe(worker.Name)
		short := domainname.ShortIn(name, state.Name().Observation()).String()
		names[short] = name
		out[short] = worker.From
	}
	return out, names
}

// turnWatcher is one team's watcher: its current state, the last observation,
// and the terminal operations for actions.
type turnWatcher struct {
	team       domainname.TeamName
	graph      *definition.Graph
	terminal   turnPrompter
	generation runningstate.Generation
	path       string
	out        io.Writer
	read       func() (tabs []team.Tab, agents []terminal.Agent, agentsRead bool, err error)
	sessions   *sessionlog.Recorder
	recovery   *turnRecovery
	hirers     map[string]string
	clock      func() time.Time
	state      *turns.State
	model      *turntaking.Team
	prev       []turntaking.PaneReading
	names      map[string]domainname.Seen
	signals    string
	tells      string
	// band is the picture the pane shows, and screen where it is drawn; no
	// screen draws nothing (the tests read the log alone).
	band   *band
	screen *screen
}

func newTurnWatcher(teamName domainname.TeamName, graph *definition.Graph, h turnPrompter, path string, out io.Writer) *turnWatcher {
	return &turnWatcher{
		team: teamName, graph: graph, terminal: h, path: path, out: out,
		hirers: map[string]string{}, clock: time.Now,
		names: map[string]domainname.Seen{},
		band:  newBand(teamName.String()),
	}
}

type turnPrompter interface {
	PromptWait(domainname.Target, i18n.AgentText, int) error
	ConfirmPrompt(domainname.Target, i18n.AgentText) error
}

// draw redraws the band from the state and what the band noted.
func (w *turnWatcher) draw() {
	if w.screen == nil {
		return
	}
	w.screen.draw(w.band.render(w.state, w.band.width()))
}

func (w *turnWatcher) load() error {
	model, view, err := turnfile.Read(w.path)
	if err != nil {
		return err
	}
	if view.Team == "" {
		view = turntaking.LegacyState{Team: w.team.String(), Holder: turns.Human}
	}
	w.state, w.model = &view, model
	return nil
}

// tick checks the observation and its generation before removing queued inputs.
func (w *turnWatcher) tick(exits ...staffing.AgentExited) {
	tabs, agents, agentsRead, err := w.readTick()
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		w.band.failed(err.Error())
		w.draw()
		return
	}
	if !agentsRead {
		return
	}
	run, tells, signals, ready := w.turnInputs()
	if !ready {
		return
	}
	w.hirers, w.names = hirersIn(run)
	// Retain recipients witnessed in worker tabs or named panes, even when
	// their agents have ended. These are observations, not reconstructed inputs.
	for _, tab := range tabs {
		if worker, ok := tab.Label.WorkerIn(w.team.Observation()); ok {
			w.names[worker.Short().String()] = worker.Agent()
		}
		if tab.Label.String() == w.team.String() {
			for _, pane := range tab.Panes {
				if domainname.BelongsTo(pane, w.team.Observation()) {
					w.names[domainname.ShortIn(pane, w.team.Observation()).String()] = pane
				}
			}
		}
	}
	now := w.observe(agents)
	at := w.clock()
	changed, err := w.prepareTurnModel(run, agents, at)
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		return
	}
	changed = w.applyTurnEdges() || changed
	tickStart := w.model.LogLength()
	w.band.seen(now)
	var panes []staffing.PaneObservation
	for _, observation := range agents {
		panes = append(panes, staffing.PaneObservation{Label: observation.Name.String(), Pane: staffing.PaneRef(observation.PaneID.String())})
	}
	for _, note := range tells {
		if tell := w.modelTell(run, note, panes); tell != nil {
			action := turns.Action{Kind: turns.Told, From: tell.From.Label(), To: tell.To.Label()}
			w.act(action)
			w.band.note(action, w.clock())
		}
	}
	changed = w.observeTurnExits(exits) || changed
	readings := w.modelPanes(now)
	effects := w.model.ReadPanes(turntaking.PaneReadings{Before: w.prev, Now: readings, At: at, Signals: signals,
		Reply: func(ref staffing.AgentRef, _ turntaking.StopKind) string {
			return w.reportedReply(domainname.ShortIn(observedname.Observe(ref.Member.Name), w.team.Observation()).String(), agents)
		}})
	for _, effect := range effects {
		if action, ok := w.modelAction(effect); ok {
			w.act(action)
			w.band.note(action, w.clock())
		}
	}
	changed = w.settleTurnExits(run, at) || changed
	changed = changed || len(tells) != 0 || len(signals) != 0 || len(effects) != 0 ||
		tickStart != w.model.LogLength() || !slices.Equal(w.prev, readings)
	w.prev = readings
	view := w.model.LegacyProjection(w.team.String())
	w.state = &view
	if changed {
		if err := turnfile.Write(w.path, w.team.String(), w.model); err != nil {
			fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		}
	}
	w.draw()
}

func (w *turnWatcher) turnInputs() (run runningstate.State, tells []turns.Tell, signals []staffing.AcceptedTurnDone, ready bool) {
	take := func(current runningstate.State) error {
		run, ready = current, true
		if w.tells != "" {
			var err error
			tells, err = turns.TakeTells(w.tells)
			if err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
			}
		}
		if w.signals != "" {
			_, err := turns.TakeReadySignals(w.signals, func(sig turns.Signal) turns.NoteAction {
				accepted, action := signalForRun(current, sig)
				if action == turns.TakeNote {
					signals = append(signals, accepted)
				}
				return action
			})
			if err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
			}
		}
		return nil
	}
	store, err := runningstate.Open()
	if err == nil {
		err = store.WithGeneration(w.team, w.generation, take)
	}
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
	}
	return
}

func signalForRun(run runningstate.State, sig turns.Signal) (staffing.AcceptedTurnDone, turns.NoteAction) {
	short, err := domainname.ParseMemberName(sig.Member)
	if err != nil {
		return staffing.AcceptedTurnDone{}, turns.DiscardNote
	}
	accepted, disposition := run.AcceptTurnDone(staffing.TurnDoneSignal{
		Launch: staffing.LaunchRef(sig.Generation), Label: domainname.RunningNames(run.Name().Ref()).Member(short),
		ID: staffing.InvocationID(sig.Attempt), Pane: staffing.PaneRef(sig.Block), At: sig.At, Text: sig.Text, Source: sig.Source,
	})
	switch disposition {
	case staffing.AwaitingPlacement:
		return staffing.AcceptedTurnDone{}, turns.KeepNote
	case staffing.SignalAccepted:
		return accepted, turns.TakeNote
	default:
		return staffing.AcceptedTurnDone{}, turns.DiscardNote
	}
}

func (w *turnWatcher) readTick() (tabs []team.Tab, agents []terminal.Agent, agentsRead bool, err error) {
	read := func() ([]sessionlog.LiveAgent, bool) {
		tabs, agents, agentsRead, err = w.read()
		if err != nil || !agentsRead {
			return nil, false
		}
		agents = teamAgents(tabs, agents, w.team.Observation())
		if w.sessions == nil {
			return nil, true
		}
		workerTabs := make(map[string]bool)
		for _, tab := range tabs {
			workerTabs[tab.ID] = domainname.IsWorkerTab(tab.Label, w.team.Observation())
		}
		live := make([]sessionlog.LiveAgent, 0, len(agents))
		for _, agent := range agents {
			live = append(live, sessionlog.LiveAgent{Agent: agent, Worker: workerTabs[agent.TabID]})
		}
		return live, true
	}
	if w.sessions == nil {
		read()
	} else {
		w.sessions.Watch(read)
	}
	return
}

func (w *turnWatcher) observe(live []terminal.Agent) []turns.Agent {
	out := make([]turns.Agent, 0, len(live))
	for _, agent := range live {
		short := domainname.ShortIn(agent.Name, w.team.Observation()).String()
		w.names[short] = agent.Name
		_, completes := harness.Lookup(agent.Kind).DoneReply()
		out = append(out, turns.Agent{
			Name: short, Hirer: w.hirers[short], Status: agent.Status, Seq: agent.Seq,
			DoneCloses: completes, StatusAt: agent.StatusAt,
		})
	}
	return out
}

func (w *turnWatcher) reportedReply(name string, agents []terminal.Agent) string {
	for _, agent := range agents {
		if agent.Name != w.names[name] {
			continue
		}
		read, ok := harness.Lookup(agent.Kind).DoneReply()
		if !ok {
			return ""
		}
		_, kind, ref, id := agent.Session.Parts()
		if (kind != agent.Kind.String() || ref != "id" || id == "") && w.sessions != nil {
			_, worker := w.hirers[name]
			id = w.sessions.ResumeID(agent, worker)
		}
		reply, err := read(context.Background(), id)
		if err == nil {
			return reply
		}
		return ""
	}
	return ""
}

func (w *turnWatcher) act(action turns.Action) {
	route := routeText(action)
	switch action.Kind {
	case turns.Deliver:
		w.deliver(action, route)
	case turns.Box:
		fmt.Fprint(w.out, i18n.Tf("turns.boxed", action.From, action.To, route))
	case turns.ToHuman:
		w.toHuman(action, route)
	case turns.Ask:
		w.ask(action, route)
	case turns.Told:
		fmt.Fprint(w.out, i18n.Tf("turns.told", w.party(action.From), w.party(action.To)))
	case turns.Rested:
		fmt.Fprint(w.out, i18n.Tf("turns.rested", action.From, route))
	case turns.Passed:
		// The tell's own line said it; nothing more to say.
	case turns.Started:
		fmt.Fprint(w.out, i18n.Tf("turns.started", action.To))
	case turns.Dropped:
		fmt.Fprint(w.out, i18n.Tf("turns.dropped", action.From, action.Source))
	}
}

// party is a name as the band writes it: a member's short name, or the human.
func (w *turnWatcher) party(name string) string {
	if name == turns.Human {
		return i18n.T("send.who_human")
	}
	return name
}

// toHuman prints why the human came to hold the turn.
func (w *turnWatcher) toHuman(action turns.Action, route string) {
	switch action.Why {
	case turns.WhySilent:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_silent", action.From, waitingText(action.Waiting), route))
	case turns.WhyNobody:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_nobody", action.From, route))
	case turns.WhyUnclear:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_unclear", action.From, route))
	default:
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_edge", action.From, route))
	}
}

// waitingText names who waits for a member's answer, for the band.
func waitingText(waiting []string) string {
	if len(waiting) == 0 {
		return ""
	}
	return i18n.Tf("turns.waiting_for", strings.Join(waiting, ", "))
}

// ask puts hergy's question to the member whose turn ended unhanded: who is
// the result for? The answer is read at its next stop. A question that cannot
// be put (the member is blocked, or never starts) leaves the turn with the
// human, saying why.
func (w *turnWatcher) ask(action turns.Action, route string) {
	target, targetErr := w.target(action.To)
	// The question is the member's to read, so it is in the handed language; the
	// line about it below is the person's.
	cands := append(append([]string(nil), action.Candidates...), string(i18n.Handed("send.who_human")), string(i18n.Handed("turns.nobody")))
	var waiting i18n.AgentText
	if len(action.Waiting) > 0 {
		waiting = i18n.Handedf("turns.waiting_for", strings.Join(action.Waiting, ", "))
	}
	text := i18n.Handedf("turns.question", waiting, strings.Join(cands, string(i18n.Handed("turns.or"))))
	fmt.Fprint(w.out, i18n.Tf("turns.asked", action.To, waitingText(action.Waiting), route))
	err := targetErr
	if err == nil {
		err = w.terminal.PromptWait(target, text, deliverWaitMS)
	}
	if err != nil {
		if action.ModelQuestion != nil {
			w.model.QuestionFailed(action.ModelQuestion, w.clock())
		} else {
			w.state.Unanswered(action.To, w.clock())
		}
		fmt.Fprint(w.out, i18n.Tf("turns.to_human_unanswered", action.To, err.Error()))
	}
}

func routeText(action turns.Action) string {
	if action.Route == turns.RouteSignal {
		return i18n.Tf("turns.route_signal", action.Source)
	}
	return ""
}

// deliver prompts the recipient and waits to see it working; a delivery that
// does not land is tried once more, then the human holds the turn (d-b4b5). A
// delivery the member's answer decided says so after the line.
func (w *turnWatcher) deliver(action turns.Action, route string) {
	if route != "" {
		route = i18n.Tf("turns.route_answer", route)
	}
	text := w.handoffText(action.Messages)
	target, targetErr := w.target(action.To)
	err := targetErr
	if err == nil {
		err = w.terminal.ConfirmPrompt(target, text)
	}
	if err == nil {
		if action.ModelDelivery != nil {
			w.model.DeliveryReceived(action.ModelDelivery)
		}
		fmt.Fprint(w.out, i18n.Tf("turns.delivered", action.From, action.To, strings.Count(string(text), "\n")+1, route))
		return
	}
	if terminal.Is(err, terminal.NotReady) ||
		terminal.Is(err, terminal.Gone) && target != nil && w.recovering(target.String()) {
		if action.ModelDelivery != nil {
			w.model.RequeueDelivery(action.ModelDelivery)
		}
		return
	}
	if terminal.Is(err, terminal.Unconfirmed) {
		fmt.Fprintln(w.out, text)
	}
	if action.ModelDelivery != nil {
		w.model.DeliveryFailed(action.ModelDelivery, w.clock())
	} else {
		w.state.Undelivered(w.clock())
	}
	fmt.Fprint(w.out, i18n.Tf("turns.to_human_undelivered", action.From, action.To, err.Error()))
}

func (w *turnWatcher) recovering(member string) bool {
	if w.recovery == nil {
		return false
	}
	record := w.recovery.record
	return record.Pending(staffing.LaunchRef(w.generation.String()), record.Instance, member)
}

// target uses a witnessed recipient first. Only a model member or worker can
// be constructed when no observation remains. An invalid orphan in an old turn
// record follows the same absent-recipient path without asking Rex (decision 5).
func (w *turnWatcher) target(short string) (domainname.Target, error) {
	if seen := w.names[short]; seen.String() != "" {
		return seen, nil
	}
	if member, ok := w.graph.Member(short); ok {
		if target, err := w.team.Member(member.Name); err == nil {
			return target, nil
		}
	}
	if worker, err := domainname.ParseWorkerName(short); err == nil {
		if target, err := w.team.Worker(worker); err == nil {
			return target, nil
		}
	}
	return nil, i18n.Errorf("error.no_member", short)
}

// handoffText is the message a recipient gets: one member's text, or everything
// the box held, each part naming who wrote it and where the whole pane is.
func (w *turnWatcher) handoffText(msgs []turns.Message) i18n.AgentText {
	if slices.ContainsFunc(msgs, func(m turns.Message) bool { return m.Direct }) {
		parts := make([]string, 0, len(msgs))
		for _, m := range msgs {
			if m.Direct {
				parts = append(parts, m.Text)
			} else {
				parts = append(parts, string(w.handoffText([]turns.Message{m})))
			}
		}
		return i18n.AgentText(strings.Join(parts, "\n\n"))
	}
	if len(msgs) == 1 {
		m := msgs[0]
		return i18n.Handedf("turns.handoff", m.From, m.From, lastLines(m.Text, handoffLines), "")
	}
	parts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		parts = append(parts, string(i18n.Handedf("turns.handoff_one_of_many", m.From, "", lastLines(m.Text, handoffLines))))
	}
	return i18n.Handedf("turns.handoff_many", len(msgs), strings.Join(parts, "\n\n"))
}

func lastLines(text string, n int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
