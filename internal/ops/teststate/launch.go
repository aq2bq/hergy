package teststate

import (
	"os"
	"os/exec" //nolint:depguard // RexLaunch runs only the fake installed in the test directory.
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// LaunchSession is the session returned by RexLaunch.
const LaunchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ef"

// SecondLaunchSession is a separate Rex workspace in the same fixture.
const SecondLaunchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ff"

const launchSessions = `{"sessions":[{"session_id":"` + LaunchSession + `","label":"launch-fixture"},{"session_id":"` + SecondLaunchSession + `","label":"second-fixture"}]}`

// LaunchCaller is the block used to verify the CLI caller when caller-pid is present.
const LaunchCaller = "block:11111111-1111-7111-8111-111111111111"

// RexLaunch provides a fake Rex CLI and socket for launch and teardown tests.
// The returned directory contains the fake panes and the calls trace.
// A test can set status or status.<label>, with the per-block status taking precedence.
// Presence of receipt or receipt.<label> suppresses confirmation after submission.
// refuse-run and refuse-close reject those commands. hold-close accepts the command
// without releasing the block, so callers can exercise their name-release deadline.
func RexLaunch(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("REX_BIN_DIR", root)
	t.Setenv("REX_SERVER", "unix://"+filepath.Join(root, "unused.sock"))
	t.Setenv("REX_BLOCK", "")
	t.Setenv("LAUNCH_REX_FIXTURE", root)
	if err := os.WriteFile(filepath.Join(root, "rex"), []byte(rexLaunchScript), 0o700); err != nil { //nolint:gosec // The shell script is executable only by the test user.
		t.Fatal(err)
	}

	RexSocket(t, func(request RexRequest) string {
		if request.Method == "session.attach_all" || request.Method == "session.list" {
			return launchSessions
		}
		if request.Method == "target.resolve" && slices.Equal(request.Payload.Queries, []string{LaunchCaller}) {
			return `{"results":[{"status":"resolved","target":{"session_id":"` + LaunchSession + `"}}]}`
		}
		if request.Method == "com.superlogical.terminal.process" && request.Payload.Block == LaunchCaller {
			pid, err := os.ReadFile(filepath.Join(root, "caller-pid"))
			if err != nil {
				return ""
			}
			child, err := strconv.Atoi(strings.TrimSpace(string(pid)))
			if err != nil || child <= 0 {
				return ""
			}
			return `{"child":{"pid":` + strconv.Itoa(child) + `}}`
		}
		args := request.Args()
		if len(args) == 0 {
			return ""
		}
		out, err := exec.CommandContext(t.Context(), filepath.Join(root, "rex"), append([]string{"--autostart=false", "--color=never"}, args...)...).Output() //nolint:gosec // Run the fake from the test directory with scripted arguments.
		if err != nil {
			return ""
		}
		return request.Result(out)
	})
	return root
}

const rexLaunchScript = `#!/bin/sh
set -eu
cd "$LAUNCH_REX_FIXTURE"
shift 2
command=$1
case "$command" in
ls)
  printf '%s\n' '` + launchSessions + `'
  ;;
run)
  [ ! -f refuse-run ] || exit 1
  shift
  label=; anchor=; session=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    -s) session=$2; shift ;;
    esac
    shift
  done
  if [ -f "refuse-run.$label" ]; then
    printf 'refused start\n' >&2
    exit 1
  fi
  if [ -f "start-status.$label" ]; then cp "start-status.$label" "status.$label"; fi
  if [ -n "${HERGY_TEST_REGISTRATION_PROBE:-}" ] && [ ! -f registration-at-run.json ]; then
    cp "$HERGY_TEST_REGISTRATION_PROBE" registration-at-run.json
  fi
  while [ "$1" != hergy-rex ]; do shift; done
  rm -f -- "$2"
  seq=0; [ ! -f seq ] || read -r seq < seq
  seq=$((seq + 1)); printf '%s\n' "$seq" > seq
  if [ -n "$anchor" ]; then
    read -r old window < "$anchor"
  else
    window=$(printf 'window:01a27827-3a5c-74e5-a45d-%012d' "$seq")
    printf '%s\n' "$session" > "session.$window"
  fi
  block=$(printf 'block:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  printf '%s %s\n' "$label" "$window" > "$block"
  printf '{"window_id":"%s","block_ids":["%s"]}\n' "$window" "$block"
  ;;
api)
  case "$*" in
  *session.view)
    session=$4
    label=launch-fixture
    [ "$session" != "` + SecondLaunchSession + `" ] || label=second-fixture
    printf '{"session_id":"%s","label":"%s","windows":[' "$session" "$label"
    comma=
    for window in window:*; do
      [ -f "$window" ] || continue
      [ "$(cat "session.$window")" = "$session" ] || continue
      read -r label < "$window"
      [ -n "$label" ] || continue
      printf '%s{"window_id":"%s","label":"%s","layers":[{"blocks":[' "$comma" "$window" "$label"
      comma=,
      sep=
      for block in block:*; do
        [ -f "$block" ] || continue
        read -r title owner < "$block"
        [ "$owner" = "$window" ] || continue
        printf '%s{"block_id":"%s","label":"%s"}' "$sep" "$block" "$title"
        sep=,
      done
      printf ']}]}'
    done
    printf ']}\n'
    ;;
  *session.set_window_label*)
    input=$(cat)
    window=$(printf '%s\n' "$input" | sed 's/.*"window_id":"\([^"]*\)".*/\1/')
    label=$(printf '%s\n' "$input" | sed 's/.*"label":"\([^"]*\)".*/\1/')
    printf '%s\n' "$label" > "$window"
    printf '{}\n'
    ;;
  *block.close*)
    block=$(sed 's/.*"block_id":"\([^"]*\)".*/\1/')
    printf 'close %s\n' "$block" >> calls
    [ ! -f refuse-close ] || exit 1
    if [ -f hold-close ]; then printf '{}\n'; exit 0; fi
    read -r label window < "$block"
    rm -- "$block"
    for candidate in block:*; do
      [ -f "$candidate" ] || continue
      read -r title owner < "$candidate"
      [ "$owner" != "$window" ] || break
    done
    [ "${owner:-}" = "$window" ] || rm -- "$window" "session.$window"
    printf '{}\n'
    ;;
  *) printf '{}\n' ;;
  esac
  ;;
block)
  block=$6
  read -r title window < "$block"
  case "$7" in
  process)
    if [ -f "exit.$title" ]; then printf '{"last_exit":{"exit_code":0}}\n'
    else printf '{"foreground":{"pid":31,"name":"claude"}}\n'; fi
    ;;
  program_status)
    if [ -f "report.$title.json" ]; then cat "report.$title.json"; exit 0; fi
    state=idle; [ ! -f status ] || read -r state < status
    [ ! -f "status.$title" ] || read -r state < "status.$title"
    printf '{"records":[{"app":"claude-code","state":"%s","owner":{"pid":31,"name":"claude"}}]}\n' "$state"
    ;;
  size) if [ "$title" = demo-turns ]; then printf '{"rows":4}\n'; else printf '{"rows":24}\n'; fi ;;
  *) exit 2 ;;
  esac
  ;;
capture)
  read -r title window < "$5"
  printf 'capture %s\n' "$title" >> calls
  cat "screen.$title"
  ;;
do)
  read -r title window < "$5"
  cat > last-prompt.json
  printf 'prompt\n' >> calls
  printf 'hergy:submitted\n'
  if [ -f receipt ] || [ -f "receipt.$title" ]; then exit 1; fi
  printf 'hergy:received\n'
  ;;
send-key)
  printf 'interrupt\n' >> calls
  printf 'idle\n' > status
  ;;
*) exit 2 ;;
esac
`
