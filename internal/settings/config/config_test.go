package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/i18n"
)

func TestConfigDistinguishesAbsentAndEmptyProjects(t *testing.T) {
	for _, test := range []struct {
		text    string
		present bool
	}{
		{"version: 1\n", false},
		{"version: 1\nprojects: []\n", true},
	} {
		cfg, err := ReadConfig(test.text, "config.yaml")
		if err != nil {
			t.Fatal(err)
		}
		paths, present, err := cfg.ProjectPaths()
		if len(paths) != 0 || present != test.present || err != nil {
			t.Errorf("ProjectPaths for %q = %v, %v, %v", test.text, paths, present, err)
		}
	}
}

func TestValidateChecksLanguageBeforeProjectPaths(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, test := range []struct {
		text string
		want string
	}{
		{"version: 1\nlang: unsupported\nprojects: [relative]\n", "unsupported"},
		{"version: 1\nlang: en\nprojects: [relative]\n", "relative"},
	} {
		if err := os.WriteFile(path, []byte(test.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Validate(path); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Validate for %q = %v, want problem about %q", test.text, err, test.want)
		}
	}
}
