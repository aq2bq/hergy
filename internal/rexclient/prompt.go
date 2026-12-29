package rexclient

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// PromptInput identifies the target Rex process and the input to paste.
type PromptInput struct {
	Session, Block, App, Program, Text string
	TimeoutMS                          int
	Wait, RequireIdle                  bool
}

// SubmitPrompt rechecks the foreground before pasting text and pressing Enter.
// RequireIdle refuses a working foreground. Wait confirms the input with a
// newer working report from the same process.
func SubmitPrompt(ctx context.Context, input PromptInput, run func(context.Context, []byte, ...string) ([]byte, error)) ([]byte, error) {
	args, err := json.Marshal(map[string]any{
		"block": input.Block, "app": input.App, "program": input.Program,
		"text": input.Text, "wait": input.Wait, "require_idle": input.RequireIdle,
	})
	if err != nil {
		return nil, err
	}
	if run == nil {
		return Submit(ctx, args, input.Session, input.Block, input.TimeoutMS, rexPrompt)
	}
	return run(ctx, args, "do", "-s", input.Session, "-b", input.Block, "--args", "-",
		"--for", strconv.Itoa(input.TimeoutMS)+"ms", "--fail-fast", "-e", rexPrompt)
}

const rexPrompt = `
local block = rex.args.block
local awaiting = false
local owner
local since
local function matchesReport(record)
  local report = record and record.owner
  if not report or not record.effective_app or record.effective_app ~= rex.args.app
      or not owner or not owner.pid or owner.pid == 0 or report.pid ~= owner.pid then
    return false
  end
  local program = rex.args.program ~= "" and rex.args.program or report.name
  local executable = type(owner.argv0) == "string" and owner.argv0:match("([^/]+)/*$")
  return report.name == owner.name or (program and program ~= "" and
    (owner.name == program or executable == program))
end
rex.on("terminal.program_status_changed", function(ctx, ev)
  if not awaiting or ctx.block_id ~= block or ev.reason ~= "report" then return end
  local state = ev.record
  if matchesReport(state) and state.state == "working" and state.updated_at > since then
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
    if matchesReport(record) then
      if record.state == "blocked" then return refuse("hergy:blocked") end
      if record.state == "error" then return refuse("hergy:not-ready") end
      if record.state == "working" then working = true end
      if record.state == "idle" or record.state == "done" then
        if not since or record.updated_at > since then since = record.updated_at end
      end
    end
  end
  if working and rex.args.require_idle then return refuse("hergy:working") end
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

// PromptReport is the last input-related result reported by the Rex script.
type PromptReport uint8

// These reports distinguish a submitted input from a refusal and a receipt.
const (
	// NoPromptReport indicates the script reported no input result.
	NoPromptReport PromptReport = iota
	PromptSubmitted
	PromptReceived
	PromptBlocked
	PromptWithoutStatus
	PromptNotReady
	PromptWorking
)

// ReadPromptReport interprets the lines emitted by the prompt script.
func ReadPromptReport(output []byte) PromptReport {
	report := NoPromptReport
	for line := range strings.SplitSeq(string(output), "\n") {
		switch strings.TrimSpace(line) {
		case "hergy:received", "hergy:sent":
			return PromptReceived
		case "hergy:submitted":
			report = PromptSubmitted
		case "hergy:blocked":
			return PromptBlocked
		case "hergy:no-status":
			return PromptWithoutStatus
		case "hergy:not-ready":
			return PromptNotReady
		case "hergy:working":
			return PromptWorking
		}
	}
	return report
}
