package teststate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient/rexfixture"
)

// LaunchSession is the session returned by RexLaunch.
const LaunchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ef"

// LaunchInstance is the active server reported by RexLaunch.
const LaunchInstance = "launch-fixture"

// SecondLaunchSession is the fixture's other workspace.
const SecondLaunchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ff"

// LaunchCaller is a synthetic block outside the managed team instance windows.
const LaunchCaller = "block:11111111-1111-7111-8111-111111111111"

const launchSessions = `{"sessions":[{"session_id":"` + LaunchSession + `","label":"launch-fixture"},{"session_id":"` + SecondLaunchSession + `","label":"second-fixture"}]}`

// RexLaunch provides a fake Rex CLI and socket for launch and teardown tests.
// Window and block files model placement. A block can override the default
// status through <block>.status and supply a process reply through <block>.process.
// <block>.argv records the launched argument vector. <block>.screen supplies captured text. start-status.<label> supplies the initial
// status reply for each newly placed block of the label.
// fail-run, fail-start, fail-close and keep-block select targets, one per line;
// "*" selects every target. The calls and splits files record operations.
func RexLaunch(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
	t.Setenv("REX_BIN_DIR", root)
	t.Setenv("REX_SERVER", "unix://"+filepath.Join(root, "unused.sock"))
	t.Setenv("REX_BLOCK", "")
	t.Setenv("LAUNCH_REX_FIXTURE", root)
	if err := os.WriteFile(filepath.Join(root, "rex"), []byte(rexLaunchScript), 0o700); err != nil { //nolint:gosec // G306: Rex runs this private test executable.
		t.Fatal(err)
	}

	rexfixture.RexSocket(t, func(request rexfixture.RexRequest) string {
		return launchReply(root, request)
	})
	return root
}

type launchBlock struct {
	ID    string `json:"block_id"`
	Label string `json:"label"`
}

type launchLayer struct {
	Blocks []launchBlock `json:"blocks"`
}

type launchWindow struct {
	ID     string        `json:"window_id"`
	Label  string        `json:"label"`
	Layers []launchLayer `json:"layers"`
}

func launchReply(root string, request rexfixture.RexRequest) string {
	switch request.Method {
	case "session.attach_all", "session.list":
		return launchSessions
	case "session.attach":
		view := launchView(root, request.Payload.Session)
		if view == "" {
			return ""
		}
		return `{"view":` + view + `}`
	case "server.status":
		return `{"instance_id":"` + LaunchInstance + `"}`
	case "target.resolve":
		if len(request.Payload.Queries) != 1 {
			return ""
		}
		block := request.Payload.Queries[0]
		if !strings.HasPrefix(block, "block:") || filepath.Base(block) != block {
			return ""
		}
		if launchFile(filepath.Join(root, "fail-resolve")) == block {
			return ""
		}
		_, window, found := strings.Cut(launchFile(filepath.Join(root, block)), " ")
		findBlock := slices.Contains(request.Payload.Kinds, "block")
		caller := !findBlock && (block == LaunchCaller || launchFile(filepath.Join(root, block+".process")) != "")
		if !found && !caller {
			return `{"results":[{"status":"not_found"}]}`
		}
		session := launchWindowSession(root, window)
		if findBlock {
			return fmt.Sprintf(`{"results":[{"status":"resolved","target":{"kind":"block","id":%q,"session_id":%q,"window_id":%q}}]}`, block, session, window)
		}
		return fmt.Sprintf(`{"results":[{"status":"resolved","target":{"kind":"session","id":%q,"session_id":%q}}]}`, session, session)
	case "session.view":
		if _, err := os.Stat(filepath.Join(root, "fail-view")); err == nil {
			return ""
		}
		return launchView(root, request.Payload.Session)
	}
	return launchBlockReply(root, request)
}

func launchWindowSession(root, window string) string {
	if session := launchFile(filepath.Join(root, "session."+window)); session != "" {
		return session
	}
	return LaunchSession
}

