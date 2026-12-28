package main

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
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
	"仕様リファレンス":             "Specification",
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

type readmeSection struct {
	heading  string
	commands map[string]bool
}

type readmeLink struct {
	line   int
	target string
}

type readme struct {
	links    []readmeLink
	sections []readmeSection
	examples []readmeExample
}

var (
	readmeInlineLink    = regexp.MustCompile(`\[[^\]]*\]\(\s*(<[^>]+>|[^\s()]+)`)
	readmeReferenceLink = regexp.MustCompile(`^ {0,3}\[[^\]]+\]:\s*(<[^>]+>|\S+)`)
	readmeFence         = regexp.MustCompile(`^ {0,3}(\x60{3,}|~{3,})[ \t]*(.*)$`)
	readmeInlineCode    = regexp.MustCompile(`\x60+([^\x60]+)\x60+`)
	readmeCommand       = regexp.MustCompile(`\bhergy[ \t]+([a-z][a-z0-9-]*)\b`)
	readmeMainHeading   = regexp.MustCompile(`^ {0,3}##[ \t]+(.+?)(?:[ \t]+#+)?[ \t]*$`)
)

func readREADME(t *testing.T, path string) readme {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	doc := readme{sections: []readmeSection{{heading: "Before the first ## heading"}}}
	var fence, language string
	var firstLine int
	var body strings.Builder
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		marker := readmeFence.FindStringSubmatch(line)
		section := &doc.sections[len(doc.sections)-1]
		switch {
		case fence != "":
			if len(marker) == 0 || !strings.HasPrefix(marker[1], fence) || strings.TrimSpace(marker[2]) != "" {
				body.WriteString(line + "\n")
				continue
			}
			if section.heading != readmeRoadmap {
				switch language {
				case "yaml", "yml":
					if section.heading == readmeTeam || section.heading == readmeProfiles {
						file := "team.yaml"
						if section.heading == readmeProfiles {
							file = "profiles.yaml"
						}
						doc.examples = append(doc.examples, readmeExample{file, firstLine, body.String()})
					}
				case "sh", "bash", "zsh", "shell", "console":
					for line := range strings.SplitSeq(body.String(), "\n") {
						if !strings.HasPrefix(strings.TrimSpace(line), "#") {
							section.addCommands(line)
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
			linkText := readmeInlineCode.ReplaceAllString(line, "")
			for _, match := range readmeInlineLink.FindAllStringSubmatch(linkText, -1) {
				doc.links = append(doc.links, readmeLink{i + 1, strings.Trim(match[1], "<>")})
			}
			if match := readmeReferenceLink.FindStringSubmatch(linkText); match != nil {
				doc.links = append(doc.links, readmeLink{i + 1, strings.Trim(match[1], "<>")})
			}
			if title := readmeMainHeading.FindStringSubmatch(line); title != nil {
				heading := title[1]
				if translated, ok := readmeHeadings[heading]; ok {
					heading = translated
				}
				doc.sections = append(doc.sections, readmeSection{heading: heading})
				section = &doc.sections[len(doc.sections)-1]
			}
			if section.heading != readmeRoadmap {
				for _, span := range readmeInlineCode.FindAllStringSubmatch(line, -1) {
					section.addCommands(span[1])
				}
			}
		}
	}
	if fence != "" {
		t.Fatalf("%s:%d: unclosed code fence", path, firstLine-1)
	}
	doc.sections = slices.DeleteFunc(doc.sections, func(section readmeSection) bool {
		return section.heading == readmeRoadmap
	})
	return doc
}

func (section *readmeSection) addCommands(text string) {
	for _, match := range readmeCommand.FindAllStringSubmatch(text, -1) {
		if section.commands == nil {
			section.commands = map[string]bool{}
		}
		section.commands[match[1]] = true
	}
}

func commandsOnlyIn(section, other readmeSection) []string {
	var commands []string
	for command := range section.commands {
		if !other.commands[command] {
			commands = append(commands, command)
		}
	}
	slices.Sort(commands)
	return commands
}

func (doc readme) headings() []string {
	headings := make([]string, 0, len(doc.sections))
	for _, section := range doc.sections {
		headings = append(headings, section.heading)
	}
	return headings
}

func TestREADMEHeadingsAndCommandsStayInSync(t *testing.T) {
	en, ja := readREADME(t, "README.md"), readREADME(t, "README.ja.md")
	enHeadings, jaHeadings := en.headings(), ja.headings()
	if !slices.Equal(enHeadings, jaHeadings) {
		t.Fatalf("## headings out of sync\nREADME.md:    %q\nREADME.ja.md: %q", enHeadings, jaHeadings)
	}
	for i, section := range en.sections {
		onlyEn := commandsOnlyIn(section, ja.sections[i])
		onlyJa := commandsOnlyIn(ja.sections[i], section)
		if len(onlyEn) > 0 || len(onlyJa) > 0 {
			t.Errorf("hergy commands out of sync in %q\nOnly in README.md:    %v\nOnly in README.ja.md: %v", section.heading, onlyEn, onlyJa)
		}
	}
}

func TestREADMERelativeLinksExist(t *testing.T) {
	for _, path := range []string{"README.md", "README.ja.md"} {
		for _, link := range readREADME(t, path).links {
			target, err := url.Parse(link.target)
			if err != nil {
				t.Errorf("%s:%d: invalid link %q: %v", path, link.line, link.target, err)
				continue
			}
			if target.IsAbs() || target.Host != "" || target.Path == "" || strings.HasPrefix(target.Path, "/") {
				continue
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(path), filepath.FromSlash(target.Path))); err != nil {
				t.Errorf("%s:%d: relative link %q: %v", path, link.line, link.target, err)
			}
		}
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
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		profile := profiles[name]
		driver := agentcli.Lookup(agentkind.FromProfile(profile.Kind))
		for _, problem := range driver.ProfileSettingsProblems(profile.ModelSettings, profile.Args, profile.Env) {
			t.Errorf("%s: profiles.%s.%s: %s", label, name, problem.Field, i18n.Tf(problem.Key, problem.Args...))
		}
		if driver.ReadProfileSettings(profile.ModelSettings, profile.Args, profile.Env).HasOptions {
			t.Errorf("%s: profiles.%s: use the dedicated model, effort or fast key for settings in args or env", label, name)
		}
		for _, arg := range profile.Args {
			if flag, _, _ := strings.Cut(arg, "="); flag == "--fast" {
				t.Errorf("%s: profiles.%s: use the fast key instead of --fast", label, name)
			}
		}
	}
}
