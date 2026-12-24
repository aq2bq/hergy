package ops

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/launchlog" // TestValidateWarnsWhenALedgerRuleIsBroken: a write a member of the team made
	"github.com/aq2bq/hergy/internal/settings/definitionyaml"

	// that the rule gives to another member is one warning under the definition's
	// file line, and it does not make a problem (spec-ledger, d-db1b).
	// TestValidateIgnoresWritersOutsideTheTeam: the human, another team and the
	// definition's own name alone are not this team's writer, so no rule is broken
	// (spec-ledger).
	observedplace "github.com/aq2bq/hergy/internal/ops/internal/place"
)

// TestValidateSaysNothingAboutALedgerNoDefinitionWrites: a project whose
// definitions write no ledger: line never starts gy and prints no ledger line,
// so the output of the common case does not change (spec-ledger 5).
func TestValidateSaysNothingAboutALedgerNoDefinitionWrites(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.proj, ".hergy", "profiles.yaml"),
		"version: 1\nprofiles:\n  claude-default:\n    kind: claude\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "roles", "lead.md"),
		"- one\n")
	writeFile(t, filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml"),
		"version: 1\ndescription: a description for the test\nmembers:\n  - name: lead\n    role: lead\n    profile: claude-default\n"+
			"turns:\n  - human -> lead\n  - lead -> human\n")

	stdout, _, code := run("validate")
	if code != 0 {
		t.Fatalf("validate stopped:\n%s", stdout)
	}
	if strings.Contains(stdout, i18n.T("label.ledger")+":") {
		t.Errorf("validate names a ledger no definition writes:\n%s", stdout)
	}
}

// TestTeamNamesAddsTheNamesTheRecordShows: every name a definition runs under is
// its own name plus the names the launch record shows teams were started as from
// it (--as). A record of another definition, or of no team, adds nothing.
func TestTeamNamesAddsTheNamesTheRecordShows(t *testing.T) {
	f := newFixture(t)
	def := &definitionyaml.File{
		Definition: settings.Definition{Name: fixtureDefinitionName()},
		TeamYAML:   observedplace.Observe(filepath.Join(f.proj, ".hergy", "teams", "demo", "team.yaml")),
	}
	log, err := launchlog.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []launchlog.Record{
		{Command: launchlog.CommandUp, Team: fixtureSeen("demo-2"), TeamYAML: def.TeamYAML},
		{Command: launchlog.CommandUp, Team: fixtureSeen("demo"), TeamYAML: def.TeamYAML},
		{Command: launchlog.CommandUp, Team: fixtureSeen("other"), TeamYAML: observedplace.Observe(filepath.Join(f.proj, ".hergy", "teams", "other", "team.yaml"))},
		{Command: launchlog.CommandUp, Team: fixtureSeen(""), TeamYAML: def.TeamYAML},
	} {
		if err := log.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	got := RecordedTeamNames(def)
	want := []string{"demo", "demo-2"}
	if strings.Join(namingStrings(got), ",") != strings.Join(want, ",") {
		t.Errorf("teamNames = %v, want %v", got, want)
	}
}
