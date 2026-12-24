package ops

import (
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/ops/internal/deliver"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

// ReadNote records whether a read is available; a missing read is not empty state.
type ReadNote struct {
	OK   bool
	Text string
}

// ApplyList is the operation's read model, projected into DTOs by adapters.
type ApplyList struct {
	Rex   ReadNote
	Count int
	Teams []ApplyTeam
}

// ApplyTeam is one running team's changes and team-wide notes.
type ApplyTeam struct {
	Team, Definition   string
	Project            domainplace.Project
	ProjectName, Error string
	Notes              []string
	Members            []ApplyMember
}

// ApplyMember is one changed member and the selected operation.
type ApplyMember struct {
	Name, Short, Role, State string
	How                      staffing.Action
	Changes                  []Change
	CanApply                 bool
	WhyNot                   string
	Rule                     words.RuleID
	ConversationLost         bool
}

// Change is one difference in the prompt a member would read.
type Change deliver.Change

func readChanges(raw []deliver.Change) []Change {
	if raw == nil {
		return nil
	}
	out := make([]Change, len(raw))
	for i, c := range raw {
		c.Handed = ""
		out[i] = Change(c)
	}
	return out
}
