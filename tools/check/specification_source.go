package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type stateSource struct {
	path, group, marker, priority string
}

var stateSources = []stateSource{
	{path: "internal/staffing/plan.go", group: "Action"},
	{path: "internal/staffing/plan.go", group: "ApplyBlock"},
	{path: "internal/staffing/plan.go", group: "MemberReadiness"},
	{path: "internal/staffing/relations.go", group: "RelationKind"},
	{path: "internal/staffing/relations.go", group: "LinkReason"},
	{path: "internal/recovery/phase.go", group: "PhaseState", marker: "phaseState"},
	{path: "internal/turntaking/activity.go", group: "InstanceActivity", priority: "JudgeActivity"},
	{path: "internal/turntaking/status.go", group: "StatusMark"},
}

type specificationNote struct {
	path, function, heading string
}

var specificationNotes = []specificationNote{
	{path: "internal/settings/graph.go", function: "Check", heading: "Turn graph"},
	{path: "internal/settings/profile.go", function: "ProfileProblems", heading: "Profiles"},
	{path: "internal/settings/profileyaml/profile.go", function: "ParseProfiles"},
	{path: "internal/agentcli/profile_settings.go", function: "ProfileSettingsProblems"},
	{path: "internal/agentcli/opencode_profile.go", function: "checkOpenCodeProfile"},
	{path: "internal/agentcli/claude_profile.go", function: "checkClaudeProfile"},
}

func specificationSourcePath(path string) bool {
	if strings.HasPrefix(path, "internal/archspec/") || strings.HasPrefix(path, "internal/agentcli/") {
		return true
	}
	for _, source := range stateSources {
		if strings.HasSuffix(path, ".go") && filepath.Dir(path) == filepath.Dir(source.path) {
			return true
		}
	}
	for _, note := range specificationNotes {
		if path == note.path {
			return true
		}
	}
	return false
}

type stateValue struct {
	name, meaning string
}

func parseSpecSource(root, path string) (*ast.File, error) {
	return parser.ParseFile(token.NewFileSet(), filepath.Join(root, path), nil, parser.ParseComments|parser.SkipObjectResolution)
}

func functionIn(decls []ast.Decl, name string) *ast.FuncDecl {
	for _, decl := range decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}
	return nil
}

func stateDeclarations(root string, source stateSource) ([]ast.Decl, error) {
	dir := filepath.Dir(source.path)
	files, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return nil, err
	}
	var decls []ast.Decl
	for _, entry := range files {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parseSpecSource(root, filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		decls = append(decls, file.Decls...)
	}
	return decls, nil
}

func readStateValues(decls []ast.Decl, source stateSource) ([]stateValue, error) {
	values := enumValues(decls, source.group)
	if source.marker != "" {
		values = phaseValues(decls, source.marker)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("%s has no %s states", source.path, source.group)
	}
	if source.priority != "" {
		ordered := activityPriority(functionIn(decls, source.priority), values)
		if len(ordered) != len(values) {
			return nil, fmt.Errorf("%s does not give the priority of every %s state", source.priority, source.group)
		}
		values = ordered
	}
	return values, nil
}

type stateConstant struct {
	name, meaning string
	explicitType  ast.Expr
	expression    ast.Expr
}

func enumValues(decls []ast.Decl, group string) []stateValue {
	constants := stateConstants(decls)
	byName := map[string]stateConstant{}
	for _, constant := range constants {
		byName[constant.name] = constant
	}
	var values []stateValue
	for _, constant := range constants {
		if constantType(constant, byName) == group {
			values = append(values, stateValue{constant.name, constant.meaning})
		}
	}
	return values
}

func stateConstants(decls []ast.Decl) []stateConstant {
	var constants []stateConstant
	for _, decl := range decls {
		block, ok := decl.(*ast.GenDecl)
		if !ok || block.Tok != token.CONST {
			continue
		}
		var typ ast.Expr
		var expressions []ast.Expr
		for _, spec := range block.Specs {
			value := spec.(*ast.ValueSpec)
			if len(value.Values) > 0 || value.Type != nil {
				typ, expressions = value.Type, value.Values
			}
			for i, name := range value.Names {
				constant := stateConstant{name: name.Name, explicitType: typ}
				constant.meaning = strings.TrimSpace(value.Doc.Text() + value.Comment.Text())
				if i < len(expressions) {
					constant.expression = expressions[i]
					if literal, ok := constant.expression.(*ast.BasicLit); ok && literal.Kind == token.STRING && constant.meaning == "" {
						constant.meaning, _ = strconv.Unquote(literal.Value)
					}
				}
				constants = append(constants, constant)
			}
		}
	}
	return constants
}

