package launcher

import (
	"os/exec"
	"strings"
	"testing"
)

func TestHireRetryPreservesTaskAsOneShellArgument(t *testing.T) {
	f := newRexLaunch(t)
	worker := f.member("helper")
	worker.Purpose = "read 'quoted' docs"
	for _, value := range []string{"single 'quoted' line", "line one\n'quote' `literal` $(literal) $VALUE \\end\r\n"} {
		t.Run(strings.SplitN(value, "\n", 2)[0], func(t *testing.T) {
			command := hireRetry("/project", "demo", &worker, value)
			if strings.ContainsAny(command, "\r\n") ||
				!strings.Contains(command, "hergy down demo-helper -C '/project' && hergy hire helper --team demo -C '/project' --purpose ") {
				t.Fatalf("recovery = %q", command)
			}
			setup, word := recoveryWord(value, "task")
			cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", setup+"printf '%s' "+word)
			cmd.Dir = t.TempDir()
			got, err := cmd.Output()
			if err != nil || string(got) != value {
				t.Fatalf("task = %q, %v, want %q", got, err, value)
			}
		})
	}
}
