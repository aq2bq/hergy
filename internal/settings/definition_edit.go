package settings

import "strings"

// DefinitionEditKind identifies the operation in a DefinitionEdit.
type DefinitionEditKind int

const (
	// OpSetDescription writes team.yaml's description.
	OpSetDescription DefinitionEditKind = iota
	// OpSetMemberRole changes one member's role.
	OpSetMemberRole
	// OpSetMemberProfile changes one member's profile.
	OpSetMemberProfile
	// OpAddEdge appends one turns: line.
	OpAddEdge
	// OpRemoveEdge removes one turns: line.
	OpRemoveEdge
	// OpAddWorker appends one workers: entry.
	OpAddWorker
	// OpRemoveWorker removes one workers: entry.
	OpRemoveWorker
	// OpSetWorkerProfile changes one worker's profile.
	OpSetWorkerProfile
	// OpSetWorkerPurpose changes one worker's purpose.
	OpSetWorkerPurpose
	// OpAddMember appends one members: entry.
	OpAddMember
	// OpRemoveMember removes one member, with its edges and workers.
	OpRemoveMember
	// OpRenameMember changes one member's name, and every edge and worker that
	// names it.
	OpRenameMember
	// OpMoveWorker moves one worker to another member, keeping its place in the
	// workers: list.
	OpMoveWorker
)

// DefinitionEdit is one edit to team.yaml: one place, one change. Build it with the
// constructors below, which name the fields each kind reads.
//
// An edit that names a member, an edge or a worker the file does not hold is an
// error rather than a silent no-op, so a screen that acts on a stale row is
// told rather than writing nothing (I12).
type DefinitionEdit struct {
	Kind        DefinitionEditKind
	Description string // OpSetDescription
	Member      string // OpSetMemberRole, OpSetMemberProfile
	Role        string // OpSetMemberRole
	Profile     string // OpSetMemberProfile, OpAddWorker, OpSetWorkerProfile
	Edge        Edge   // OpAddEdge, OpRemoveEdge
	From        string // OpAddWorker, OpRemoveWorker, OpSetWorkerProfile, OpSetWorkerPurpose
	Purpose     string // OpAddWorker, OpRemoveWorker, OpSetWorkerProfile, OpSetWorkerPurpose (the worker's identity)
	// NewPurpose is the purpose an OpSetWorkerPurpose writes in place of the
	// worker's own.
	NewPurpose string // OpSetWorkerPurpose
	// NewMember is the name an OpRenameMember writes in place of the member's
	// old name.
	NewMember string // OpRenameMember
	// To is the member an OpMoveWorker moves the worker to.
	To string // OpMoveWorker
}

// Description is the op that writes team.yaml's description.
func Description(text string) DefinitionEdit {
	return DefinitionEdit{Kind: OpSetDescription, Description: text}
}

// MemberRole is the op that changes one member's role.
func MemberRole(member, role string) DefinitionEdit {
	return DefinitionEdit{Kind: OpSetMemberRole, Member: member, Role: role}
}

// MemberProfile is the op that changes one member's profile.
func MemberProfile(member, profile string) DefinitionEdit {
	return DefinitionEdit{Kind: OpSetMemberProfile, Member: member, Profile: profile}
}

// AddEdge is the op that appends one turns: line.
func AddEdge(from, to NodeID) DefinitionEdit {
	return DefinitionEdit{Kind: OpAddEdge, Edge: Edge{From: from, To: to}}
}

// RemoveEdge is the op that removes one turns: line.
func RemoveEdge(from, to NodeID) DefinitionEdit {
	return DefinitionEdit{Kind: OpRemoveEdge, Edge: Edge{From: from, To: to}}
}

// AddWorker is the op that appends one workers: entry.
func AddWorker(from, purpose, profile string) DefinitionEdit {
	return DefinitionEdit{Kind: OpAddWorker, From: from, Purpose: purpose, Profile: profile}
}

// RemoveWorker is the op that removes one workers: entry.
func RemoveWorker(from, purpose string) DefinitionEdit {
	return DefinitionEdit{Kind: OpRemoveWorker, From: from, Purpose: purpose}
}

// WorkerProfile is the op that changes one worker's profile.
func WorkerProfile(from, purpose, profile string) DefinitionEdit {
	return DefinitionEdit{Kind: OpSetWorkerProfile, From: from, Purpose: purpose, Profile: profile}
}

// WorkerPurpose is the op that changes one worker's purpose.
func WorkerPurpose(from, old, next string) DefinitionEdit {
	return DefinitionEdit{Kind: OpSetWorkerPurpose, From: from, Purpose: old, NewPurpose: next}
}

// AddMember is the op that appends one member. The three fields are required;
// the name is the short name, and the agent name (<team>-<name>) is checked
// where the file is written, from the team.yaml's own directory. A role that no
// role document holds is allowed: the team definition's check reports it
// (d-a575).
func AddMember(name, role, profile string) DefinitionEdit {
	return DefinitionEdit{Kind: OpAddMember, Member: strings.TrimSpace(name), Role: strings.TrimSpace(role), Profile: strings.TrimSpace(profile)}
}

// RemoveMember is the op that removes one member, its edges in both directions
// and the workers it hires.
func RemoveMember(name string) DefinitionEdit {
	return DefinitionEdit{Kind: OpRemoveMember, Member: strings.TrimSpace(name)}
}

// RenameMember is the op that changes one member's name. Every edge and every
// worker that names the old name is rewritten.
func RenameMember(old, next string) DefinitionEdit {
	return DefinitionEdit{Kind: OpRenameMember, Member: strings.TrimSpace(old), NewMember: strings.TrimSpace(next)}
}

// MoveWorker is the op that moves one worker to another member. The worker keeps
// its place in the workers: list; it is not removed and added.
func MoveWorker(from, purpose, to string) DefinitionEdit {
	return DefinitionEdit{Kind: OpMoveWorker, From: strings.TrimSpace(from), Purpose: strings.TrimSpace(purpose), To: strings.TrimSpace(to)}
}
