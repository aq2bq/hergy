package app

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/statefile"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

// TurnDoneInput carries the harness payload and its observed turn identity.
type TurnDoneInput struct {
	Instance, Member, Payload string
	Raw                       []byte
	Stdout                    io.Writer
	Context                   context.Context
	Now                       func() time.Time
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
		return nil // the harness identified a completion outside the member turn
	}
	if err != nil {
		return i18n.Errorf("error.turn_done_no_payload", err.Error())
	}
	now := in.Now
	if now == nil {
		now = time.Now
	}
	dir, err := statefile.DefaultDir()
	if err != nil {
		return err
	}
	sig := turnfile.Signal{Member: in.Member, At: now(), Text: notice.Text, Source: notice.Source}
	saved, disposition, err := saveTurnSignal(dir, in, sig, staffingrex.HookConversation(notice.ObserveConversation(ctx)))
	if err != nil {
		return err
	}
	notice.AfterTurn(saved)
	if disposition == staffing.InternalThreadSignal {
		return logInternalThread(dir, in.Instance, sig.Member, sig.At)
	}
	return nil
}

func logInternalThread(dir, teamInstance, member string, at time.Time) error {
	log, err := turnfile.OpenLog(turnfile.LogPath(dir, teamInstance))
	if err != nil {
		return err
	}
	out := turnfile.StampLog(log, func() time.Time { return at })
	_, err = io.WriteString(out, i18n.Tf("turns.internal_thread", member))
	return errors.Join(err, log.Close())
}

func saveTurnSignal(dir string, in TurnDoneInput, sig turnfile.Signal, conversation staffing.ConversationCheck) (harness.SavedTurn, staffing.SignalDisposition, error) {
	sig.Generation, sig.Attempt = os.Getenv(harness.EnvRexGeneration), os.Getenv(harness.EnvRexAttempt)
	saved := harness.SavedTurn{StateDir: dir, Attempt: sig.Attempt, Argument: in.Payload, At: sig.At}
	if sig.Generation == "" && sig.Attempt == "" {
		return saved, staffing.DiscardSignal, nil
	}
	block, err := rexid.ParseBlock(os.Getenv("REX_BLOCK"))
	if err != nil {
		return saved, staffing.DiscardSignal, err
	}
	sig.Block = block.String()
	teamInstance, err := name.ParseInstanceName(in.Instance)
	if err != nil {
		return saved, staffing.DiscardSignal, err
	}
	short, err := name.ParseMemberName(in.Member)
	if err != nil {
		return saved, staffing.DiscardSignal, err
	}
	label := name.RunningNames(teamInstance.Ref()).Member(short)
	store, err := staffingfile.Open()
	if err != nil {
		return saved, staffing.DiscardSignal, err
	}
	signal := staffing.TurnDoneSignal{
		Launch: staffing.LaunchRef(sig.Generation), Label: label, ID: staffing.InvocationID(sig.Attempt),
		Pane: staffing.PaneRef(sig.Block), At: sig.At, Text: sig.Text, Source: sig.Source, Conversation: conversation,
	}
	disposition, err := store.RecordTurnDone(teamInstance, signal)
	if errors.Is(err, staffingfile.ErrRunChanged) {
		return saved, staffing.DiscardSignal, nil
	}
	if err != nil {
		return saved, staffing.DiscardSignal, err
	}
	if disposition != staffing.SignalAccepted && disposition != staffing.AwaitingPlacement {
		return saved, disposition, nil
	}
	if err := turnfile.WriteSignal(turnfile.SignalDir(dir, in.Instance), sig); err != nil {
		return saved, staffing.DiscardSignal, err
	}
	saved.SessionID = string(signal.ReportedConversation())
	saved.Recorded = true
	return saved, disposition, nil
}
