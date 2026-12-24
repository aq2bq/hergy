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
	//nolint:gosec // The fake Rex CLI must be executable inside the temporary fixture directory.
	if err := os.WriteFile(filepath.Join(root, "rex"), []byte(rexLaunchScript), 0o755); err != nil {
		t.Fatal(err)
	}

	RexSocket(t, func(request RexRequest) string { return launchReply(root, request) })
	return root
}

func launchReply(root string, request RexRequest) string {
	switch request.Method {
	case "session.attach_all":
		return `{"sessions":[{"session_id":"` + LaunchSession + `","label":"launch-fixture"}]}`
	case "session.view":
		if launchFile(root, "fail-view") != "" {
			return ""
		}
		return launchView(root)
	}
	fields := strings.Fields(launchFile(root, request.Payload.Block))
	if len(fields) != 2 {
		return ""
	}
	label := fields[0]
	switch request.Method {
	case "com.superlogical.terminal.process":
		if reply := launchFile(root, "process-"+label); reply != "" {
			return reply
		}
		return `{"foreground":{"pid":31,"name":"claude"}}`
	case "com.superlogical.terminal.program_status":
		state := launchFile(root, "status-"+label)
		if state == "" {
			state = launchFile(root, "status")
		}
		if state == "" {
			state = "idle"
		}
		return fmt.Sprintf(`{"records":[{"app":"claude-code","state":%q,"owner":{"pid":31,"name":"claude"}}]}`, state)
	case "com.superlogical.terminal.size":
		if reply := launchFile(root, "rows-"+label); reply != "" {
			if reply == "unavailable" {
				return ""
			}
			return reply
		}
		if label == "demo-turns" {
			return `{"rows":4}`
		}
		return `{"rows":24}`
	default:
		return ""
	}
}

func launchFile(root, file string) string {
	data, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func launchView(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	type block struct {
		ID    string `json:"block_id"`
		Label string `json:"label"`
	}
	type layer struct {
		Blocks []block `json:"blocks"`
	}
	type window struct {
		ID     string  `json:"window_id"`
		Label  string  `json:"label"`
		Layers []layer `json:"layers"`
	}
	var windows []window
	blocks := make(map[string][]block)
	for _, entry := range entries {
		file := entry.Name()
		switch {
		case strings.HasPrefix(file, "window:"):
			if label := launchFile(root, file); label != "" {
				windows = append(windows, window{ID: file, Label: label})
			}
		case strings.HasPrefix(file, "block:"):
			if fields := strings.Fields(launchFile(root, file)); len(fields) == 2 {
				blocks[fields[1]] = append(blocks[fields[1]], block{ID: file, Label: fields[0]})
			}
		}
	}
	for i := range windows {
		windows[i].Layers = []layer{{Blocks: blocks[windows[i].ID]}}
	}
	data, err := json.Marshal(struct {
		Session string   `json:"session_id"`
		Label   string   `json:"label"`
		Windows []window `json:"windows"`
	}{Session: LaunchSession, Label: "launch-fixture", Windows: windows})
	if err != nil {
		return ""
	}
	return string(data)
}

const rexLaunchScript = `#!/bin/sh
set -eu
cd "$LAUNCH_REX_FIXTURE"
shift 2
command=$1
case "$command" in
run)
  shift
  label=; anchor=; ratio=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    --ratio) ratio=$2; shift ;;
    esac
    shift
  done
  while [ "$1" != hergy-rex ]; do shift; done
  rm -f -- "$2"
  printf 'run %s %s\n' "$label" "$anchor" >> calls
  [ ! -f "fail-run-$label" ] || exit 6
  printf '%s\n' "$ratio" > "ratio-$label"
  if [ -n "$anchor" ]; then
    read -r old window < "$anchor"
  elif [ "$label" = demo-helper ]; then
    window=window:01a27827-3a5c-74e5-a45d-90b85942a5e2
  else
    window=window:01a27827-3a5c-74e5-a45d-90b85942a5e1
  fi
  seq=0; [ ! -f seq ] || read -r seq < seq
  seq=$((seq + 1)); printf '%s\n' "$seq" > seq
  block=$(printf 'block:01a27827-3a5c-74e5-a45d-%012d' "$seq")
  printf '%s %s\n' "$label" "$window" > "$block"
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
    [ ! -f "fail-close-$block" ] || exit 6
    if [ -f "retain-$block" ]; then printf '{}\n'; exit 0; fi
    read -r label window < "$block"
    rm -- "$block"
    for candidate in block:*; do
      [ -f "$candidate" ] || continue
      read -r title owner < "$candidate"
      [ "$owner" != "$window" ] || break
    done
    [ "${owner:-}" = "$window" ] || rm -- "$window"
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
  cat >/dev/null
  read -r label window < "$5"
  printf 'prompt %s\n' "$label" >> calls
  if [ -f "fail-prompt-$label" ]; then printf 'hergy:blocked\n'; exit 3; fi
  printf 'hergy:submitted\n'
  if [ -f receipt ] || [ -f "no-receipt-$label" ]; then exit 1; fi
  printf 'hergy:received\n'
  ;;
send-key)
  printf 'interrupt %s\n' "$5" >> calls
  [ ! -f fail-interrupt ] || exit 6
  if [ -f exit-on-interrupt ]; then rm -- "$5"; else printf 'idle\n' > status; fi
  ;;
*) exit 2 ;;
esac
`
