package cli

import (
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestCommandLanguageInput(t *testing.T) {
	f := newFixture(t)
	t.Cleanup(func() { _ = i18n.Use(i18n.Fallback) })
	mustRun(t, "new", "demo")
	config := filepath.Join(f.cfg, "hergy", "config.yaml")
	for _, tc := range []struct {
		name                 string
		argv                 []string
		config, used         string
		parseError, runError string
	}{
		{name: "fallback", argv: []string{"cheat"}, used: "en"},
		{name: "configuration", argv: []string{"cheat"}, config: "ja", used: "ja"},
		{name: "separate overrides config", argv: []string{"cheat", "--lang", "en"}, config: "ja", used: "en"},
		{name: "joined", argv: []string{"cheat", "--lang=ja"}, config: "en", used: "ja"},
		{name: "empty joined uses config", argv: []string{"cheat", "--lang="}, config: "ja", used: "ja"},
		{name: "missing value", argv: []string{"cheat", "--lang"}, config: "ja", used: "ja",
			parseError: "--lang needs a value; write the value after the option"},
		{name: "duplicate first scanned last parsed", argv: []string{"cheat", "--lang", "ja", "--lang=en"}, used: "ja"},
		{name: "before positional", argv: []string{"show", "--lang", "ja", "demo"}, used: "ja"},
		{name: "after positional", argv: []string{"show", "demo", "--lang=ja"}, used: "ja"},
		{name: "before command", argv: []string{"--lang=ja", "cheat"}, used: "ja",
			parseError: "unknown command \"--lang=ja\" (see `hergy help`)"},
		{name: "after separator", argv: []string{"cheat", "--", "--lang=ja"}, used: "ja",
			parseError: "hergy cheat takes no positional arguments: [--lang=ja]; run `hergy cheat` on its own"},
		{name: "single dash only parsed", argv: []string{"cheat", "-lang", "ja"}, used: "en"},
		{name: "language token consumed as another flag's value", argv: []string{"new", "--dir", "--lang=ja"}, used: "ja",
			parseError: "hergy new needs a team template name"},
		{name: "language after help", argv: []string{"cheat", "--help", "--lang", "ja"}, used: "ja"},
		{name: "flag-shaped message after separator", argv: []string{"nudge", "lead", "--team", "demo", "--dry", "--", "--lang=ja"}, used: "ja"},
		{name: "parse error before language", argv: []string{"cheat", "--bogus", "--lang=ja"}, used: "ja",
			parseError: "unknown option \"--bogus\" (see `hergy cheat --help`)"},
		{name: "next flag consumed as language", argv: []string{"cheat", "--lang", "--ai"}, used: "en",
			runError: "unknown language \"--ai\" (available languages: en, ja); pass one of them to --lang"},
		{name: "unknown explicit", argv: []string{"cheat", "--lang=invalid"}, used: "en",
			runError: "unknown language \"invalid\" (available languages: en, ja); pass one of them to --lang"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, config, "version: 1\nlang: "+tc.config+"\n")
			stdout, stderr, code := run(tc.argv...)
			if got := i18n.HandedLanguage(); got != tc.used {
				t.Errorf("Run language = %q, want %q", got, tc.used)
			}
			wantError := tc.runError
			if wantError == "" {
				wantError = tc.parseError
			}
			checkLanguageCommandResult(t, stdout, stderr, code, wantError)
		})
	}
}

func checkLanguageCommandResult(t *testing.T, stdout, stderr string, code int, wantError string) {
	t.Helper()
	if wantError == "" {
		if code != 0 || stderr != "" || stdout == "" {
			t.Errorf("Run = %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		return
	}
	if code != 1 || stdout != "" || stderr != "error: "+wantError+"\n" {
		t.Errorf("Run = %d, stdout %q, stderr %q; want error %q", code, stdout, stderr, wantError)
	}
}
