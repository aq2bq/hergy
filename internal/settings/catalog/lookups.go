package catalog

import (
	"github.com/aq2bq/hergy/internal/settings/templatefile"
)

// MemberRef is one member of one team template (定義 × メンバー), as a reverse
// lookup names it (C8): which template, which member, and, for a worker, which
// purpose. A member's own name is the short name team.yaml writes; a worker is
// named by the member that hires it and the purpose it is hired for.
type MemberRef struct {
	Template string
	Member   string
	Purpose  string // a worker's purpose; "" when the ref is a member
}

// Readers is the members of every readable team template that read one rule
// document (C8): a role document or a team template's own agreement. The document is told
// by its path, the way a screen holds it. A template that does not read is
// left out: what cannot be read has no members to name.
//
// A member reads its own role document, so the path is matched against the
// document its role resolves to (K1); every member of a template reads the
// template's own agreement.
func (c *Catalog) Readers(path string) []MemberRef {
	var out []MemberRef
	for _, def := range c.readable() {
		// A template's members share roles, so a role's document is looked up
		// once for each role, not once for each member.
		roles := map[string]string{}
		for _, member := range def.Graph.Members {
			doc, asked := roles[member.Role]
			if !asked {
				if found, ok := c.Role(member.Role); ok {
					doc = found.Path
				}
				roles[member.Role] = doc
			}
			switch {
			case def.HasAgreement && def.Agreement.Path == path:
				out = append(out, MemberRef{Template: def.Name.String(), Member: member.Name.String()})
			case doc != "" && doc == path:
				out = append(out, MemberRef{Template: def.Name.String(), Member: member.Name.String()})
			}
		}
	}
	return out
}

// RoleUsers is the members that play one role, across every readable team template
// template (C8). A role document belongs to a layer, not to a team template (K5), so a
// role is played in more than one template; the refs say where.
func (c *Catalog) RoleUsers(role string) []MemberRef {
	var out []MemberRef
	for _, def := range c.readable() {
		for _, member := range def.Graph.Members {
			if member.Role == role {
				out = append(out, MemberRef{Template: def.Name.String(), Member: member.Name.String()})
			}
		}
	}
	return out
}

// ProfileUsers is who runs one profile (C8): the members that name it, and the
// workers that run it, told apart because a member is started with it and a
// worker is hired with it (I7, I12c). The worker refs name the member that hires
// the worker and the purpose.
func (c *Catalog) ProfileUsers(name string) (members, workers []MemberRef) {
	for _, def := range c.readable() {
		for _, member := range def.Graph.Members {
			if member.Profile == name {
				members = append(members, MemberRef{Template: def.Name.String(), Member: member.Name.String()})
			}
		}
		for _, worker := range def.Graph.Workers {
			if worker.Profile == name {
				workers = append(workers, MemberRef{Template: def.Name.String(), Member: worker.From, Purpose: worker.Purpose.String()})
			}
		}
	}
	return members, workers
}

// readable is every team template a name resolves to that reads, in the order
// the list holds them (by name). A template that does not read is left out: a
// reverse lookup names members of team templates hergy can read.
func (c *Catalog) readable() []*templatefile.File {
	names := c.candidateNames()
	out := make([]*templatefile.File, 0, len(names))
	for _, name := range names {
		def, err := c.Read(name)
		if err != nil {
			continue
		}
		out = append(out, def)
	}
	return out
}
