package ops

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal/rexid"
	"github.com/aq2bq/hergy/internal/ops/internal/turns"
)

// TurnDoneInput carries the harness payload and its observed turn identity.
type TurnDoneInput struct {
	Team, Member, Payload string
	Raw                   []byte
	Stdout                io.Writer
	Context               context.Context
	Now                   func() time.Time
}

// TurnDone records a harness signal and preserves the user's notify hook.
func TurnDone(in TurnDoneInput) error {
	ctx := in.Context
	if ctx == nil {
		ctx = context.Background()
	}
	notice, err := harness.DecodeTurn(ctx, in.Payload, in.Raw)
	if notice.Response != "" && in.Stdout != nil {
		defer func() { _, _ = io.WriteString(in.Stdout, notice.Response) }()
	}
	if errors.Is(err, harness.ErrNotATurn) {
		return nil // the harness's own side turn (a title): nothing to hand on
	}
	if err != nil {
		return i18n.Errorf("error.turn_done_no_payload", err.Error())
	}
	if notice.Source == "codex" && notice.SessionID != "" {
		exists, err := harness.CodexConversationExists(ctx, notice.SessionID)
		switch {
		case err != nil:
			// Keep a possibly legitimate reply without changing the resume target.
			notice.SessionID = ""
		case !exists:
			// Forward the original notify without recording a turn or resume target.
			notice.AfterTurn(harness.SavedTurn{Argument: in.Payload})
			return nil
		}
	}
	now := in.Now
	if now == nil {
		now = time.Now
	}
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return err
	}
	sig := turns.Signal{Member: in.Member, At: now(), Text: notice.Text, Source: notice.Source}
	saved, err := saveTurnSignal(dir, in, sig, notice.SessionID)
	if err != nil {
		return err
	}
	notice.AfterTurn(saved)
	return nil
}

func saveTurnSignal(dir string, in TurnDoneInput, sig turns.Signal, id string) (harness.SavedTurn, error) {
	sig.Generation, sig.Attempt = os.Getenv(harness.EnvRexGeneration), os.Getenv(harness.EnvRexAttempt)
	saved := harness.SavedTurn{StateDir: dir, Attempt: sig.Attempt, SessionID: id, Argument: in.Payload, At: sig.At}
	if sig.Generation == "" && sig.Attempt == "" {
		return saved, nil
	}
	block, err := rexid.ParseBlock(os.Getenv("REX_BLOCK"))
	if err != nil {
		return saved, err
	}
	sig.Block = block.String()
	team, err := name.ParseTeamName(in.Team)
	if err != nil {
		return saved, err
	}
	short, err := name.ParseMemberName(in.Member)
	if err != nil {
		return saved, err
	}
	label := name.RunningNames(team.Ref()).Member(short)
	store, err := runningstate.Open()
	if err != nil {
		return saved, err
	}
	_, err = store.ObserveRexTurn(team, sig.Generation, label, sig.Attempt, sig.Source, block, id)
	if errors.Is(err, runningstate.ErrRunChanged) {
		return saved, nil
	}
	if err != nil {
		return saved, err
	}
	if err := turns.WriteSignal(turns.SignalDir(dir, in.Team), sig); err != nil {
		return saved, err
	}
	saved.Recorded = true
	return saved, nil
}
