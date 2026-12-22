package host

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

// RexTurnFeed holds one connection's view and the observations for its
// registered blocks. A reconnect always starts from an empty feed.
type RexTurnFeed struct {
	team     *Rex
	control  *rexControl
	view     rexView
	attached uint64
	revision uint64
	blocks   map[string]rexTurnBlock
	dirty    map[string]rexBlockChange
	failure  error
	reading  string
}

type rexBlockChange uint8

const (
	rexStatusChanged rexBlockChange = 1 << iota
	rexProcessChanged
)

type rexTurnBlock struct {
	attempt string
	process rexProcess
	alive   bool
	status  rexStatus
}

// RexTurnSnapshot uses one view and one run registration for its whole roster.
type RexTurnSnapshot struct {
	Tabs   []terminal.Tab
	Panes  []terminal.Pane
	Agents []terminal.Agent
}

// TurnFeed opens the event subscription for this session.
func (r *Rex) TurnFeed(ctx context.Context, endpoint string) (*RexTurnFeed, error) {
	control, err := openRexControl(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	feed := &RexTurnFeed{team: r, control: control, blocks: map[string]rexTurnBlock{}, dirty: map[string]rexBlockChange{}}
	var attached struct{ View rexView }
	seq, err := control.call(ctx, "session.attach", feed.sessionInput(), &attached, feed.apply)
	if err == nil {
		err = attached.View.validate(r.session)
	}
	if err != nil {
		feed.Close()
		return nil, err
	}
	feed.view = attached.View
	feed.attached = seq
	return feed, nil
}

// Close ends the subscription and waits for its reader.
func (f *RexTurnFeed) Close() { f.control.close() }

// Events receives unread frames until the connection closes.
func (f *RexTurnFeed) Events() <-chan RexTurnEvent { return f.control.frames }

func (f *RexTurnFeed) sessionInput() map[string]string {
	return map[string]string{"session_id": f.team.session.String()}
}

type rexEventBody struct {
	Type    string
	Payload struct {
		SessionID string `json:"session_id"`
		Event     struct {
			Type    string
			Payload struct {
				Revision uint64
				BlockID  string `json:"block_id"`
				Creator  string `json:"creator_name"`
				Name     string
			}
		}
	}
}

// Change marks the parts of the snapshot to read again. Events are
// invalidations, so an old event can never roll back a newer observation.
func (f *RexTurnFeed) Change(frame RexTurnEvent) bool {
	f.apply(frame)
	return f.failure != nil || f.revision > f.view.Revision || len(f.dirty) > 0
}

func (f *RexTurnFeed) apply(frame RexTurnEvent) {
	if frame.Type != "event" || frame.Seq <= f.attached {
		return
	}
	var event rexEventBody
	if err := json.Unmarshal(frame.Payload, &event); err != nil {
		f.failure = err
		return
	}
	if event.Type == "event_dropped" || (event.Type == "session_destroyed" && event.Payload.SessionID == f.team.session.String()) {
		f.failure = errors.New("Rex event: " + event.Type)
		return
	}
	if event.Type != "session_event" || event.Payload.SessionID != f.team.session.String() {
		return
	}
	change := event.Payload.Event
	switch change.Type {
	case "session_view_changed":
		f.revision = max(f.revision, change.Payload.Revision)
	case "block_event":
		f.invalidateBlock(change.Payload.BlockID, change.Payload.Creator, change.Payload.Name)
	}
}

func (f *RexTurnFeed) invalidateBlock(block, creator, event string) {
	if _, registered := f.blocks[block]; !registered && f.reading != block {
		return
	}
	if creator != "com.superlogical.terminal" {
		return
	}
	switch event {
	case "process_changed", "child_exited":
		f.dirty[block] |= rexProcessChanged | rexStatusChanged
	case "program_status_changed", "program_status_removed":
		f.dirty[block] |= rexStatusChanged
	}
}

func (f *RexTurnFeed) drain() error {
	// Limit one drain to events already buffered so unrelated terminal events
	// cannot starve reads of the state directory.
	for range len(f.control.frames) {
		f.apply(<-f.control.frames)
	}
	select {
	case <-f.control.done:
		return io.EOF
	default:
		return f.failure
	}
}

func (f *RexTurnFeed) Read(ctx context.Context) (RexTurnSnapshot, error) {
	for {
		if err := f.drain(); err != nil {
			return RexTurnSnapshot{}, err
		}
		if err := f.refreshView(ctx); err != nil {
			return RexTurnSnapshot{}, err
		}
		state, err := f.team.current()
		if err != nil {
			return RexTurnSnapshot{}, err
		}
		agents, err := f.refreshBlocks(ctx, state)
		if err != nil {
			return RexTurnSnapshot{}, err
		}
		if f.failure != nil {
			return RexTurnSnapshot{}, f.failure
		}
		if len(f.dirty) == 0 && f.revision <= f.view.Revision {
			return RexTurnSnapshot{Tabs: rexTabs(f.view, state), Panes: rexPanes(f.view, state), Agents: agents}, nil
		}
	}
}

func (f *RexTurnFeed) refreshView(ctx context.Context) error {
	if f.revision <= f.view.Revision {
		return nil
	}
	var view rexView
	if _, err := f.control.call(ctx, "session.view", f.sessionInput(), &view, f.apply); err != nil {
		return err
	}
	if err := view.validate(f.team.session); err != nil {
		return err
	}
	f.view = view
	return nil
}

func (f *RexTurnFeed) refreshBlocks(ctx context.Context, state runningstate.State) ([]terminal.Agent, error) {
	blocks := make(map[string]rexTurnBlock)
	var agents []terminal.Agent
	for _, attempt := range state.RexAttempts() {
		if attempt.Kind == "" || !f.view.owns(attempt) {
			continue
		}
		block, err := f.refreshBlock(ctx, attempt)
		if err != nil {
			return nil, err
		}
		blocks[attempt.BlockID] = block
		f.blocks[attempt.BlockID] = block
		if block.alive {
			agent := rexAgent(attempt)
			agent.Status, agent.Title, agent.StatusAt = block.status.State, block.status.Title, block.status.Updated
			agents = append(agents, agent)
		}
	}
	f.blocks = blocks
	for block := range f.dirty {
		if _, ok := blocks[block]; !ok {
			delete(f.dirty, block)
		}
	}
	slices.SortFunc(agents, func(a, b terminal.Agent) int { return strings.Compare(a.Name.String(), b.Name.String()) })
	return agents, nil
}

func (f *RexTurnFeed) refreshBlock(ctx context.Context, attempt runningstate.RexAttempt) (rexTurnBlock, error) {
	old, seen := f.blocks[attempt.BlockID]
	dirty := f.dirty[attempt.BlockID]
	if seen && old.attempt == attempt.ID && dirty == 0 {
		return old, nil
	}
	f.reading = attempt.BlockID
	defer func() { f.reading = "" }()
	delete(f.dirty, attempt.BlockID)
	block := old
	input := map[string]any{"session_id": f.team.session.String(), "block_id": attempt.BlockID, "args": struct{}{}}
	var err error
	if !seen || old.attempt != attempt.ID || dirty&rexProcessChanged != 0 {
		block = rexTurnBlock{attempt: attempt.ID}
		_, err = f.control.call(ctx, "com.superlogical.terminal.process", input, &block.process, f.apply)
	}
	var reports struct{ Records []rexStatus }
	if err == nil && block.process.LastExit == nil {
		// A report event received during process is covered by the following read.
		// Leave process invalidations and events received during status pending.
		if rest := f.dirty[attempt.BlockID] &^ rexStatusChanged; rest != 0 {
			f.dirty[attempt.BlockID] = rest
		} else {
			delete(f.dirty, attempt.BlockID)
		}
		_, err = f.control.call(ctx, "com.superlogical.terminal.program_status", input, &reports, f.apply)
	}
	var methodErr *rexAPIError
	if err != nil && (!errors.As(err, &methodErr) || methodErr.Code != "not_found") {
		return rexTurnBlock{}, err
	}
	block.alive = err == nil && block.process.LastExit == nil
	block.status = matchRexStatus(block.process, reports.Records, attempt.Kind)
	return block, nil
}
