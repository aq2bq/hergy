package host

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/aq2bq/hergy/internal/ops/internal/host/internal/rexcmd"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/harness"
	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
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

const rexPrompt = `
local block = rex.args.block
local awaiting = false
local owner
local since
local function sameProcess(report)
  if not report or not owner or not owner.pid or owner.pid == 0 or report.pid ~= owner.pid then
    return false
  end
  local executable = type(owner.argv0) == "string" and owner.argv0:match("([^/]+)/*$")
  return report.name == owner.name or (executable and report.name == executable)
end
rex.on("terminal.program_status_changed", function(ctx, ev)
  if not awaiting or ctx.block_id ~= block or ev.reason ~= "report" then return end
  local state = ev.record
  if state and state.state == "working" and sameProcess(state.owner)
      and state.updated_at > since then
    print("hergy:received")
    rex.stop(0)
  end
end)
rex.after(0, function()
  local function refuse(reason)
    print(reason)
    rex.stop(3)
  end
  local function read(method)
    local result, err = rex.call("com.superlogical.terminal." .. method,
      {session_id = rex.session_id, block_id = block, args = {}})
    if err then error(err, 0) end
    return result
  end
  local process = read("process")
  owner = process.foreground
  if not owner or (type(process.last_exit) == "table" and process.last_exit.exit_code ~= nil) then
    return refuse("hergy:not-ready")
  end
  local status = read("program_status")
  local working = false
  for _, record in ipairs(status.records) do
    if sameProcess(record.owner)
        and record.effective_app == rex.args.app then
      if record.state == "blocked" then return refuse("hergy:blocked") end
      if record.state == "error" then return refuse("hergy:not-ready") end
      if record.state == "working" then working = true end
      if record.state == "idle" or record.state == "done" then
        if not since or record.updated_at > since then since = record.updated_at end
      end
    end
  end
  if not working and not since then return refuse("hergy:no-status") end
  local function input(ty, payload)
    local _, failure = rex.call("block.event", {session_id = rex.session_id, block_id = block,
      event = {type = ty, payload = payload}})
    if failure then error(failure, 0) end
  end
  awaiting = rex.args.wait and not working
  print("hergy:submitted")
  input("paste", {text = rex.args.text})
  input("key", {key = "enter", action = "press"})
  input("key", {key = "enter", action = "release"})
  if not awaiting then
    print("hergy:sent")
    rex.stop(0)
  end
end)
`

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
	args, err := json.Marshal(map[string]any{"block": a.BlockID, "app": app.String(), "text": string(text), "wait": wait})
	if err != nil {
		return err
	}
	if bootstrap {
		defer func() { r.recordBootstrap(a, deliveryErr) }()
	}
	if r.run != nil {
		out, err := r.run(r.ctx, args, "do", "-s", r.session.String(), "-b", a.BlockID, "--args", "-",
			"--for", strconv.Itoa(timeout)+"ms", "--fail-fast", "-e", rexPrompt)
		return rexReceipt(out, err)
	}
	out, err := rexcmd.Submit(r.ctx, args, r.session.String(), a.BlockID, timeout, rexPrompt)
	return rexReceipt(out, err)
}

func (r *Rex) recordBootstrap(a runningstate.RexAttempt, err error) {
	var result staffing.ReceiptResult
	switch {
	case err == nil:
		result = staffing.ReceiptConfirmed
	case terminal.Is(err, terminal.Unconfirmed):
		result = staffing.ReceiptUnconfirmed
	case terminal.Is(err, terminal.NotReady):
		result = staffing.ReceiptRefused
	default:
		return
	}
	// Delivery already happened. A write failure leaves the outcome unknown
	// and must not cause the caller to submit the same prompt again.
	_ = r.store.RecordBootstrap(r.team, r.generation, a, result)
}

func rexReceipt(out []byte, err error) error {
	submitted := false
	for line := range strings.SplitSeq(string(out), "\n") {
		switch strings.TrimSpace(line) {
		case "hergy:received", "hergy:sent":
			return nil
		case "hergy:submitted":
			submitted = true
		case "hergy:blocked":
			return &terminal.Failure{Kind: terminal.NotReady, Cause: errors.New(words.TermWaitingForPermission.Text(i18n.English))}
		case "hergy:no-status":
			return &terminal.Failure{Kind: terminal.NoStatus, Cause: i18n.Errorf("launcher.prompt_unseen")}
		case "hergy:not-ready":
			return &terminal.Failure{Kind: terminal.NotReady, Cause: i18n.Errorf("launcher.prompt_unseen")}
		}
	}
	if err != nil && !submitted {
		return err
	}
	if err == nil {
		err = errors.New("rex input did not produce a new working status")
	}
	return &terminal.Failure{Kind: terminal.Unconfirmed, Cause: err}
}
