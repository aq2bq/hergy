package teststate

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// WithCallerPane lets a fake herdr report the test's OS session as the
// calling pane's shell. Commands about other panes still use the fixture.
func WithCallerPane(t testing.TB, script string) string {
	t.Helper()
	body, ok := strings.CutPrefix(script, "#!/bin/sh\n")
	if !ok {
		return script
	}
	sid, err := unix.Getsid(0)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`#!/bin/sh
if [ -n "${HERDR_PANE_ID:-}" ] && [ "$*" = "pane process-info --pane $HERDR_PANE_ID" ]; then
  echo '{"result":{"process_info":{"shell_pid":%d,"foreground_process_group_id":%d}}}'
  exit 0
fi
`, sid, sid) + body
}
