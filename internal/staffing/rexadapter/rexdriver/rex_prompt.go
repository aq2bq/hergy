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

const rexPromptTimeoutMS = 5000

// Prompt delivers a prompt to the target.
func (r *Rex) Prompt(target name.Target, text i18n.AgentText) error {
	return r.sendPrompt(target, text, rexPromptTimeoutMS, false, false)
}

// ConfirmPrompt delivers a prompt and waits for its receipt.
func (r *Rex) ConfirmPrompt(target name.Target, text i18n.AgentText) error {
	return r.PromptWait(target, text, rexPromptTimeoutMS)
}

// Bootstrap delivers the initial prompt and confirms its receipt.
func (r *Rex) Bootstrap(target name.Target, text i18n.AgentText) error {
	return r.sendPrompt(target, text, rexPromptTimeoutMS, true, true)
}

// PromptWait delivers a prompt with an explicit wait limit.
func (r *Rex) PromptWait(target name.Target, text i18n.AgentText, timeout int) error {
	return r.sendPrompt(target, text, timeout, true, false)
}

func (r *Rex) sendPrompt(target name.Target, text i18n.AgentText, timeout int, wait, bootstrap bool) (deliveryErr error) {
	a, err := r.placement(target)
	if err != nil {
		return err
	}
	app := harness.Lookup(a.Kind).App()
	if bootstrap {
		defer func() { r.recordBootstrap(a, deliveryErr) }()
	}
	out, err := rexclient.SubmitPrompt(r.ctx, rexclient.PromptInput{Session: r.session.String(), Block: a.BlockID,
		App: app.String(), Text: string(text), TimeoutMS: timeout, Wait: wait}, r.run)
	return rexReceipt(out, err)
}

func (r *Rex) recordBootstrap(a staffingfile.RexAttempt, err error) {
	var result staffing.ReceiptResult
	switch {
	case err == nil:
		result = staffing.ReceiptConfirmed
	case staffingrex.Is(err, staffingrex.Unconfirmed):
		result = staffing.ReceiptUnconfirmed
	case staffingrex.Is(err, staffingrex.NotReady):
		result = staffing.ReceiptRefused
	default:
		return
	}
	// Delivery already happened. A write failure leaves the outcome unknown
	// and must not cause the caller to submit the same prompt again.
	_ = r.store.RecordBootstrap(r.team, r.generation, a, result)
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
