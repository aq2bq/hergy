package teststate

import (
	"os"
	"os/exec"
	"path/filepath"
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
	if err := os.WriteFile(filepath.Join(root, "rex"), []byte(rexLaunchScript), 0o755); err != nil {
		t.Fatal(err)
	}

	RexSocket(t, func(request RexRequest) string {
		if request.Method == "session.attach_all" {
			return `{"sessions":[{"session_id":"` + launchSession + `","label":"launch-fixture"}]}`
		}
		args := request.Args()
		if len(args) == 0 {
			return ""
		}
		out, err := exec.Command(filepath.Join(root, "rex"), append([]string{"--autostart=false", "--color=never"}, args...)...).Output()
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
run)
  shift
  label=; anchor=
  while [ "$1" != -- ]; do
    case "$1" in
    --label) label=$2; shift ;;
    -b) anchor=$2; shift ;;
    esac
    shift
  done
  while [ "$1" != hergy-rex ]; do shift; done
  rm -f -- "$2"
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
  *session.view)
    printf '{"session_id":"` + LaunchSession + `","label":"launch-fixture","windows":['
    comma=
    for window in window:*; do
      [ -f "$window" ] || continue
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
  *) printf '{}\n' ;;
  esac
  ;;
block)
  block=$6
  read -r title window < "$block"
  case "$7" in
  process) printf '{"foreground":{"pid":31,"name":"claude"}}\n' ;;
  program_status)
    state=idle; [ ! -f status ] || read -r state < status
    printf '{"records":[{"app":"claude-code","state":"%s","owner":{"pid":31,"name":"claude"}}]}\n' "$state"
    ;;
  size) if [ "$title" = demo-turns ]; then printf '{"rows":4}\n'; else printf '{"rows":24}\n'; fi ;;
  *) exit 2 ;;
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
