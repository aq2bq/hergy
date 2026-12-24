package launcher

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/name"
)

func TestHireRetryPreservesTaskAsOneShellArgument(t *testing.T) {
	f := newRexLaunch(t)
	worker := f.member("helper")
	worker.Purpose = "read 'quoted' docs"
	worker.From, _ = name.ParseMemberName("lead")
	for _, value := range []string{"single 'quoted' line", "line one\n'quote' `literal` $(literal) $VALUE \\end\r\n"} {
		t.Run(strings.SplitN(value, "\n", 2)[0], func(t *testing.T) {
			command := hireRetry("/project", "demo", &worker, value)
			if strings.ContainsAny(command, "\r\n") || !strings.HasSuffix(command, " --from lead") ||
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

func TestRexHireOnlyOffersRehireForAnUnconfirmedBootstrap(t *testing.T) {
	for _, tc := range []struct {
		label, marker string
		confirmed     bool
		unconfirmed   bool
	}{
		{label: "confirmed", confirmed: true},
		{label: "unconfirmed", marker: "no-receipt-demo-helper", unconfirmed: true},
		{label: "refused prompt", marker: "fail-prompt-demo-helper"},
		{label: "refused placement"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			f := newRexLaunch(t)
			f.boot(t)
			worker := f.member("helper")
			worker.From, _ = name.ParseMemberName("lead")
			worker.Purpose = "read the plan"
			if tc.label == "refused placement" {
				f.set(t, "fail-run", worker.Name.String())
			} else if tc.marker != "" {
				f.set(t, tc.marker, "yes")
			}
			err := f.Hire(&worker, "review 'the plan'")
			member := worker.Name.String()
			if f.Received(member) != tc.confirmed || f.Started(member) != tc.confirmed || (err == nil) != tc.confirmed {
				t.Fatalf("hire = %v, trace = %s", err, f.trace(t))
			}
			missing, ok := errors.AsType[*Undelivered](err)
			if ok != tc.unconfirmed {
				t.Fatalf("hire receipt = %v, want unconfirmed = %t", err, tc.unconfirmed)
			}
			if ok {
				for _, want := range []string{"hergy down demo-helper", "hergy hire helper", "--from lead", "--purpose", "--task"} {
					if !strings.Contains(missing.Recovery, want) {
						t.Errorf("hire recovery lacks %q: %s", want, missing.Recovery)
					}
				}
			}
		})
	}
}

func TestRexRepromptOmitsSuccessSummaryWhenNobodyReceived(t *testing.T) {
	f := newRexLaunch(t)
	f.boot(t)
	f.set(t, "receipt", "unconfirmed")
	if err := f.Reprompt(f.starts); !IsUndelivered(err) ||
		strings.Contains(f.out.String(), "reprompted:") ||
		!strings.Contains(f.trace(t), "prompt demo-builder") {
		t.Fatalf("reprompt = %v, output = %s, trace = %s", err, &f.out, f.trace(t))
	}
}
