package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	recoveryrex "github.com/aq2bq/hergy/internal/recovery/rexadapter"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnrex "github.com/aq2bq/hergy/internal/turntaking/rexadapter"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// WatchInput selects the team instance and presentation sink for its watcher.
type WatchInput struct {
	Env      environment.Env
	Instance target.Input

	Log     bool
	Width   func() int
	Observe func(Event)
}

// WatchTurns feeds Rex observations and queued notes into the turn rules,
// then performs the resulting actions and records them in the run's log.
func WatchTurns(ctx context.Context, in WatchInput) error {
	env := in.Env
	stdout := eventWriter{in.Observe}
	r, err := resolveInstance(env.Catalog(source.Disk{}), env.ProjectRoot, in.Instance)
	if err != nil {
		return err
	}
	run, err := readTurnRun(r.ModelInstanceName())
	if err != nil {
		return err
	}
	if run.Generation() != r.generation {
		return rexdriver.ErrUnbound
	}
	bound, err := rexdriver.OpenLaunch(ctx, run.Staffing())
	if err != nil {
		return err
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	if in.Log {
		return printTurnsLog(r.Instance.Name.String(), turnfile.LogPath(dir, r.Instance.Name.String()), stdout)
	}
	logFile, err := turnfile.OpenLog(turnfile.LogPath(dir, r.Instance.Name.String()))
	if err != nil {
		return err
	}
	defer func() { _ = logFile.Close() }()
	w := newTurnWatcher(r.ModelInstanceName(), r.Instance.Template.Graph, bound, turnfile.Path(dir, r.Instance.Name.String()), turnfile.StampLog(logFile, time.Now))
	w.generation = run.Generation()
	store, err := staffingfile.Open()
	if err != nil {
		return err
	}
	w.relay = &teamRelay{store: store, dir: dir, cat: env.Catalog(source.Disk{})}
	w.recovery = &turnRecovery{resolved: r, out: w.out, driver: recoveryrex.NewPaneReader(bound), sessions: bound, store: store,
		watch:        &recoveryfile.Watch{Path: recoveryfile.Path(dir, w.team.String())},
		lookupResume: func(kind agentkind.Kind) (harness.Resume, bool) { return harness.Lookup(kind).Resume() }}
	if err := w.recovery.watch.Load(); err != nil {
		return err
	}
	defer w.recovery.watch.ReleaseRestart()
	w.band = newTurnBand(w.team.String(), in.Width, stdout)
	defer w.band.End()
	w.sessions = startSessionRecorder(r, w.clock, in.Observe)
	w.signals = turnfile.SignalDir(dir, r.Instance.Name.String())
	w.tells = turnfile.TellDir(dir, r.Instance.Name.String())
	w.inbox = turnfile.InboxDir(dir, r.Instance.Name.String())
	if err := w.claimInbox(); err != nil {
		return err
	}
	defer w.closeInbox()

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

// printTurnsLog prints the log or reports its absence to the caller.
func printTurnsLog(teamName, path string, stdout io.Writer) error {
	if found, err := turnfile.CopyLog(path, stdout); err != nil {
		return err
	} else if !found {
		fmt.Fprint(stdout, i18n.Tf("turns.log_missing", teamName, path))
	}
	return nil
}

func hirersIn(launch *staffing.Launch) (map[string]string, map[string]domainname.Seen) {
	out := map[string]string{}
	names := map[string]domainname.Seen{}
	if launch == nil {
		return out, names
	}
	for _, member := range launch.ReceivedPrompts() {
		names[member.Input.Short] = domainname.Observe(member.Input.Agent.Member.Name)
	}
	for _, worker := range launch.Hires() {
		name := domainname.Observe(worker.Name)
		short := domainname.ShortIn(name, launch.Name().Observation()).String()
		names[short] = name
		out[short] = worker.From
	}
	return out, names
}

// turnWatcher is one team instance's watcher: its current state, the last observation,
// and the terminal operations for actions.
type turnWatcher struct {
	team       domainname.InstanceName
	graph      *settings.Graph
	terminal   turnrex.Prompter
	generation staffing.LaunchRef
	watch      *turnfile.Watch
	out        io.Writer
	read       func() (tabs []staffingrex.InstanceTab, agents []staffingrex.Agent, agentsRead bool, err error)
	sessions   *sessionlog.Recorder
	recovery   *turnRecovery
	relay      *teamRelay
	clock      func() time.Time
	signals    string
	tells      string
	inbox      string
	inboxLock  *os.File
	inboxItems []turnfile.InboxItem
	inboxDirty bool
	inboxRetry time.Time
	band       *turnrex.Band

	teamReadErrors map[staffing.Run][]string
	teamReturnLog  string
}

func newTurnWatcher(teamName domainname.InstanceName, graph *settings.Graph, h turnrex.Prompter, path string, out io.Writer) *turnWatcher {
	return &turnWatcher{
		team: teamName, graph: graph, terminal: h, watch: &turnfile.Watch{Path: path}, out: out,
		clock: time.Now,
		band:  newTurnBand(teamName.String(), nil, nil),
	}
}

func newTurnBand(teamInstance string, width func() int, out io.Writer) *turnrex.Band {
	return turnrex.NewBand(teamInstance, width, out, display.BandReadinessMark)
}

func (w *turnWatcher) display() turntaking.DisplayReading { return w.watch.Display() }

func (w *turnWatcher) draw() { w.band.Draw(w.display(), w.watch.Pending()) }

func (w *turnWatcher) load() error { return w.watch.Load() }

// tick checks the observation and its generation before removing queued inputs.
func (w *turnWatcher) tick(exits ...staffing.AgentExited) {
	agents, agentsRead, err := w.readTick()
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "Rex", err.Error()))
		w.band.Failed(err.Error())
		w.draw()
		return
	}
	if !agentsRead {
		return
	}
	at := w.clock()
	launch, tells, signals, changed, ready := w.turnInputs(at)
	if !ready {
		return
	}
	_, names := hirersIn(launch)
	for _, invocation := range launch.Invocations() {
		label := domainname.Observe(invocation.Label)
		names[domainname.ShortIn(label, w.team.Observation()).String()] = label
	}
	changed = w.applyTurnEdges(launch) || changed
	run := staffing.Run{Instance: w.team.String(), Launch: launch.Ref()}
	relations, relationsErr := w.applyTeamCandidates(run)
	tickStart := w.watch.Instance().LogLength()
	behavior := w.effects(names)
	var panes []staffing.PaneObservation
	for _, observation := range agents {
		names[domainname.ShortIn(observation.Name, w.team.Observation()).String()] = observation.Name
		panes = append(panes, staffing.PaneObservation{Label: observation.Name.String(), Pane: staffing.PaneRef(observation.PaneID.String())})
	}
	for _, note := range tells {
		if tell := w.modelTell(launch, note, panes); tell != nil {
			behavior.TellRecorded(tell)
		}
	}
	changed = w.observeTurnExits(exits) || changed
	readings := w.modelPanes(agents)
	w.band.Seen(readings)
	effects, paneChanged := w.watch.ReadPanes(turntaking.PaneReadings{Now: readings, At: at, Signals: signals,
		Reply: func(ref staffing.AgentRef, _ turntaking.StopKind) string {
			short := turnMemberLabel(ref, w.team.Observation())
			_, worker := launch.HiredWorker(ref.Member.Name)
			return w.reportedReply(names[short], worker, agents)
		}})
	for _, effect := range effects {
		behavior.Perform(turnMemberLabel(effect.Agent, w.team.Observation()), effect)
	}
	changed = w.settleTurnExits(launch, at) || changed
	if relationsErr == nil {
		w.returnMissingTeamHolder(run, relations, at)
	}
	changed = changed || w.teamReturnLog != "" || len(tells) != 0 || len(signals) != 0 || len(effects) != 0 ||
		tickStart != w.watch.Instance().LogLength() || paneChanged
	if changed {
		if err := w.watch.Save(w.team.String()); err != nil {
			fmt.Fprint(w.out, i18n.Tf("turns.save_error", err.Error()))
			if len(w.inboxItems) != 0 {
				w.retryInbox()
			}
		} else {
			w.finishInbox()
			if w.teamReturnLog != "" {
				fmt.Fprint(w.out, w.teamReturnLog)
				w.teamReturnLog = ""
			}
		}
	}
	w.draw()
}

