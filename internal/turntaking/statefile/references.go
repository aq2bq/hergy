package statefile

import (
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

// The checkpoint and queued tells share these persisted Staffing references.
type savedHireRef struct {
	Name string    `json:"Name"`
	At   time.Time `json:"At"`
}

type savedMemberRef struct {
	Launch staffing.LaunchRef `json:"Launch"`
	Name   string             `json:"Name"`
	Hire   savedHireRef       `json:"Hire"`
}

func saveMemberRef(ref staffing.MemberRef) savedMemberRef {
	return savedMemberRef{Launch: ref.Launch, Name: ref.Name, Hire: savedHireRef(ref.Hire)}
}

func (ref savedMemberRef) restore() staffing.MemberRef {
	return staffing.MemberRef{Launch: ref.Launch, Name: ref.Name, Hire: staffing.HireRef(ref.Hire)}
}

type savedAgentRef struct {
	Member savedMemberRef        `json:"Member"`
	ID     staffing.InvocationID `json:"ID"`
	Pane   staffing.PaneRef      `json:"Pane"`
}

func saveAgentRef(ref staffing.AgentRef) savedAgentRef {
	return savedAgentRef{Member: saveMemberRef(ref.Member), ID: ref.ID, Pane: ref.Pane}
}

func (ref savedAgentRef) restore() staffing.AgentRef {
	return staffing.AgentRef{Member: ref.Member.restore(), ID: ref.ID, Pane: ref.Pane}
}
