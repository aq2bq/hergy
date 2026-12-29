package rexdriver

import (
	"errors"
	"time"

	"github.com/aq2bq/hergy/internal/rexclient"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	staffingrex "github.com/aq2bq/hergy/internal/staffing/rexadapter"

	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

// Prompt delivers a prompt to the target.
func (r *Rex) Prompt(target name.Target, text i18n.AgentText) error {
	a, err := r.placement(target)
	if err != nil {
		return err
	}
	return r.submitPrompt(a, rexclient.PromptInput{Text: string(text), TimeoutMS: staffing.PromptConfirmationMS})
}

// ConfirmPrompt delivers a prompt and waits for its receipt.
func (r *Rex) ConfirmPrompt(target name.Target, text i18n.AgentText) error {
	return r.PromptWait(target, text, staffing.PromptConfirmationMS)
}

// SubmitMemberPrompt sends a startup or resend prompt and reports its result to Staffing.
func (r *Rex) SubmitMemberPrompt(target name.Target, input staffing.PromptInput, text i18n.AgentText, now func() time.Time) (staffingrex.PromptSubmission, error) {
	view, run, err := r.observation()
	if err != nil {
		return staffingrex.PromptSubmission{Result: receiptResult(err)}, err
	}
	a, err := rexPlacement(view, run, target)
	if err != nil {
		return staffingrex.PromptSubmission{Result: receiptResult(err)}, err
	}
	agent, ok := run.Staffing().AgentAt(a.Label, staffing.InvocationID(a.ID), staffing.PaneRef(a.BlockID))
	if !ok {
		return staffingrex.PromptSubmission{}, staffing.ErrRunChanged
	}
	input.Agent = agent.Ref
	err = r.submitPrompt(a, rexclient.PromptInput{
		Text: string(text), TimeoutMS: staffing.PromptConfirmationMS, Wait: true,
	})
	submission := staffingrex.PromptSubmission{Result: receiptResult(err)}
	if submission.Result != "" {
		submission.SaveErr = r.store.RecordPromptResult(r.team, input, submission.Result, now())
	}
	return submission, err
}

// PromptWait rechecks readiness and holds the recipient's generation through
// the watcher prompt and its receipt.
func (r *Rex) PromptWait(target name.Target, text i18n.AgentText, timeout int) error {
	matched := false
	err := r.store.WithGeneration(r.team, r.generation, func(run staffingfile.Reading) error {
		matched = true
		view, err := r.readView(r.session)
		if err != nil {
			return err
		}
		a, err := rexPlacement(view, run, target)
		if err != nil {
			return err
		}
		return r.submitPrompt(a, rexclient.PromptInput{
			Text: string(text), TimeoutMS: timeout, Wait: true, RequireIdle: true,
		})
	})
	if err == nil && !matched {
		return staffingfile.ErrRunChanged
	}
	return err
}

func (r *Rex) submitPrompt(a staffingfile.RexAttempt, input rexclient.PromptInput) error {
	input.Session, input.Block = r.session.String(), a.BlockID
	driver := harness.Lookup(a.Kind)
	input.App, input.Program = driver.App().String(), driver.RexProgram()
	out, err := rexclient.SubmitPrompt(r.ctx, input, r.run)
	return rexReceipt(out, err)
}

func receiptResult(err error) staffing.ReceiptResult {
	switch {
	case err == nil:
		return staffing.ReceiptConfirmed
	case staffingrex.Is(err, staffingrex.Unconfirmed):
		return staffing.ReceiptUnconfirmed
	case staffingrex.Is(err, staffingrex.NotReady):
		return staffing.ReceiptRefused
	default:
		return ""
	}
}

func rexReceipt(out []byte, err error) error {
	switch rexclient.ReadPromptReport(out) {
	case rexclient.PromptReceived:
		return nil
	case rexclient.PromptBlocked:
		return &staffingrex.Failure{Kind: staffingrex.NotReady, Cause: errors.New(words.TermWaitingForPermission.Text(i18n.English))}
	case rexclient.PromptWithoutStatus:
		return &staffingrex.Failure{Kind: staffingrex.NoStatus, Cause: i18n.Errorf("launcher.prompt_unseen")}
	case rexclient.PromptNotReady:
		return &staffingrex.Failure{Kind: staffingrex.NotReady, Cause: i18n.Errorf("launcher.prompt_unseen")}
	case rexclient.PromptWorking:
		return &staffingrex.Failure{Kind: staffingrex.Busy, Cause: errors.New(words.TermWorking.Text(i18n.English))}
	case rexclient.NoPromptReport:
		if err != nil {
			return err
		}
	case rexclient.PromptSubmitted:
	}
	if err == nil {
		err = errors.New("rex input did not produce a new working status")
	}
	return &staffingrex.Failure{Kind: staffingrex.Unconfirmed, Cause: err}
}
