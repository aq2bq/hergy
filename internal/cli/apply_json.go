package cli

import (
	"github.com/aq2bq/hergy/internal/display"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
)

type jsonApplyList struct {
	Rex       jsonReadNote        `json:"rex"`
	Count     int                 `json:"count"`
	Instances []jsonApplyInstance `json:"teams"`
}

type jsonApplyInstance struct {
	Instance    string              `json:"team"`
	Template    string              `json:"definition"`
	Project     domainplace.Project `json:"project"`
	ProjectName string              `json:"project_name"`
	// Error is why the template cannot be built, in the words hergy status
	// uses. Such a team instance has no member to apply.
	Error   string            `json:"error,omitempty"`
	Notes   []string          `json:"notes"`
	Members []jsonApplyMember `json:"members"`
}

type jsonApplyMember struct {
	Name                  string                `json:"name"`
	Short                 string                `json:"short"`
	Role                  string                `json:"role"`
	State                 string                `json:"state"`
	How                   string                `json:"how"`
	Changes               []display.ApplyChange `json:"changes"`
	CanApply              bool                  `json:"can_apply"`
	WhyNot                string                `json:"why_not,omitempty"`
	ConversationLost      bool                  `json:"conversation_lost"`
	ConversationPreserved bool                  `json:"conversation_preserved,omitempty"`
}
type jsonReadNote struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}
