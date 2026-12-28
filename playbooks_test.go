package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.yaml.in/yaml/v3"
)

func TestPlaybooksHaveValidStructure(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "playbooks")
	if err := checkRepositoryPath(root, dir); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no playbooks/*/SKILL.md files")
	}
	for _, path := range files {
		name := filepath.Base(filepath.Dir(path))
		t.Run(name, func(t *testing.T) {
			if err := checkPlaybook(root, path); err != nil {
				t.Error(err)
			}
		})
	}
}

func checkPlaybook(root, path string) error {
	if err := checkRepositoryPath(root, path); err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	if lines[0] != "---" {
		return fmt.Errorf("missing YAML frontmatter at the start of SKILL.md")
	}
	end := slices.Index(lines[1:], "---") + 1
	if end == 0 {
		return fmt.Errorf("YAML frontmatter has no closing delimiter")
	}
	var front struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:end], "\n")), &front); err != nil {
		return fmt.Errorf("invalid YAML frontmatter: %w", err)
	}
	if name := filepath.Base(filepath.Dir(path)); front.Name != name {
		return fmt.Errorf("frontmatter name %q does not match directory %q", front.Name, name)
	}
	if strings.TrimSpace(front.Description) == "" {
		return fmt.Errorf("frontmatter description is empty")
	}

	body := []byte(strings.Join(lines[end+1:], "\n"))
	document := goldmark.DefaultParser().Parse(text.NewReader(body))
	return ast.Walk(document, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var raw []byte
		switch node := node.(type) {
		case *ast.Link:
			raw = node.Destination
		case *ast.Image:
			raw = node.Destination
		case *ast.RawHTML, *ast.HTMLBlock:
			return ast.WalkStop, fmt.Errorf("raw HTML in playbook body. Use Markdown links and images or show examples as code")
		default:
			return ast.WalkContinue, nil
		}
		target, err := url.Parse(string(util.URLEscape(raw, true)))
		if err != nil {
			return ast.WalkStop, fmt.Errorf("invalid link %q: %w", raw, err)
		}
		if target.IsAbs() || target.Host != "" || target.Path == "" || strings.HasPrefix(target.EscapedPath(), "/") {
			return ast.WalkContinue, nil
		}
		// Preserve dot segments until EvalSymlinks follows the actual path.
		destination := filepath.Dir(path) + string(filepath.Separator) + filepath.FromSlash(target.Path)
		if err := checkRepositoryPath(root, destination); err != nil {
			return ast.WalkStop, fmt.Errorf("relative link %q: %w", raw, err)
		}
		return ast.WalkContinue, nil
	})
}

func checkRepositoryPath(root, path string) error {
	if rel, err := filepath.Rel(root, path); err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("path leaves the repository")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, resolved); err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("symlink resolves outside the repository")
	}
	return nil
}

func TestPlaybookStructureRejectsBrokenMetadataAndLinks(t *testing.T) {
	sandbox, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(sandbox, "repo")
	const front = "---\nname: example\ndescription: An example.\n---\n"
	skill := filepath.Join(root, "playbooks", "example", "SKILL.md")
	inside := filepath.Join(root, "docs", "target.md")
	outside := filepath.Join(sandbox, "outside", "target.md")
	writePlaybookFixture(t, inside, "# Inside")
	writePlaybookFixture(t, filepath.Join(root, "docs", "notes(v1).md"), "# Notes")
	writePlaybookFixture(t, outside, "# Outside")
	if err := os.Mkdir(filepath.Join(sandbox, "outside", "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, target := range map[string]string{
		filepath.Join(root, "docs", "inside-link.md"):  inside,
		filepath.Join(root, "docs", "outside-link.md"): outside,
		filepath.Join(root, "docs", "outside-dir"):     filepath.Join(sandbox, "outside", "child"),
	} {
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name, text, want string
	}{
		{"valid links", front + "[Document](../../docs/inside-link.md#inside)\n\n[Notes](../../docs/notes(v1).md)\n\n[ref]: ../../docs/target.md\n\nSee [ref].\n\n```md\n[Example](missing.md)\n```", ""},
		{"HTML example in code", front + "```html\n<img src=\"missing.md\">\n```", ""},
		{"missing frontmatter", "# Example", "missing YAML frontmatter"},
		{"mismatched name", strings.Replace(front, "name: example", "name: other", 1), `name "other" does not match directory "example"`},
		{"empty description", strings.Replace(front, "An example.", `"  "`, 1), "description is empty"},
		{"missing relative file", front + "[Missing](../../docs/missing.md)", `relative link "../../docs/missing.md"`},
		{"inline HTML link", front + `See <a href="../../../outside/target.md">Outside</a>.`, "raw HTML"},
		{"inline HTML image", front + `See <img src="../../docs/missing.md">.`, "raw HTML"},
		{"HTML block", front + "<div>\n<a href=\"../../../outside/target.md\">Outside</a>\n</div>\n", "raw HTML"},
		{"missing multiline link", front + "[Missing](\n../../docs/missing.md\n)", `relative link "../../docs/missing.md"`},
		{"missing reference link", front + "[Missing][guide]\n\n[guide]: ../../docs/missing.md", `relative link "../../docs/missing.md"`},
		{"outside relative file", front + "[Outside](../../../outside/target.md)", "path leaves the repository"},
		{"encoded outside relative file", front + "[Outside](..%2F..%2F..%2Foutside%2Ftarget.md)", "path leaves the repository"},
		{"outside symlink", front + "[Outside](../../docs/outside-link.md)", "symlink resolves outside the repository"},
		{"symlink then parent directory", front + "[Outside](../../docs/outside-dir/../target.md)", "symlink resolves outside the repository"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			writePlaybookFixture(t, skill, tc.text)
			err := checkPlaybook(root, skill)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func writePlaybookFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
