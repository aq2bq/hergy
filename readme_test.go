package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"github.com/aq2bq/hergy/internal/settings/templateyaml"
	"github.com/aq2bq/hergy/internal/source"
	"go.yaml.in/yaml/v3"
)

const (
	readmeTeam     = "A team template (team.yaml)"
	readmeProfiles = "profiles.yaml"
	readmeRoadmap  = "What's next"
)

var readmeHeadings = map[string]string{
	"hergy は何をして、何をしないのか":  "What hergy does, and what it doesn't",
	"インストール":               "Install",
	"はじめかた":                "Getting started",
	"チームインスタンス間の連携":        "Working across team instances",
	"チームテンプレート（team.yaml）": readmeTeam,
	"これから":                 readmeRoadmap,
	"変更を送るとき":              "Contributing",
	"ライセンス":                "License",
}

type readmeExample struct {
	file string
	line int
	text string
}

type readme struct {
	headings []string
	commands map[string]struct{}
	examples []readmeExample
}

var (
	readmeFence       = regexp.MustCompile(`^ {0,3}(\x60{3,}|~{3,})[ \t]*(.*)$`)
	readmeInlineCode  = regexp.MustCompile(`\x60+([^\x60]+)\x60+`)
	readmeCommand     = regexp.MustCompile(`\bhergy[ \t]+([a-z][a-z0-9-]*)\b`)
	readmeMainHeading = regexp.MustCompile(`^ {0,3}##[ \t]+(.+?)(?:[ \t]+#+)?[ \t]*$`)
)

func readREADME(t *testing.T, path string) readme {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	doc := readme{commands: map[string]struct{}{}}
	var heading, fence, language string
	var firstLine int
	var body strings.Builder
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		marker := readmeFence.FindStringSubmatch(line)
		switch {
		case fence != "":
			if len(marker) == 0 || !strings.HasPrefix(marker[1], fence) || strings.TrimSpace(marker[2]) != "" {
				body.WriteString(line + "\n")
				continue
			}
			if heading != readmeRoadmap {
				switch language {
				case "yaml", "yml":
					if heading == readmeTeam || heading == readmeProfiles {
						file := "team.yaml"
						if heading == readmeProfiles {
							file = "profiles.yaml"
						}
						doc.examples = append(doc.examples, readmeExample{file, firstLine, body.String()})
					}
				case "sh", "bash", "zsh", "shell", "console":
					for line := range strings.SplitSeq(body.String(), "\n") {
						if !strings.HasPrefix(strings.TrimSpace(line), "#") {
							doc.addCommands(line)
						}
					}
				}
			}
			fence = ""
			body.Reset()
		case len(marker) != 0:
			fence, firstLine = marker[1], i+2
			info := strings.Fields(marker[2])
			language = ""
			if len(info) > 0 {
				language = strings.ToLower(info[0])
			}
		default:
			if title := readmeMainHeading.FindStringSubmatch(line); title != nil {
				heading = title[1]
				if translated, ok := readmeHeadings[heading]; ok {
					heading = translated
				}
				if heading != readmeRoadmap {
					doc.headings = append(doc.headings, heading)
				}
			}
			if heading != readmeRoadmap {
				for _, span := range readmeInlineCode.FindAllStringSubmatch(line, -1) {
					doc.addCommands(span[1])
				}
			}
		}
	}
	if fence != "" {
		t.Fatalf("%s:%d: unclosed code fence", path, firstLine-1)
	}
	return doc
}

func (doc readme) addCommands(text string) {
	for _, match := range readmeCommand.FindAllStringSubmatch(text, -1) {
		doc.commands[match[1]] = struct{}{}
	}
}

func TestREADMEHeadingsAndCommandsStayInSync(t *testing.T) {
	en, ja := readREADME(t, "README.md"), readREADME(t, "README.ja.md")
	if !slices.Equal(en.headings, ja.headings) {
		t.Errorf("## headings out of sync\nREADME.md:    %q\nREADME.ja.md: %q", en.headings, ja.headings)
	}
	enCommands, jaCommands := slices.Sorted(maps.Keys(en.commands)), slices.Sorted(maps.Keys(ja.commands))
	if !slices.Equal(enCommands, jaCommands) {
		t.Errorf("hergy commands out of sync\nREADME.md:    %v\nREADME.ja.md: %v", enCommands, jaCommands)
	}
}

func TestREADMEConfigurationExamples(t *testing.T) {
	if err := i18n.Init(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"README.md", "README.ja.md"} {
		t.Run(path, func(t *testing.T) {
			found := map[string]bool{}
			for _, example := range readREADME(t, path).examples {
				found[example.file] = true
				label := fmt.Sprintf("%s:%d (%s)", path, example.line, example.file)
				switch example.file {
				case "team.yaml":
					checkREADMETeam(t, label, example.text)
				case "profiles.yaml":
					checkREADMEProfiles(t, label, example.text)
				}
			}
			for _, file := range []string{"team.yaml", "profiles.yaml"} {
				if !found[file] {
					t.Errorf("%s has no %s YAML example", path, file)
				}
			}
		})
	}
}

func checkREADMETeam(t *testing.T, label, text string) {
	t.Helper()
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(text), &root); err != nil {
		t.Errorf("%s: %v", label, err)
		return
	}
	checkREADMETeamKeys(t, label, &root)

	dir := t.TempDir()
	project, err := place.NewProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = templateyaml.Read(templateyaml.Input{
		YAML: text, Name: "myteam", Layer: source.LayerLocal,
		TeamYAMLPath: filepath.Join(dir, "team.yaml"), TeamDir: dir, Base: project, Reader: source.Disk{},
	})
	if err != nil {
		t.Errorf("%s: %v", label, err)
	}
}

func checkREADMETeamKeys(t *testing.T, label string, node *yaml.Node) {
	t.Helper()
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			switch key.Value {
			case "team", "prompt", "cwd", "mission", "docs", "roles", "may_spawn":
				t.Errorf("%s: example uses legacy key %q on YAML line %d", label, key.Value, key.Line)
			}
		}
	}
	for _, child := range node.Content {
		checkREADMETeamKeys(t, label, child)
	}
}

func checkREADMEProfiles(t *testing.T, label, text string) {
	t.Helper()
	profiles, err := profileyaml.ParseProfiles(text, label)
	if err != nil {
		t.Error(err)
		return
	}
	if len(profiles) == 0 {
		t.Errorf("%s: missing profile entries", label)
	}
	rules := agentcli.ProfileRules{}
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		profile := profiles[name]
		for _, problem := range rules.Problems(profile.Kind, profile.ModelSettings, profile.Args, profile.Env) {
			t.Errorf("%s: profiles.%s.%s: %s", label, name, problem.Field, i18n.Tf(problem.Key, problem.Args...))
		}
		for _, arg := range profile.Args {
			flag, _, _ := strings.Cut(arg, "=")
			switch flag {
			case "--model", "--effort", "--fast":
				t.Errorf("%s: profiles.%s: use a dedicated key instead of %s", label, name, flag)
			}
		}
		if raw := profile.Env[agentcli.EnvConfigContent]; strings.TrimSpace(raw) != "" {
			var config map[string]json.RawMessage
			if err := json.Unmarshal([]byte(raw), &config); err != nil {
				t.Errorf("%s: profiles.%s.%s: %v", label, name, agentcli.EnvConfigContent, err)
			}
			if _, ok := config["model"]; ok {
				t.Errorf("%s: profiles.%s: use the model key instead of %s", label, name, agentcli.EnvConfigContent)
			}
		}
	}
}
