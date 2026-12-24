package display

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

// DeliveryChange carries a Staffing change in the reader's language, with
// handed text when it will be used in a bootstrap preamble.
type DeliveryChange struct {
	Kind     staffing.ChangeKind
	Document string
	Turn     string
	Worker   string
	Text     string
	Diff     string
	Handed   i18n.AgentText
}

// RenderDeliveryChanges localizes the comparison for an Apply row or a resend.
func RenderDeliveryChanges(changes []staffing.DeliveryChange, handed bool) []DeliveryChange {
	if changes == nil {
		return nil
	}
	out := make([]DeliveryChange, len(changes))
	for i, change := range changes {
		key, args := deliveryMessage(change)
		out[i] = DeliveryChange{Kind: change.Kind, Document: change.Document, Turn: change.Turn,
			Worker: change.Worker, Diff: change.Diff}
		if len(args) == 0 {
			out[i].Text = i18n.T(key)
			if handed {
				out[i].Handed = i18n.Handed(key)
			}
			continue
		}
		out[i].Text = i18n.Tf(key, args...)
		if handed {
			out[i].Handed = i18n.Handedf(key, args...)
		}
	}
	return out
}

func deliveryMessage(change staffing.DeliveryChange) (string, []any) {
	switch change.Detail {
	case staffing.MissingPrompt:
		return "delivery.no_record", nil
	case staffing.PromptTextChanged:
		return "delivery.prompt_changed", nil
	case staffing.PromptRosterChanged:
		return "delivery.roster_changed", nil
	case staffing.PromptTemplateChanged:
		return "delivery.template_changed", nil
	case staffing.TurnAdded:
		return "delivery.turn_added", []any{change.Turn}
	case staffing.TurnRemoved:
		return "delivery.turn_removed", []any{change.Turn}
	case staffing.WorkerProfileReplaced:
		return "delivery.worker_profile_changed", []any{change.Worker}
	case staffing.WorkerAdded:
		return "delivery.worker_added", []any{change.Worker}
	case staffing.WorkerRemoved:
		return "delivery.worker_removed", []any{change.Worker}
	case staffing.RuleTextChanged:
		return "delivery.document_changed", []any{change.DocumentName}
	case staffing.RuleTextUnreadable:
		return "delivery.document_unreadable", []any{change.DocumentName}
	case staffing.StartCommandChanged:
		return "apply.start_changed", nil
	case staffing.PaneEnvironmentChanged:
		return "apply.env_changed", nil
	default:
		return "", nil
	}
}

// ApplyWorkerNote describes the launch-scoped effect of a worker profile change.
func ApplyWorkerNote(purpose string) string { return i18n.Tf("apply.note_worker", purpose) }

// ApplyLegacyNote explains why a launch can only compare known fingerprints.
func ApplyLegacyNote() string { return i18n.T("apply.note_old_record") }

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
func ApplyChanges(changes []DeliveryChange) []ApplyChange {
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
