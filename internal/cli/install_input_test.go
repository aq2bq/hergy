package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallDispatch(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.cfg, "rex")
	init := filepath.Join(dir, "init.lua")
	rules := filepath.Join(dir, "hergy.lua")
	trace := filepath.Join(dir, "calls")
	t.Setenv("HERGY_TEST_REX_INIT", init)
	t.Setenv("HERGY_TEST_REX_CALLS", trace)
	const initText = "pcall(require, \"hergy\")\n"
	writeFile(t, init, initText)
	// Rex's config check reports the rule source for the staged or installed
	// module. The socket is absent, like Rex when its server is stopped.
	script := `#!/bin/sh
set -eu
[ "$1 $2 $3 $4 $5" = "--autostart=false --color=never config check --json" ]
shift 5
path=${1:-$HERGY_TEST_REX_INIT}
printf '%s\n' "$path" >> "$HERGY_TEST_REX_CALLS"
case "$path" in
  */hergy_check_*.lua)
    for stage in "${path%/*}"/hergy_stage_*.lua; do
      printf '{"path":"%s","resume_rules":[{"source":"%s:2"}]}\n' "$path" "${stage##*/}"
    done
    ;;
  "$HERGY_TEST_REX_INIT")
    if [ -f "${path%/*}/hergy.lua" ]; then
      printf '{"path":"%s","resume_rules":[{"source":"hergy.lua:2"}]}\n' "$path"
    else
      printf '{"path":"%s"}\n' "$path"
    fi
    ;;
  *) printf '{"path":"%s"}\n' "$path" ;;
esac
`
	if err := os.WriteFile(filepath.Join(os.Getenv("REX_BIN_DIR"), "rex"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{{"install", "unknown"}, {"install", "--dry"}} {
		stdout, stderr, code := run(args...)
		if code != 1 || stdout != "" || stderr != "error: Use hergy install or hergy install rex [--dry]\n" {
			t.Errorf("%v = %d, stdout %q, stderr %q", args, code, stdout, stderr)
		}
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatalf("invalid arguments invoked Rex: %v", err)
	}
	row := "Rex resume rules — " + rules + " — restore conversations and the watcher after restart — "
	wantLines(t, mustRun(t, "install"), row+"missing")
	wantLines(t, mustRun(t, "install", "rex", "--dry"), "Would write "+rules)
	if _, err := os.Stat(rules); !os.IsNotExist(err) {
		t.Fatalf("list or preview modified the rules: %v", err)
	}
	wantLines(t, readFile(t, trace), init, init)
	wantLines(t, mustRun(t, "install", "rex"), row+"installed")
	if data := readFile(t, rules); data == "" {
		t.Error("install wrote an empty rule file")
	}
	if got := readFile(t, init); got != initText {
		t.Errorf("install changed the existing loader: %q", got)
	}
}
