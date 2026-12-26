package launchlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

func TestReadLegacyRecordKeepsPathSpellingAndIdentity(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(filepath.Join(project, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	teamYAML := filepath.Join(project, "team.yaml")
	if err := os.WriteFile(teamYAML, []byte("version: 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	missingProject := filepath.Join(root, "missing")
	missingTeamYAML := filepath.Join(missingProject, "team.yaml")

	for _, tc := range []struct {
		name                  string
		project, templatePath string
		wantProject           string
		wantTeam              string
		compare               domainplace.Comparison
		compareOther          domainplace.Comparison
	}{
		{"existing absolute paths", project, teamYAML, project, teamYAML, domainplace.Same, domainplace.Different},
		{"empty paths", "", "", "", "", domainplace.Unknown, domainplace.Unknown},
		{"relative paths", "project", filepath.Join("project", "team.yaml"), project, teamYAML, domainplace.Same, domainplace.Different},
		{"dot dot and trailing slash", project + "/nested/../", project + "/nested/../team.yaml", project, teamYAML, domainplace.Same, domainplace.Different},
		{"missing absolute paths", missingProject, missingTeamYAML, missingProject, missingTeamYAML, domainplace.Same, domainplace.Different},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			line, err := json.Marshal(map[string]string{
				"command": "up", "team": "team", "workspace": "workspace", "workspace_id": "w1",
				"project": tc.project, "team_yaml": tc.templatePath,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, logName), append(line, '\n'), 0600); err != nil {
				t.Fatal(err)
			}

			log := At(dir)
			records, err := log.Read()
			if err != nil || len(records) != 1 {
				t.Fatalf("Read returned %d records, err = %v", len(records), err)
			}
			rec := records[0]
			if rec.Project != tc.project || rec.TeamYAML != tc.templatePath {
				t.Errorf("record paths = %q, %q, want original %q, %q", rec.Project, rec.TeamYAML, tc.project, tc.templatePath)
			}

			wantProject, wantTeam := projectPath(tc.wantProject), projectPath(tc.wantTeam)
			for _, path := range []struct {
				name string
				got  domainplace.Project
				want domainplace.Project
			}{
				{"project", rec.ProjectPath(), wantProject},
				{"team_yaml", rec.TemplatePath(), wantTeam},
			} {
				if path.got.String() != path.want.String() || path.got.Compare(path.want) != tc.compare {
					t.Errorf("%s = %q, comparison = %v, want %q and %v", path.name, path.got, path.got.Compare(path.want), path.want, tc.compare)
				}
				if got := path.got.Compare(projectPath(root)); got != tc.compareOther {
					t.Errorf("%s compared with unrelated directory = %v, want %v", path.name, got, tc.compareOther)
				}
			}
			latest, ok, err := log.Latest(wantTeam)
			if err != nil || !ok || latest.TeamYAML != tc.templatePath {
				t.Errorf("Latest returned %q, found = %t, err = %v, want %q", latest.TeamYAML, ok, err, tc.templatePath)
			}
		})
	}
}