func (w *turnWatcher) turnInputs(at time.Time) (launch *staffing.Launch, tells []turnfile.Tell, signals []staffing.AcceptedTurnDone, changed, ready bool) {
	w.inboxItems = nil
	take := func(current staffingfile.Reading) error {
		currentLaunch := current.Staffing()
		if currentLaunch == nil {
			return staffingfile.ErrRunChanged
		}
		if err := w.resumeInbox(); err != nil {
			return err
		}
		var err error
		changed, err = w.prepareTurnModel(currentLaunch, at)
		if err != nil {
			return err
		}
		if w.inboxLock != nil && !currentLaunch.Reserved() {
			if err := w.takeInbox(); err != nil {
				return err
			}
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
			signals, err = turnfile.TakeAcceptedSignals(w.signals, launch)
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

func (w *turnWatcher) readTick() (agents []staffingrex.Agent, agentsRead bool, err error) {
	read := func() ([]sessionlog.LiveAgent, bool) {
		_, agents, agentsRead, err = w.read()
		if err != nil || !agentsRead {
			return nil, false
		}
		if w.sessions == nil {
			return nil, true
		}
		run, readErr := readTurnRun(w.team)
		if readErr != nil {
			err = readErr
			return nil, false
		}
		launch := run.Staffing()
		live := make([]sessionlog.LiveAgent, 0, len(agents))
		for _, agent := range staffingrex.InstanceAgents(launch, agents) {
			_, worker := launch.HiredWorker(agent.Name.String())
			live = append(live, sessionlog.LiveAgent{Agent: agent, Worker: worker})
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

func (w *turnWatcher) reportedReply(target domainname.Seen, worker bool, agents []staffingrex.Agent) string {
	for _, agent := range agents {
		if agent.Name != target {
			continue
		}
		read, ok := harness.Lookup(agent.Kind).DoneReply()
		if !ok {
			return ""
		}
		conversation := w.sessions.ReplyConversation(agent, worker)
		reply, err := read(context.Background(), string(conversation))
		if err == nil {
			return reply
		}
		return ""
	}
	return ""
}

func (w *turnWatcher) recipientDisposition(agent staffing.AgentRef) recovery.RecipientDisposition {
	if w.recovery == nil || agent.Member.Launch != w.generation {
		return recovery.RecipientDisposition{}
	}
	record := w.recovery.watch.Record
	return record.RecipientDisposition(record.Instance, agent, func() recovery.Presence {
		if w.recovery.driver == nil {
			return recovery.Unavailable
		}
		observed, err := w.recovery.driver.ReadRecoveryPane(domainname.PaneID(agent.Pane))
		switch {
		case staffingrex.Is(err, staffingrex.Gone):
			return recovery.Exited
		case err != nil:
			return recovery.Unavailable
		default:
			return observed.Presence
		}
	})
}

// target supplies the configured candidate alongside Rex's witnessed names.
func (w *turnWatcher) target(names map[string]domainname.Seen, short string) (domainname.Target, error) {
	member, _ := w.graph.Member(short)
	return turnrex.Target(w.team, names[short], member.Name, short)
}
