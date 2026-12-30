package app

import (
	"github.com/aq2bq/hergy/internal/display"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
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
	Rex       ReadNote
	Count     int
	Instances []ApplyInstance
}

// ApplyInstance is one running team instance's changes and team-wide notes.
type ApplyInstance struct {
	Instance, Template string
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
	ConversationPreserved    bool
}

// Change is one difference in the prompt a member would read.
type Change = display.DeliveryChange
