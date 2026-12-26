package settings

import "strings"

// TemplateEdit is one edit to team.yaml. Its type determines the fields the
// edit uses. An edit naming a member, edge, or worker that the file does not
// hold returns an error so a stale row cannot silently do nothing (I12).
//
//sumtype:decl
type TemplateEdit interface{ templateEdit() }

// DescriptionEdit changes the template description.
type DescriptionEdit struct{ Text string }

func (DescriptionEdit) templateEdit() {}

// MemberRoleEdit changes one member's role.
type MemberRoleEdit struct{ Member, Role string }

func (MemberRoleEdit) templateEdit() {}

// MemberProfileEdit changes one member's profile.
type MemberProfileEdit struct{ Member, Profile string }

func (MemberProfileEdit) templateEdit() {}

// AddEdgeEdit appends an edge to turns.
type AddEdgeEdit struct{ From, To NodeID }

func (AddEdgeEdit) templateEdit() {}

// RemoveEdgeEdit removes an edge from turns.
type RemoveEdgeEdit struct{ From, To NodeID }

func (RemoveEdgeEdit) templateEdit() {}

// AddWorkerEdit appends a worker to a member.
type AddWorkerEdit struct{ From, Purpose, Profile string }

func (AddWorkerEdit) templateEdit() {}

// RemoveWorkerEdit removes a worker by its hiring member and purpose.
type RemoveWorkerEdit struct{ From, Purpose string }

func (RemoveWorkerEdit) templateEdit() {}

// WorkerProfileEdit changes a worker's profile.
type WorkerProfileEdit struct{ From, Purpose, Profile string }

func (WorkerProfileEdit) templateEdit() {}

// WorkerPurposeEdit changes the purpose that identifies a worker.
type WorkerPurposeEdit struct{ From, Purpose, NewPurpose string }

func (WorkerPurposeEdit) templateEdit() {}

// AddMemberEdit appends a member.
type AddMemberEdit struct{ Member, Role, Profile string }

func (AddMemberEdit) templateEdit() {}

// AddMember trims a new member's fields. The writer validates the resulting
// agent name relative to the template. The template check reports missing roles.
func AddMember(name, role, profile string) TemplateEdit {
	return AddMemberEdit{Member: strings.TrimSpace(name), Role: strings.TrimSpace(role), Profile: strings.TrimSpace(profile)}
}

// RemoveMemberEdit removes a member, its edges, and the workers it hires.
type RemoveMemberEdit struct{ Member string }

func (RemoveMemberEdit) templateEdit() {}

// RemoveMember builds an edit for the trimmed member name.
func RemoveMember(name string) TemplateEdit {
	return RemoveMemberEdit{Member: strings.TrimSpace(name)}
}

// RenameMemberEdit renames a member and updates its edges and workers.
type RenameMemberEdit struct{ Member, NewMember string }

func (RenameMemberEdit) templateEdit() {}

// RenameMember builds an edit with the trimmed old and new names.
func RenameMember(old, next string) TemplateEdit {
	return RenameMemberEdit{Member: strings.TrimSpace(old), NewMember: strings.TrimSpace(next)}
}

// MoveWorkerEdit moves a worker to another member without reordering the list.
type MoveWorkerEdit struct{ From, Purpose, To string }

func (MoveWorkerEdit) templateEdit() {}

// MoveWorker builds an edit with trimmed names and purpose.
func MoveWorker(from, purpose, to string) TemplateEdit {
	return MoveWorkerEdit{From: strings.TrimSpace(from), Purpose: strings.TrimSpace(purpose), To: strings.TrimSpace(to)}
}

// TemplateReferenceEdit identifies a role or profile reference discovered
// before the new resource name is known.
type TemplateReferenceEdit interface {
	TemplateEdit
	WithResourceName(name string) TemplateEdit
}

// WithResourceName sets the replacement role for this reference.
func (e MemberRoleEdit) WithResourceName(name string) TemplateEdit {
	e.Role = name
	return e
}

// WithResourceName sets the replacement profile for this reference.
func (e MemberProfileEdit) WithResourceName(name string) TemplateEdit {
	e.Profile = name
	return e
}

// WithResourceName sets the replacement worker profile for this reference.
func (e WorkerProfileEdit) WithResourceName(name string) TemplateEdit {
	e.Profile = name
	return e
}
