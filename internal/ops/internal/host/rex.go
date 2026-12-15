package host

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/definition"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
)

type rex struct {
	ctx        context.Context
	caller     rexid.Block
	team       name.TeamName
	generation runningstate.Generation
	session    rexid.Session
	store      runningstate.Store
	run        rexCommand
}

func (r *rex) bind(team name.TeamName, gen runningstate.Generation, session rexid.Session, store runningstate.Store) {
	r.team, r.generation, r.session, r.store = team, gen, session, store
}

var _ terminal.Driver = (*rex)(nil)

func (*rex) TurnEnd() terminal.TurnEnd { return terminal.HookOnly }

func (r *rex) Verify(string) error {
	_, err := r.CurrentWorkspace()
	return err
}

func (r *rex) CurrentWorkspace() (string, error) {
	if r.session.String() != "" {
		return r.session.String(), nil
	}
	if r.caller.String() == "" {
		return "", ErrUnbound
	}
	type resolution struct {
		Results []struct {
			Status string
			Target struct {
				Session string `json:"session_id"`
			}
		}
	}
	req := map[string]any{"kinds": []string{"session"}, "queries": []string{r.caller.String()}}
	res, err := rexJSON[resolution](r.ctx, r.command(), req, "api", "call", "target.resolve", "-")
	if err != nil {
		return "", err
	}
	if len(res.Results) != 1 || res.Results[0].Status != "resolved" {
		return "", ErrUnbound
	}
	id, err := rexid.ParseSession(res.Results[0].Target.Session)
	if err != nil {
		return "", err
	}
	r.session = id
	return id.String(), nil
}

func (r *rex) Workspace(raw string) (terminal.Workspace, error) {
	id, err := rexid.ParseSession(raw)
	if err != nil || id != r.session {
		return terminal.Workspace{}, ErrUnbound
	}
	v, err := readRexView(r.ctx, r.command(), id)
	return terminal.Workspace{ID: id.String(), Label: v.Label}, err
}

func (*rex) IntegrationOutdated(string) bool { return false }

func (r *rex) Begin(_ *definition.Start, pane name.PaneID, timeout int) error {
	block, err := rexid.ParseBlock(pane.String())
	if err != nil {
		return err
	}
	a, err := r.placement(pane)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	check := *r
	check.ctx = ctx
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		state, err := check.readiness(block, a.Kind)
		if err != nil {
			return err
		}
		switch state {
		case "idle", "done":
			return nil
		case "blocked":
			return &terminal.Failure{Kind: terminal.StartupQuestion, Cause: errors.New("blocked during startup")}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// OpenCode draws the model row immediately above the composer's bottom border
// when it has loaded the catalog and selected an agent. The label can omit the
// agent and provider in a narrow terminal.
var openCodeModelRow = regexp.MustCompile(`(?m)^[ 	]*┃[ 	]+\S[^\n]*\n[ 	]*╹▀`)

func (r *rex) readiness(block rexid.Block, kind string) (string, error) {
	proc, err := r.process(block)
	if err != nil {
		return "", err
	}
	if proc.LastExit != nil {
		return "", fmt.Errorf("rex program exited: %d", proc.LastExit.Code)
	}
	states, err := r.statuses(block)
	if err != nil {
		return "", err
	}
	s := matchRexStatus(proc, states, kind)
	if kind == "opencode" && (s.State == "idle" || s.State == "done") {
		// OpenCode reports idle before its composer can submit the bootstrap.
		screen, err := r.capture(block)
		if err != nil || !openCodeModelRow.MatchString(screen) {
			return "", err
		}
	}
	if s.State != "" || kind != "claude" {
		return s.State, nil
	}
	screen, err := r.capture(block)
	if err != nil {
		return "", err
	}
	if strings.Contains(screen, "Allow external CLAUDE.md file imports?") ||
		strings.Contains(screen, "Yes, I trust this folder and its repository") {
		return "blocked", nil
	}
	return "", nil
}
