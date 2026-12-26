package options

import (
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestReadLanguageInput(t *testing.T) {
	useLanguage(t, i18n.Fallback)
	for _, tc := range []struct {
		name                        string
		argv                        []string
		scanned, parsed, parseError string
	}{
		{name: "no language", argv: []string{"cheat"}},
		{name: "separate", argv: []string{"cheat", "--lang", "en"}, scanned: "en", parsed: "en"},
		{name: "joined", argv: []string{"cheat", "--lang=ja"}, scanned: "ja", parsed: "ja"},
		{name: "empty joined", argv: []string{"cheat", "--lang="}},
		{name: "missing value", argv: []string{"cheat", "--lang"},
			parseError: "--lang needs a value; write the value after the option"},
		{name: "duplicate first scanned last parsed", argv: []string{"cheat", "--lang", "ja", "--lang=en"}, scanned: "ja", parsed: "en"},
		{name: "before positional", argv: []string{"show", "--lang", "ja", "demo"}, scanned: "ja", parsed: "ja"},
		{name: "after positional", argv: []string{"show", "demo", "--lang=ja"}, scanned: "ja", parsed: "ja"},
		{name: "before command", argv: []string{"--lang=ja", "cheat"}, scanned: "ja",
			parseError: "unknown command \"--lang=ja\" (see `hergy help`)"},
		{name: "after separator", argv: []string{"cheat", "--", "--lang=ja"}, scanned: "ja",
			parseError: "hergy cheat takes no positional arguments: [--lang=ja]; run `hergy cheat` on its own"},
		{name: "single dash only parsed", argv: []string{"cheat", "-lang", "ja"}, parsed: "ja"},
		{name: "language token consumed as another flag's value", argv: []string{"new", "--dir", "--lang=ja"}, scanned: "ja",
			parseError: "hergy new needs a team template name"},
		{name: "language after help", argv: []string{"cheat", "--help", "--lang", "ja"}, scanned: "ja"},
		{name: "flag-shaped message after separator", argv: []string{"nudge", "lead", "--team", "demo", "--dry", "--", "--lang=ja"}, scanned: "ja"},
		{name: "parse error before language", argv: []string{"cheat", "--bogus", "--lang=ja"}, scanned: "ja",
			parseError: "unknown option \"--bogus\" (see `hergy cheat --help`)"},
		{name: "next flag consumed as language", argv: []string{"cheat", "--lang", "--ai"}, scanned: "--ai", parsed: "--ai"},
		{name: "unknown explicit", argv: []string{"cheat", "--lang=invalid"}, scanned: "invalid", parsed: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invocation := Read(tc.argv)
			if got := invocation.ExplicitLanguage(); got != tc.scanned {
				t.Errorf("ScanLang = %q, want %q", got, tc.scanned)
			}
			_, err := invocation.Command()
			switch {
			case tc.parseError != "":
				if err == nil || err.Error() != tc.parseError {
					t.Errorf("Parse error = %v, want %q", err, tc.parseError)
				}
			case err != nil:
				t.Fatalf("Parse: %v", err)
			case invocation.parsed != tc.parsed:
				t.Errorf("Parse language = %q, want %q", invocation.parsed, tc.parsed)
			}
		})
	}
}
