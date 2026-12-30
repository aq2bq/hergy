package display

import (
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

// DeliveryChange carries a Staffing change in the reader's language, with
// handed text when it will be used in a bootstrap preamble.
type DeliveryChange struct {
	Kind     string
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
		line, key, args := deliveryMessage(change)
		out[i] = line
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

func deliveryMessage(change staffing.DeliveryChange) (DeliveryChange, string, []any) {
	switch change := change.(type) {
	case staffing.MissingPrompt:
		return DeliveryChange{Kind: "no_record"}, "delivery.no_record", nil
	case staffing.PromptTextChanged:
		return DeliveryChange{Kind: "prompt"}, "delivery.prompt_changed", nil
	case staffing.PromptRosterChanged:
		return DeliveryChange{Kind: "roster"}, "delivery.roster_changed", nil
	case staffing.PromptTemplateChanged:
		return DeliveryChange{Kind: "template"}, "delivery.template_changed", nil
	case staffing.TurnAdded:
		return DeliveryChange{Kind: "turn", Turn: change.Turn}, "delivery.turn_added", []any{change.Turn}
	case staffing.TurnRemoved:
		return DeliveryChange{Kind: "turn", Turn: change.Turn}, "delivery.turn_removed", []any{change.Turn}
	case staffing.WorkerProfileReplaced:
		return DeliveryChange{Kind: "worker_profile", Worker: change.Worker}, "delivery.worker_profile_changed", []any{change.Worker}
	case staffing.WorkerAdded:
		return DeliveryChange{Kind: "worker", Worker: change.Worker}, "delivery.worker_added", []any{change.Worker}
	case staffing.WorkerRemoved:
		return DeliveryChange{Kind: "worker", Worker: change.Worker}, "delivery.worker_removed", []any{change.Worker}
	case staffing.RuleTextChanged:
		return DeliveryChange{Kind: "document", Document: change.Document, Diff: change.Diff}, "delivery.document_changed", []any{change.DocumentName}
	case staffing.RuleTextUnreadable:
		return DeliveryChange{Kind: "document", Document: change.Document}, "delivery.document_unreadable", []any{change.DocumentName}
	case staffing.StartCommandChanged:
		return DeliveryChange{Kind: "start"}, "apply.start_changed", nil
	case staffing.PaneEnvironmentChanged:
		return DeliveryChange{Kind: "env"}, "apply.env_changed", nil
	case nil:
		return DeliveryChange{}, "", nil
	}
	return DeliveryChange{}, "", nil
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
			Kind: change.Kind, Document: change.Document,
			Turn: change.Turn, Worker: change.Worker, Text: change.Text, Diff: change.Diff,
		}
	}
	return out
}

// ApplyBlockRule projects Staffing's decision to the existing Apply message.
func ApplyBlockRule(block staffing.ApplyBlock) words.RuleID {
	switch block {
	case staffing.ApplyEnvironmentChanged:
		return "apply.env-changed"
	case staffing.ApplyMemberRemoved:
		return "apply.removed"
	case staffing.ApplyConversationUnavailable:
		return "apply.conversation-unavailable"
	case staffing.ApplyInstructionsUnavailable:
		return "apply.instructions-unavailable"
	default:
		return "apply.state"
	}
}
