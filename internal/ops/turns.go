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

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	observedname "github.com/aq2bq/hergy/internal/ops/internal/name"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/host"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/ops/internal/team"
	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	"github.com/aq2bq/hergy/internal/screenlog"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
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
	bound, err := host.OpenLaunch(ctx, run.Staffing())
	if err != nil {
		return err
	}
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	if in.Log {
		return printTurnsLog(r.Team.Name.String(), turnfile.LogPath(dir, r.Team.Name.String()), stdout)
	}
	logFile, err := openTurnsLog(turnfile.LogPath(dir, r.Team.Name.String()))
	if err != nil {
		return err
	}
	defer func() { _ = logFile.Close() }()
	w := newTurnWatcher(r.ModelTeamName(), r.Team.Definition.Graph, bound, turnfile.Path(dir, r.Team.Name.String()), &stampWriter{out: logFile, clock: time.Now})
	w.generation = run.Generation()
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	w.recovery = &turnRecovery{resolved: r, out: w.out, driver: bound, store: store,
		watch:        &recoveryfile.Watch{Path: recoveryfile.Path(dir, w.team.String())},
		lookupResume: func(kind agentkind.Kind) (harness.Resume, bool) { return harness.Lookup(kind).Resume() }}
	if err := w.recovery.watch.Load(); err != nil {
		return err
	}
	defer w.recovery.watch.ReleaseRestart()
	w.screen = &screen{out: stdout}
	if in.Width != nil {
		w.band.width = in.Width
	}
	defer w.screen.end()
	w.sessions = startSessionRecorder(r, w.clock, in.Observe)
	w.signals = turnfile.SignalDir(dir, r.Team.Name.String())
	w.tells = turnfile.TellDir(dir, r.Team.Name.String())
	var wired []string
	for _, start := range r.Starts {
		if start.Signal.Wired {
			wired = append(wired, start.Short.String())
		}
	}
	if err := w.load(); err != nil {
		return err
	}
	lock, err := turnfile.HoldWatcher(dir, w.team)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if pane := CurrentPane(); pane.String() != "" {
		registered, _ := run.RexAttempt(w.team.Observation().Watcher().String())
		if pane.String() != registered.BlockID {
			if block, err := rexid.ParseBlock(pane.String()); err == nil {
				defer turnfile.HoldWatcherPane(dir, w.team, block)()
			}
		}
	}
	fmt.Fprint(w.out, i18n.Tf("turns.watching", w.team, "Rex", w.display().Holder))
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

func hirersIn(launch *staffing.Launch) (map[string]string, map[string]domainname.Seen) {
	out := map[string]string{}
	names := map[string]domainname.Seen{}
	if launch == nil {
		return out, names
	}
	for _, member := range launch.ReceivedPrompts() {
		names[member.Short] = observedname.Observe(member.Name)
	}
	for _, worker := range launch.Hires() {
		name := observedname.Observe(worker.Name)
		short := domainname.ShortIn(name, launch.Name().Observation()).String()
		names[short] = name
		out[short] = worker.From
	}
	return out, names
}

