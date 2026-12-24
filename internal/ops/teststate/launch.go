package teststate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// LaunchSession is the session returned by RexLaunch.
const LaunchSession = "session:01a27827-3a32-7de2-8311-7bab3356b0ef"

// RexLaunch provides a fake Rex CLI and socket for launch and teardown tests.
// The returned directory contains the fake panes, status and command trace.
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

	RexSocket(t, func(request RexRequest) string {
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

func launchReply(root string, request RexRequest) string {
	switch request.Method {
	case "session.attach_all", "session.list":
		return `{"sessions":[{"session_id":"` + LaunchSession + `","label":"launch-fixture"}]}`
	case "target.resolve":
		return `{"results":[{"status":"resolved","target":{"session_id":"` + LaunchSession + `"}}]}`
	case "session.view":
		return launchView(root)
	}
	return launchBlockReply(root, request)
}

func launchView(root string) string {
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
		id, label := filepath.Base(path), launchFile(path)
		if label != "" {
			windows = append(windows, launchWindow{ID: id, Label: label, Layers: []launchLayer{{Blocks: blocks[id]}}})
		}
	}
	encoded, _ := json.Marshal(windows)
	return fmt.Sprintf(`{"session_id":%q,"label":"launch-fixture","windows":%s}`, LaunchSession, encoded)
}

func launchBlockReply(root string, request RexRequest) string {
	block := request.Payload.Block
	if !strings.HasPrefix(block, "block:") || filepath.Base(block) != block {
		return ""
	}
	path := filepath.Join(root, block)
	if request.Method == "com.superlogical.terminal.process" {
		if caller := launchFile(path + ".caller"); caller != "" {
			return fmt.Sprintf(`{"child":{"pid":%s}}`, caller)
		}
	}
	label, _, found := strings.Cut(launchFile(path), " ")
	if !found {
		return ""
	}
	state := launchFile(path + ".status")
	if state == "" {
		state = launchFile(filepath.Join(root, "status"))
	}
	if state == "" {
		state = "idle"
	}
	switch request.Method {
	case "com.superlogical.terminal.process":
		if state == "failed" {
			return `{"last_exit":{"exit_code":7}}`
		}
		if state == "exited" {
			return `{"last_exit":{"exit_code":0}}`
		}
		return `{"foreground":{"pid":31,"name":"claude"}}`
	case "com.superlogical.terminal.program_status":
		return fmt.Sprintf(`{"records":[{"app":"claude-code","state":%q,"updated_at":"2026-01-01T00:00:00Z","owner":{"pid":31,"name":"claude"}}]}`, state)
	case "com.superlogical.terminal.size":
		if strings.HasSuffix(label, "-turns") {
			return `{"rows":4}`
		}
		return `{"rows":24}`
	case "com.superlogical.terminal.format":
		text, err := os.ReadFile(filepath.Join(root, "screen"))
		if os.IsNotExist(err) {
			text = []byte("fixture screen")
		}
		encoded, _ := json.Marshal(string(text))
		return `{"content":` + string(encoded) + `}`
	case "com.superlogical.terminal.program_resume_records":
		return `{"records":[]}`
	}
	return ""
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
case "$command" in
config)
  printf '{}\n'
  ;;
ls)
  printf '{"sessions":[{"session_id":"` + LaunchSession + `","label":"launch-fixture"}]}\n'
  ;;
run)
  shift
  label=; anchor=; split=; ratio=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    --split) split=$2; shift ;;
    --ratio) ratio=$2; shift ;;
    esac
    shift
  done
  while [ "$1" != hergy-rex ]; do shift; done
  if [ -f "$2" ]; then
    sed -n "s/^GY_ACTOR='\([^']*\)'$/\1/p" "$2" >> actors
  fi
  rm -f -- "$2"
  seq=0; [ ! -f seq ] || read -r seq < seq
  seq=$((seq + 1)); printf '%s\n' "$seq" > seq
  if [ -n "$anchor" ]; then
    read -r old window < "$anchor"
    printf '%s %s %s\n' "$label" "$split" "$ratio" >> splits
  else
    window=$(printf 'window:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  fi
  printf 'run %s %s\n' "$label" "$window" >> calls
  block=$(printf 'block:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  printf '%s %s\n' "$label" "$window" > "$block"
  if [ -f fail-start ] && [ "$(cat fail-start)" = "$label" ]; then
    printf 'failed\n' > "$block.status"
  fi
  printf '{"window_id":"%s","block_ids":["%s"]}\n' "$window" "$block"
  ;;
api)
  case "$*" in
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
    if [ -f close-error ] && [ "$(cat close-error)" = "$block" ]; then
      printf 'fixture close refused\n' >&2
      exit 1
    fi
    if [ -f keep-block ] && [ "$(cat keep-block)" = "$block" ]; then
      printf '{}\n'
      exit 0
    fi
    read -r label window < "$block"
    rm -- "$block"
    rm -f -- "$block.status"
    for candidate in block:*; do
      case "$candidate" in *.status|*.caller) continue ;; esac
      [ -f "$candidate" ] || continue
      read -r title owner < "$candidate"
      [ "$owner" != "$window" ] || break
    done
    [ "${owner:-}" = "$window" ] || rm -- "$window"
    printf '{}\n'
    ;;
  *) printf '{}\n' ;;
  esac
  ;;
do)
  cat >/dev/null
  printf 'prompt\n' >> calls
  printf 'hergy:submitted\n'
  if [ -f receipt ]; then exit 1; fi
  printf 'hergy:received\n'
  ;;
send-key)
  printf 'idle\n' > status
  ;;
*) exit 2 ;;
esac
`
