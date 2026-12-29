local function prompt(rex, print)
-- INSERT_REX_PROMPT
end

local codex = {pid = 42, name = "codex"}
local renamed = {pid = 42, name = "codex.1.old"}
local target = {effective_app = "codex", owner = codex}
local other = {app = "other", effective_app = "other", owner = codex}
local missing = {app = "codex", owner = codex}

local cases = {
  {name = "other-app-first", reports = {other, target},
    receive = "2", stop = 0, pastes = 1},
  {name = "missing-effective-app-first", reports = {missing, target},
    receive = "2", stop = 0, pastes = 1},
  {name = "no-target-app", reports = {other, missing},
    receive = "", stop = -1, pastes = 1},
  {name = "different-pid", reports = {{effective_app = "codex", owner = {pid = 43, name = "codex"}}},
    receive = "", stop = -1, pastes = 1},
  {name = "different-program", foreground = {pid = 42, name = "zsh", argv0 = "-zsh"},
    reports = {target}, receive = "", stop = 3, pastes = 0},
  -- Rex can retain the renamed owner while the foreground has its original name and no path.
  {name = "deleted-codex", foreground = {pid = 42, name = "codex", argv0 = "/fixture/bin/codex"},
    initial_owner = renamed, reports = {{effective_app = "codex", owner = renamed}},
    receive = "1", stop = 0, pastes = 1},
}

for _, fixture in ipairs(cases) do
  local handler
  local stop, step, pastes = -1, 0, 0
  local received = {}
  local tested_rex = {
    args = {block = "fixture", app = "codex", program = "codex", text = "fixture",
      wait = true, require_idle = true},
    session_id = "fixture",
    on = function(event, callback)
      assert(event == "terminal.program_status_changed", event)
      handler = callback
    end,
    after = function(_, callback) callback() end,
    stop = function(code) stop = code end,
    call = function(method, args)
      if method == "com.superlogical.terminal.process" then
        return {foreground = fixture.foreground or codex}
      end
      if method == "com.superlogical.terminal.program_status" then
        return {records = {{state = "done", owner = fixture.initial_owner or codex,
          effective_app = "codex", updated_at = "2026-01-01T00:00:00Z"}}}
      end
      assert(method == "block.event", method)
      local event = args.event
      if event.type == "paste" then
        pastes = pastes + 1
      end
      if event.type == "key" and event.payload.action == "release" then
        for i, report in ipairs(fixture.reports) do
          if stop ~= -1 then break end
          step = i
          handler({block_id = "fixture"}, {reason = "report", record = {
            app = report.app, effective_app = report.effective_app, owner = report.owner,
            state = "working", updated_at = "2026-01-01T00:00:01Z",
          }})
        end
      end
      return {}
    end,
  }
  prompt(tested_rex, function(line)
    if line == "hergy:received" then
      received[#received + 1] = step
    end
  end)

  local receipt_steps = table.concat(received, ",")
  local passed = receipt_steps == fixture.receive and stop == fixture.stop and pastes == fixture.pastes
  print(string.format("prompt-receipt %s %s: receipt events=[%s] stop=%d pastes=%d; expected [%s], %d, %d",
    passed and "pass" or "fail", fixture.name, receipt_steps, stop, pastes,
    fixture.receive, fixture.stop, fixture.pastes))
end
