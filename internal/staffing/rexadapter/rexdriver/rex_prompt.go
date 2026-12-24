package rexdriver

import (
	"errors"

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
	return r.sendPrompt(target, text, staffing.PromptConfirmationMS, false)
}

// ConfirmPrompt delivers a prompt and waits for its receipt.
func (r *Rex) ConfirmPrompt(target name.Target, text i18n.AgentText) error {
	return r.PromptWait(target, text, staffing.PromptConfirmationMS)
}

// SubmitMemberPrompt sends a startup or resend prompt and reports its result to Staffing.
func (r *Rex) SubmitMemberPrompt(target name.Target, text i18n.AgentText, kind staffing.PromptKind) (staffing.ReceiptResult, error) {
	a, err := r.placement(target)
	if err != nil {
		return receiptResult(err), err
	}
	err = r.submitPrompt(a, text, staffing.PromptConfirmationMS, true)
	result := receiptResult(err)
	if result != "" {
		// Delivery already happened. A write failure must not cause a second submission.
		_ = r.store.RecordPromptResult(r.team, r.generation, a, kind, result)
	}
	return result, err
}

// PromptWait delivers a prompt with an explicit wait limit.
func (r *Rex) PromptWait(target name.Target, text i18n.AgentText, timeout int) error {
	return r.sendPrompt(target, text, timeout, true)
}

func (r *Rex) sendPrompt(target name.Target, text i18n.AgentText, timeout int, wait bool) error {
	a, err := r.placement(target)
	if err != nil {
		return err
	}
	return r.submitPrompt(a, text, timeout, wait)
}

func (r *Rex) submitPrompt(a staffingfile.RexAttempt, text i18n.AgentText, timeout int, wait bool) error {
	app := harness.Lookup(a.Kind).App()
	out, err := rexclient.SubmitPrompt(r.ctx, rexclient.PromptInput{Session: r.session.String(), Block: a.BlockID,
		App: app.String(), Text: string(text), TimeoutMS: timeout, Wait: wait}, r.run)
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
