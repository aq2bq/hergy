package host

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/terminal"
)

func (r *rex) Prompt(target name.Target, text i18n.AgentText) error {
	return r.PromptWait(target, text, 5000)
}
func (r *rex) ConfirmPrompt(target name.Target, text i18n.AgentText) error {
	return r.Prompt(target, text)
}
func (r *rex) Bootstrap(target name.Target, text i18n.AgentText, _ func() time.Time, _ func(time.Duration) error) error {
	return r.Prompt(target, text)
}

const rexPrompt = `
local block = rex.args.block
local ready = false
local owner
local since
rex.on("terminal.program_status_changed", function(ctx, ev)
  if not ready or ctx.block_id ~= block or ev.reason ~= "report" then return end
  local state = ev.record
  if state and state.state == "working" and state.owner
      and state.owner.pid == owner.pid and state.owner.name == owner.name
      and state.updated_at > since then
    print("hergy:received")
    rex.stop(0)
  end
end)
rex.after(0, function()
  local function read(method)
    local result, err = rex.call("com.superlogical.terminal." .. method,
      {session_id = rex.session_id, block_id = block, args = {}})
    if err then error(err, 0) end
    return result
  end
  local process = read("process")
  owner = process.foreground
  if not owner or (type(process.last_exit) == "table" and process.last_exit.exit_code ~= nil) then rex.stop(3) end
  local status = read("program_status")
  for _, record in ipairs(status.records) do
    if record.owner and record.owner.pid == owner.pid and record.owner.name == owner.name
        and record.effective_app == rex.args.app then
      if record.state == "working" or record.state == "blocked" or record.state == "error" then rex.stop(3) end
      if record.state == "idle" or record.state == "done" then
        if not since or record.updated_at > since then since = record.updated_at end
      end
    end
  end
  if not since then rex.stop(3) end
  local function input(ty, payload)
    local _, failure = rex.call("block.event", {session_id = rex.session_id, block_id = block,
      event = {type = ty, payload = payload}})
    if failure then error(failure, 0) end
  end
  ready = true
  print("hergy:submitted")
  input("paste", {text = rex.args.text})
  input("key", {key = "enter", action = "press"})
  input("key", {key = "enter", action = "release"})
end)
`

func (r *rex) PromptWait(target name.Target, text i18n.AgentText, timeout int) error {
	a, err := r.placement(target)
	if err != nil {
		return err
	}
	app := a.Kind
	if app == "claude" {
		app = "claude-code"
	}
	args, err := json.Marshal(map[string]string{"block": a.BlockID, "app": app, "text": string(text)})
	if err != nil {
		return err
	}
	out, err := r.command()(r.ctx, args, "do", "-s", r.session.String(), "-b", a.BlockID, "--args", "-",
		"--for", strconv.Itoa(timeout)+"ms", "--fail-fast", "-e", rexPrompt)
	return rexReceipt(out, err)
}

func rexReceipt(out []byte, err error) error {
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.TrimSpace(line) == "hergy:received" {
			return nil
		}
	}
	if err != nil && !strings.Contains(string(out), "hergy:submitted") {
		return err
	}
	if err == nil {
		err = errors.New("rex input did not produce a new working status")
	}
	return &terminal.Failure{Kind: terminal.Unconfirmed, Cause: err}
}
