package web

import (
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
)

type editorChoice struct {
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	Group string `json:"group"`
}

// projectEditorChoices projects the layer resolution into each editor group.
func projectEditorChoices(groups []HQGroup, roles bool) {
	names := make([][]string, len(groups))
	readable := make([][]string, len(groups))
	items := make([]map[string]editorChoice, len(groups))
	for i, group := range groups {
		key := "global"
		if group.Project != nil {
			key = group.Project.Path.String()
		}
		items[i] = make(map[string]editorChoice)
		for _, item := range group.List.Items {
			if item.Name == "" {
				continue
			}
			if _, exists := items[i][item.Name]; exists {
				continue
			}
			choice := editorChoice{Name: item.Name, Group: key}
			place := item.Places[item.Effective]
			switch doc := place.Doc.(type) {
			case r2Doc:
				choice.Title = doc.Title
			case *r2Doc:
				if doc != nil {
					choice.Title = doc.Title
				}
			}
			items[i][item.Name] = choice
			names[i] = append(names[i], item.Name)
			if summary, role := item.Summary.(apiRoleSummary); roles && role && !summary.NoDoc && summary.Markdown == "" &&
				place.Doc != nil && place.Problem == "" && catalog.RoleNameProblem(item.Name) == nil {
				readable[i] = append(readable[i], item.Name)
			}
		}
	}
	global := len(groups) - 1
	for i := range groups {
		// A global draft still offers the names from all listed projects in
		// their displayed order. A project draft offers its own and global.
		order := []int{i, global}
		if i == global {
			order = make([]int, len(groups))
			for j := range groups {
				order[j] = j
			}
		}
		choices := resolveEditorChoiceOrder(order, names, items)
		groups[i].EditorChoices = &choices
		if roles {
			assignable := resolveEditorChoiceOrder(order, readable, items)
			groups[i].AssignableRoles = &assignable
		}
	}
}

func resolveEditorChoiceOrder(order []int, names [][]string, items []map[string]editorChoice) []editorChoice {
	layers := make([][]string, 0, len(order))
	for _, j := range order {
		layers = append(layers, names[j])
	}
	effective := settings.ResolveNames(layers...)
	choices := make([]editorChoice, 0, len(effective))
	for _, pick := range effective {
		choices = append(choices, items[order[pick.Layer]][pick.Name])
	}
	return choices
}

func teamRoleUses(list apiList, group string) []settings.RoleUse {
	var uses []settings.RoleUse
	for _, item := range list.Items {
		summary, ok := item.Summary.(apiTemplateSummary)
		if !ok {
			continue
		}
		first := make(map[string]int)
		for index, member := range summary.Members {
			if _, exists := first[member.Name]; !exists {
				first[member.Name] = index
			}
			uses = append(uses, settings.RoleUse{Role: member.Role, Reader: settings.RoleReader{
				Team: item.Name, Group: group, Member: member.Name, Index: first[member.Name],
			}})
		}
	}
	return uses
}

type apiRoleReader struct {
	Team   string `json:"team"`
	Group  string `json:"group"`
	Member string `json:"member"`
	Index  int    `json:"index"`
}

type roleReadership map[string]map[string][]apiRoleReader

func projectRoleReadership(uses []settings.RoleUse, grouped bool) roleReadership {
	resolved := settings.RoleReadership(uses, grouped)
	out := make(roleReadership, len(resolved))
	for scope, roles := range resolved {
		out[scope] = make(map[string][]apiRoleReader, len(roles))
		for role, readers := range roles {
			for _, reader := range readers {
				out[scope][role] = append(out[scope][role], apiRoleReader(reader))
			}
		}
	}
	return out
}
