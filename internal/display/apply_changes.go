package display

import (
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/promptdiff"
	"github.com/aq2bq/hergy/internal/words"
)

// ApplyChange is a changed item as the CLI and Web Apply responses write it.
type ApplyChange struct {
	Kind     string `json:"kind"`
	Document string `json:"document,omitempty"`
	Turn     string `json:"turn,omitempty"`
	Worker   string `json:"worker,omitempty"`
	Text     string `json:"text"`
	Diff     string `json:"diff,omitempty"`
}

// ApplyChanges projects the prompt comparison to the shared Apply response.
func ApplyChanges(changes []promptdiff.Change) []ApplyChange {
	if changes == nil {
		return nil
	}
	out := make([]ApplyChange, len(changes))
	for i, change := range changes {
		out[i] = ApplyChange{
			Kind: applyChangeCode(change.Kind), Document: change.Document,
			Turn: change.Turn, Worker: change.Worker, Text: change.Text, Diff: change.Diff,
		}
	}
	return out
}

func applyChangeCode(kind staffing.ChangeKind) string {
	switch kind {
	case staffing.NoChange:
		return ""
	case staffing.NoPromptReceipt:
		return "no_record"
	case staffing.PromptChanged:
		return "prompt"
	case staffing.RosterChanged:
		return "roster"
	case staffing.TemplateChanged:
		return "template"
	case staffing.TurnChanged:
		return "turn"
	case staffing.WorkerChanged:
		return "worker"
	case staffing.WorkerProfileChanged:
		return "worker_profile"
	case staffing.DocumentChanged:
		return "document"
	case staffing.StartChanged:
		return "start"
	case staffing.EnvironmentChanged:
		return "env"
	default:
		return ""
	}
}

// ApplyBlockRule projects Staffing's decision to the existing Apply message.
func ApplyBlockRule(block staffing.ApplyBlock) words.RuleID {
	switch block {
	case staffing.ApplyEnvironmentChanged:
		return "apply.env-changed"
	case staffing.ApplyMemberRemoved:
		return "apply.removed"
	default:
		return "apply.state"
	}
}