func launchView(root, session string) string {
	label := "launch-fixture"
	switch session {
	case LaunchSession:
	case SecondLaunchSession:
		label = "second-fixture"
	default:
		return ""
	}
	windowPaths, _ := filepath.Glob(filepath.Join(root, "window:*"))
	blockPaths, _ := filepath.Glob(filepath.Join(root, "block:*"))
	blocks := make(map[string][]launchBlock)
	for _, path := range blockPaths {
		id := filepath.Base(path)
		if strings.Contains(id, ".") {
			continue
		}
		parts := strings.Fields(launchFile(path))
		if len(parts) != 2 {
			continue
		}
		blocks[parts[1]] = append(blocks[parts[1]], launchBlock{ID: id, Label: parts[0]})
	}
	windows := make([]launchWindow, 0, len(windowPaths))
	for _, path := range windowPaths {
		id, windowLabel := filepath.Base(path), launchFile(path)
		if windowLabel != "" && launchWindowSession(root, id) == session {
			windows = append(windows, launchWindow{ID: id, Label: windowLabel, Layers: []launchLayer{{Blocks: blocks[id]}}})
		}
	}
	encoded, _ := json.Marshal(windows)
	return fmt.Sprintf(`{"session_id":%q,"label":%q,"windows":%s}`, session, label, encoded)
}

func launchBlockReply(root string, request rexfixture.RexRequest) string {
	block := request.Payload.Block
	if !strings.HasPrefix(block, "block:") || filepath.Base(block) != block {
		return ""
	}
	path := filepath.Join(root, block)
	label, window, found := strings.Cut(launchFile(path), " ")
	if found && request.Payload.Session != launchWindowSession(root, window) {
		return ""
	}
	if request.Method == "com.superlogical.terminal.process" {
		if reply := launchFile(path + ".process"); reply != "" {
			return reply
		}
	}
	if !found {
		return ""
	}
	switch request.Method {
	case "com.superlogical.terminal.process":
		return `{"foreground":{"pid":31,"name":"claude"}}`
	case "com.superlogical.terminal.program_status":
		if reply := launchFile(path + ".status"); reply != "" {
			return reply
		}
		state := launchFile(filepath.Join(root, "status"))
		if state == "" {
			state = "idle"
		}
		return LaunchStatus(state)
	case "com.superlogical.terminal.size":
		if rows := launchFile(filepath.Join(root, "rows-"+label)); rows != "" {
			if rows == "unavailable" {
				return ""
			}
			return rows
		}
		if strings.HasSuffix(label, "-turns") {
			return `{"rows":4}`
		}
		return `{"rows":24}`
	case "com.superlogical.terminal.format":
		text, err := os.ReadFile(path + ".screen")
		if err == nil {
			if err := traceLaunchCapture(root, label); err != nil {
				return ""
			}
		} else {
			if !os.IsNotExist(err) {
				return ""
			}
			text, err = os.ReadFile(filepath.Join(root, "screen"))
			if os.IsNotExist(err) {
				text = []byte("fixture screen")
			} else if err != nil {
				return ""
			}
		}
		encoded, _ := json.Marshal(string(text))
		return `{"content":` + string(encoded) + `}`
	case "com.superlogical.terminal.program_resume_records":
		return `{"records":[]}`
	}
	return ""
}

// LaunchStatus encodes a simple program status reply for a fixture block.
func LaunchStatus(state string) string {
	return fmt.Sprintf(`{"records":[{"app":"claude-code","state":%q,"updated_at":"2026-01-01T00:00:00Z","owner":{"pid":31,"name":"claude"}}]}`, state)
}