func constantType(constant stateConstant, byName map[string]stateConstant) string {
	seen := map[string]bool{}
	var exprType func(ast.Expr) string
	exprType = func(expr ast.Expr) string {
		switch node := expr.(type) {
		case *ast.Ident:
			ref, ok := byName[node.Name]
			if !ok || seen[node.Name] {
				return ""
			}
			seen[node.Name] = true
			if ref.explicitType != nil {
				return identName(ref.explicitType)
			}
			return exprType(ref.expression)
		case *ast.CallExpr:
			return identName(node.Fun)
		case *ast.ParenExpr:
			return exprType(node.X)
		case *ast.UnaryExpr:
			return exprType(node.X)
		case *ast.BinaryExpr:
			if name := exprType(node.X); name != "" {
				return name
			}
			if node.Op != token.SHL && node.Op != token.SHR {
				return exprType(node.Y)
			}
		}
		return ""
	}
	if constant.explicitType != nil {
		return identName(constant.explicitType)
	}
	return exprType(constant.expression)
}

func identName(expr ast.Expr) string {
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return ""
}

func phaseValues(decls []ast.Decl, marker string) []stateValue {
	meanings := map[string]string{}
	var receivers []string
	for _, decl := range decls {
		switch node := decl.(type) {
		case *ast.GenDecl:
			if node.Tok == token.TYPE {
				for _, item := range node.Specs {
					spec := item.(*ast.TypeSpec)
					meanings[spec.Name.Name] = strings.TrimSpace(spec.Doc.Text() + node.Doc.Text())
				}
			}
		case *ast.FuncDecl:
			if node.Name.Name == marker && node.Recv != nil {
				receiver := node.Recv.List[0].Type
				if pointer, ok := receiver.(*ast.StarExpr); ok {
					receiver = pointer.X
				}
				receivers = append(receivers, identName(receiver))
			}
		}
	}
	var values []stateValue
	for _, name := range receivers {
		values = append(values, stateValue{name, meanings[name]})
	}
	return values
}

// activityPriority follows the decision cases, since constant values carry no priority.
func activityPriority(judge *ast.FuncDecl, values []stateValue) []stateValue {
	if judge == nil {
		return nil
	}
	byName := map[string]stateValue{}
	for _, value := range values {
		byName[value.name] = value
	}
	var ordered []stateValue
	ast.Inspect(judge.Body, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok {
			if value, found := byName[ident.Name]; found {
				ordered = append(ordered, value)
				delete(byName, ident.Name)
			}
		}
		return true
	})
	return ordered
}

func literalFields(expr ast.Expr) map[string]ast.Expr {
	fields := map[string]ast.Expr{}
	if lit, ok := expr.(*ast.CompositeLit); ok {
		for _, entry := range lit.Elts {
			if keyed, ok := entry.(*ast.KeyValueExpr); ok {
				fields[identName(keyed.Key)] = keyed.Value
			}
		}
	}
	return fields
}

func relationLimits(decls []ast.Decl, values []stateValue) ([]stateValue, error) {
	var rules *ast.CompositeLit
	for _, decl := range decls {
		if block, ok := decl.(*ast.GenDecl); ok && block.Tok == token.VAR {
			for _, spec := range block.Specs {
				value := spec.(*ast.ValueSpec)
				if len(value.Names) == 1 && value.Names[0].Name == "relationRules" && len(value.Values) == 1 {
					rules, _ = value.Values[0].(*ast.CompositeLit)
				}
			}
		}
	}
	if rules == nil {
		return nil, fmt.Errorf("relationRules has no rules")
	}
	byName := literalFields(rules)
	if len(byName) != len(values) {
		return nil, fmt.Errorf("relationRules and RelationKind must cover the same relations")
	}
	out := slices.Clone(values)
	for i, value := range out {
		meaning, err := relationDescription(byName[value.name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", value.name, err)
		}
		out[i].meaning = meaning
	}
	return out, nil
}

func relationDescription(rule ast.Expr) (string, error) {
	fields := literalFields(rule)
	ends, ok := fields["ends"].(*ast.CompositeLit)
	if !ok || len(ends.Elts) != 2 {
		return "", fmt.Errorf("relation rule must describe two ends")
	}
	directions := "Symmetric."
	if identName(fields["directed"]) == "true" {
		directions = "Directed and acyclic."
	}
	limits := make([]string, 0, len(ends.Elts))
	for _, expr := range ends.Elts {
		end := literalFields(expr)
		roleText, ok := end["role"].(*ast.BasicLit)
		if !ok {
			return "", fmt.Errorf("relation end has no role")
		}
		role, err := strconv.Unquote(roleText.Value)
		if err != nil {
			return "", err
		}
		limit := "unlimited"
		if end["limit"] != nil {
			count, ok := end["limit"].(*ast.BasicLit)
			if !ok || count.Kind != token.INT {
				return "", fmt.Errorf("relation end %s has no integer limit", role)
			}
			amount, err := strconv.ParseInt(count.Value, 0, 64)
			if err != nil {
				return "", err
			}
			if amount > 0 {
				limit = "at most " + strconv.FormatInt(amount, 10)
			}
		}
		limits = append(limits, role+": "+limit)
	}
	if limits[0] == limits[1] {
		limits = limits[:1]
	}
	return directions + " " + strings.Join(limits, ", ") + ".", nil
}