// turnWatcher is one team's watcher: its current state, the last observation,
// and the terminal operations for actions.
type turnWatcher struct {
	team       domainname.TeamName
	graph      *settings.Graph
	terminal   turnPrompter
	generation staffing.LaunchRef
	path       string
	out        io.Writer
	read       func() (tabs []team.Tab, agents []staffingrex.Agent, agentsRead bool, err error)
	sessions   *sessionlog.Recorder
	recovery   *turnRecovery
	hirers     map[string]string
	clock      func() time.Time
	legacy     *turnfile.LegacyState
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

func newTurnWatcher(teamName domainname.TeamName, graph *settings.Graph, h turnPrompter, path string, out io.Writer) *turnWatcher {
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
func (w *turnWatcher) display() turntaking.DisplayReading {
	if w.model != nil {
		return w.model.DisplayReading()
	}
	if w.legacy != nil {
		return w.legacy.DisplayReading()
	}
	return turntaking.DisplayReading{Holder: outsideTurnLabel}
}

func (w *turnWatcher) draw() {
	if w.screen == nil {
		return
	}
	var pending string
	if w.model != nil {
		pending = modelPendingLine(w.model.Members())
	} else if w.legacy != nil {
		pending = legacyPendingLine(w.legacy)
	}
	w.screen.draw(w.band.render(w.display(), pending, w.band.width()))
}

func (w *turnWatcher) load() error {
	model, legacy, err := turnfile.ReadTeam(w.path)
	if err != nil {
		return err
	}
	w.legacy, w.model = legacy, model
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
	at := w.clock()
	launch, tells, signals, changed, ready := w.turnInputs(agents, at)
	if !ready {
		return
	}
	w.hirers, w.names = hirersIn(launch)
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
	changed = w.applyTurnEdges() || changed
	tickStart := w.model.LogLength()
	var panes []staffing.PaneObservation
	for _, observation := range agents {
		panes = append(panes, staffing.PaneObservation{Label: observation.Name.String(), Pane: staffing.PaneRef(observation.PaneID.String())})
	}
	for _, note := range tells {
		if tell := w.modelTell(launch, note, panes); tell != nil {
			w.tellRecorded(tell)
		}
	}
	changed = w.observeTurnExits(exits) || changed
	readings := w.modelPanes(agents)
	w.band.seen(readings)
	effects := w.model.ReadPanes(turntaking.PaneReadings{Before: w.prev, Now: readings, At: at, Signals: signals,
		Reply: func(ref staffing.AgentRef, _ turntaking.StopKind) string {
			return w.reportedReply(domainname.ShortIn(observedname.Observe(ref.Member.Name), w.team.Observation()).String(), agents)
		}})
	for _, effect := range effects {
		w.act(effect)
	}
	changed = w.settleTurnExits(launch, at) || changed
	changed = changed || len(tells) != 0 || len(signals) != 0 || len(effects) != 0 ||
		tickStart != w.model.LogLength() || !slices.Equal(w.prev, readings)
	w.prev = readings
	if changed {
		if err := turnfile.Write(w.path, w.team.String(), w.model); err != nil {
			fmt.Fprint(w.out, i18n.Tf("turns.save_error", err.Error()))
		}
	}
	w.draw()
}

func (w *turnWatcher) turnInputs(agents []staffingrex.Agent, at time.Time) (launch *staffing.Launch, tells []turnfile.Tell, signals []staffing.AcceptedTurnDone, changed, ready bool) {
	take := func(current staffingfile.Reading) error {
		currentLaunch := current.Staffing()
		if currentLaunch == nil {
			return staffingfile.ErrRunChanged
		}
		var err error
		changed, err = w.prepareTurnModel(currentLaunch, agents, at)
		if err != nil {
			return err
		}
		launch, ready = currentLaunch, true
		if w.tells != "" {
			var err error
			tells, err = turnfile.TakeTells(w.tells)
			if err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
			}
		}
		if w.signals != "" {
			_, err := turnfile.TakeReadySignals(w.signals, func(sig turnfile.Signal) turnfile.NoteAction {
				accepted, action := signalForLaunch(launch, sig)
				if action == turnfile.TakeNote {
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
	store, err := staffingfile.Open()
	if err == nil {
		err = store.WithGeneration(w.team, w.generation, take)
	}
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
	}
	return
}

func signalForLaunch(launch *staffing.Launch, sig turnfile.Signal) (staffing.AcceptedTurnDone, turnfile.NoteAction) {
	short, err := domainname.ParseMemberName(sig.Member)
	if err != nil {
		return staffing.AcceptedTurnDone{}, turnfile.DiscardNote
	}
	accepted, disposition := launch.AcceptTurnDone(staffing.TurnDoneSignal{
		Launch: staffing.LaunchRef(sig.Generation), Label: domainname.RunningNames(launch.Name().Ref()).Member(short),
		ID: staffing.InvocationID(sig.Attempt), Pane: staffing.PaneRef(sig.Block), At: sig.At, Text: sig.Text, Source: sig.Source,
	})
	switch disposition {
	case staffing.AwaitingPlacement:
		return staffing.AcceptedTurnDone{}, turnfile.KeepNote
	case staffing.SignalAccepted:
		return accepted, turnfile.TakeNote
	default:
		return staffing.AcceptedTurnDone{}, turnfile.DiscardNote
	}
}

func (w *turnWatcher) readTick() (tabs []team.Tab, agents []staffingrex.Agent, agentsRead bool, err error) {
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

func (w *turnWatcher) reportedReply(name string, agents []staffingrex.Agent) string {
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

func (w *turnWatcher) recovering(member string) bool {
	if w.recovery == nil {
		return false
	}
	record := w.recovery.watch.Record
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
