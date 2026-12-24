package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/version"
)

func TestCommandHelpAndCheatGolden(t *testing.T) {
	golden, err := filepath.Abs("testdata/command-help.golden")
	if err != nil {
		t.Fatal(err)
	}
	newFixture(t)
	want := readFile(t, golden)
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			got := commandHelpAndCheat(t, lang)
			if got == want {
				return
			}
			gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range min(len(gotLines), len(wantLines)) {
				if gotLines[i] != wantLines[i] {
					t.Fatalf("command-help.golden line %d\n got %q\nwant %q", i+1, gotLines[i], wantLines[i])
				}
			}
			t.Fatalf("command-help.golden line count = %d, want %d", len(gotLines), len(wantLines))
		})
	}
}

func commandHelpAndCheat(t *testing.T, lang string) string {
	t.Helper()
	var text strings.Builder
	appendOutput := func(args ...string) {
		t.Helper()
		fmt.Fprintf(&text, "== hergy %s ==\n", strings.Join(args, " "))
		stdout, stderr, code := run(append(args, "--lang", lang)...)
		if code != 0 || stderr != "" {
			t.Fatalf("hergy %v with --lang %s: exit %d, stderr %q", args, lang, code, stderr)
		}
		text.WriteString(stdout)
		text.WriteByte('\n')
	}
	appendOutput("--help")
	for _, command := range options.Commands() {
		if command == "version" {
			continue // version returns a build-dependent line, even with --help.
		}
		appendOutput(command, "--help")
	}
	appendOutput("cheat")
	appendOutput("cheat", "--ai")
	return strings.TrimSuffix(text.String(), "\n")
}

func TestVersionDispatchPrintsTheBuildVersion(t *testing.T) {
	newFixture(t)
	wantLines(t, mustRun(t, "version"), version.Line())
}
