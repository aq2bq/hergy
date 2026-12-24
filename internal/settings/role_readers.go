package settings

// RoleReader identifies a member that names a role in a definition.
type RoleReader struct {
	Team   string
	Group  string
	Member string
	Index  int
}

// RoleUse is one observed role assignment.
type RoleUse struct {
	Role   string
	Reader RoleReader
}

// RoleReadership lists the readers by scope and role. The global role list
// shows named assignments in every project; a project list shows its own.
func RoleReadership(uses []RoleUse, grouped bool) map[string]map[string][]RoleReader {
	index := make(map[string]map[string][]RoleReader)
	add := func(group string, use RoleUse) {
		if index[group] == nil {
			index[group] = make(map[string][]RoleReader)
		}
		index[group][use.Role] = append(index[group][use.Role], use.Reader)
	}
	for _, use := range uses {
		if !grouped {
			add("", use)
			continue
		}
		add("global", use)
		if use.Reader.Group != "global" {
			add(use.Reader.Group, use)
		}
	}
	return index
}