func traceLaunchCapture(root, label string) error {
	log, err := os.OpenFile(filepath.Join(root, "calls"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(log, "capture", label)
	return errors.Join(err, log.Close())
}

func launchFile(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

const rexLaunchScript = `#!/bin/sh
set -eu
cd "$LAUNCH_REX_FIXTURE"
shift 2
command=$1
matches_target() {
  [ -f "$1" ] || return 1
  while IFS= read -r target || [ -n "$target" ]; do
    if [ "$target" = "$2" ] || [ "$target" = "*" ]; then return 0; fi
  done < "$1"
  return 1
}
case "$command" in
config)
  printf '{}\n'
  ;;
ls)
  printf '%s\n' '` + launchSessions + `'
  ;;
run)
  shift
  label=; anchor=; split=; ratio=; session=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    -s) session=$2; shift ;;
    --split) split=$2; shift ;;
    --ratio) ratio=$2; shift ;;
    esac
    shift
  done
  if [ -n "${HERGY_TEST_REGISTRATION_PROBE:-}" ] && [ ! -f registration-at-run.json ]; then
    cp "$HERGY_TEST_REGISTRATION_PROBE" registration-at-run.json
  fi
  while [ "$1" != hergy-rex ]; do shift; done
  if [ -f "$2" ]; then
    sed -n "s/^GY_ACTOR='\([^']*\)'$/\1/p" "$2" >> actors
  fi
  rm -f -- "$2"
  seq=0; [ ! -f seq ] || read -r seq < seq
  seq=$((seq + 1))
  if [ -n "$anchor" ]; then
    read -r old window < "$anchor"
  else
    window=$(printf 'window:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  fi
  printf 'run %s %s %s\n' "$label" "$window" "$anchor" >> calls
  if matches_target fail-run "$label"; then
    printf 'refused start\n' >&2
    exit 6
  fi
  printf '%s\n' "$seq" > seq
  if [ -n "$anchor" ]; then
    printf '%s %s %s\n' "$label" "$split" "$ratio" >> splits
  else
    printf '%s\n' "$session" > "session.$window"
  fi
  block=$(printf 'block:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  printf '%s %s\n' "$label" "$window" > "$block"
  shift 2
  printf '%s\0' "$@" > "$block.argv"
  if [ -f "start-status.$label" ]; then cp "start-status.$label" "$block.status"; fi
  if [ -f "start-process.$label" ]; then cp "start-process.$label" "$block.process"; fi
  if [ -f "start-screen.$label" ]; then cp "start-screen.$label" "$block.screen"; fi
  if matches_target fail-start "$label"; then
    printf '{"last_exit":{"exit_code":7}}\n' > "$block.process"
  fi
  printf '{"window_id":"%s","block_ids":["%s"]}\n' "$window" "$block"
  ;;
api)
  case "$*" in
  *session.set_window_label*)
    input=$(cat)
    window=$(printf '%s\n' "$input" | sed 's/.*"window_id":"\([^"]*\)".*/\1/')
    label=$(printf '%s\n' "$input" | sed 's/.*"label":"\([^"]*\)".*/\1/')
    [ ! -f fail-window-label ] || exit 6
    printf '%s\n' "$label" > "$window"
    printf '{}\n'
    ;;
  *block.close*)
    block=$(sed 's/.*"block_id":"\([^"]*\)".*/\1/')
    printf 'close %s\n' "$block" >> calls
    if matches_target fail-close "$block"; then
      printf 'fixture close refused\n' >&2
      exit 1
    fi
    if matches_target keep-block "$block"; then
      printf '{}\n'
      exit 0
    fi
    read -r label window < "$block"
    block_session=` + LaunchSession + `
    if [ -f "session.$window" ]; then
      read -r block_session < "session.$window"
    fi
    if [ "$4" != "$block_session" ]; then
      printf 'fixture block belongs to a different session\n' >&2
      exit 1
    fi
    rm -- "$block"
    rm -f -- "$block".*
    for candidate in block:*; do
      case "$candidate" in *.*) continue ;; esac
      [ -f "$candidate" ] || continue
      read -r title owner < "$candidate"
      [ "$owner" != "$window" ] || break
    done
    [ "${owner:-}" = "$window" ] || rm -f -- "$window" "session.$window"
    if matches_target fail-view-after-close "$block"; then
      touch fail-view
    fi
    printf '{}\n'
    ;;
  *session.focus_block*)
    cat >/dev/null
    printf 'focus\n' >> calls
    [ ! -f fail-focus ] || exit 6
    printf '{}\n'
    ;;
  *) printf '{}\n' ;;
  esac
  ;;
do)
  read -r label window < "$5"
  if [ -f "no-status-$label" ]; then cat >/dev/null; printf 'hergy:no-status\n'; exit 3; fi
  cat > last-prompt.json
  printf 'prompt %s\n' "$label" >> calls
  if [ -f "fail-prompt-$label" ]; then printf 'hergy:blocked\n'; exit 3; fi
  printf 'hergy:submitted\n'
  if [ -f receipt ] || [ -f "no-receipt-$label" ]; then exit 1; fi
  printf 'hergy:received\n'
  ;;
send-key)
  printf 'interrupt %s\n' "$5" >> calls
  [ ! -f fail-interrupt ] || exit 6
  [ ! -f hold-interrupt ] || exit 0
  if [ -f exit-on-interrupt ]; then rm -f -- "$5" "$5".*; else printf 'idle\n' > status; fi
  ;;
*) exit 2 ;;
esac
`
