package staffing

import (
	"slices"

	"github.com/aq2bq/hergy/internal/domain/instructions"
)

// ApplySettings identifies a defined member and its current process fingerprints.
type ApplySettings struct {
	Name, Start, Env   string
	InstructionRefresh instructions.Refresh
}

// RebuiltPrompt is the current prompt and its source documents, rebuilt in the
// context of the member's last receipt.
type RebuiltPrompt struct {
	Member    MemberStart
	Documents []PromptDocument
}

// ApplyComparison holds the changes for one defined member before observation.
// Its zero value describes a member outside the current template.
type ApplyComparison struct {
	defined, oldRecord        bool
	promptChanged, start, env bool
	changes                   []DeliveryChange
	instructionRefresh        instructions.Refresh
}

// CompareApply compares a defined member with its last receipt. Rebuild is
// only called for a receipt and receives its executable and language. A nil
// prompt means the current settings could not supply a member; an error means
// its prompt could not be rebuilt.
func (l *Launch) CompareApply(current ApplySettings, rebuild func(executable, language string) (*RebuiltPrompt, error), readLegacy ReadLegacyRule) ApplyComparison {
	out := ApplyComparison{defined: true}
	receipt, ok := l.instructionReceipt(current.Name)
	if !ok {
		return out
	}
	out.oldRecord = !receipt.KnowsStart()
	if receipt.Input.Delivery.Value() != instructions.Message {
		out.instructionRefresh = current.InstructionRefresh
	}
	prompt, err := rebuild(receipt.Input.Executable, receipt.Input.Lang)
	switch {
	case err != nil:
		out.promptChanged = true
		out.changes = []DeliveryChange{PromptTextChanged{}}
	case prompt != nil && receipt.Input.Body != prompt.Member.Prompt:
		out.promptChanged = true
		out.changes = comparePrompt(l.Name(), receipt, prompt.Member, prompt.Documents, readLegacy)
	}
	out.start, out.env = receipt.ChangedStart(current.Start, current.Env)
	if out.start {
		out.changes = append(out.changes, StartCommandChanged{})
	}
	if out.env {
		out.changes = append(out.changes, PaneEnvironmentChanged{})
	}
	return out
}

// PlanApply combines a settings comparison with current terminal observations.
// An observed member outside the template is listed only if the launch
// recorded a receipt for it.
func (l *Launch) PlanApply(name string, current ApplyComparison, live bool, readiness MemberReadiness) Plan {
	s := applySituation{
		defined: current.defined, live: live, readiness: readiness, instructionRefresh: current.instructionRefresh,
	}
	if !current.defined && live {
		_, s.hasReceipt = l.applyReceipt(name)
	}
	if current.defined && live {
		s.promptChanged, s.startChanged, s.environmentChanged = current.promptChanged, current.start, current.env
	}
	plan := planApply(s)
	if current.defined && live {
		plan.changes, plan.oldRecord = current.changes, current.oldRecord
	}
	return plan
}

// CompareReceivedPrompt compares the prompt about to be sent with the last
// confirmed prompt. This comparison supplies the resend preamble.
func (l *Launch) CompareReceivedPrompt(current MemberStart, docs []PromptDocument, readLegacy ReadLegacyRule) []DeliveryChange {
	receipt, ok := l.applyReceipt(current.Name.String())
	if !ok {
		return nil
	}
	return comparePrompt(l.Name(), receipt, current, docs, readLegacy)
}

// instructionReceipt compares the text that was installed when the CLI
// started, even while confirmation of the startup chat is outstanding.
func (l *Launch) instructionReceipt(name string) (Receipt, bool) {
	if l != nil {
		if receipt, ok := l.unconfirmedSystem(name); ok {
			return receipt, true
		}
	}
	return l.applyReceipt(name)
}

func (l *Launch) applyReceipt(name string) (Receipt, bool) {
	if l != nil {
		for _, receipt := range slices.Backward(l.registration.Received) {
			if receipt.Input.Agent.Member.Name == name {
				return receipt, true
			}
		}
	}
	return Receipt{}, false
}

// ApplyRosterPlan gives the planned members or a broken-template listing.
type ApplyRosterPlan struct {
	Members map[string]Plan
	Broken  bool
}

// InstructionUpdates selects the template members whose planned system
// instruction updates still need their input or conversation checked.
func (p ApplyRosterPlan) InstructionUpdates(starts []MemberStart) []MemberStart {
	var updates []MemberStart
	for _, start := range starts {
		if p.Members[start.Name.String()].ConversationPreserved() {
			updates = append(updates, start)
		}
	}
	return updates
}

// PlanApplyRoster compares defined members with the observed live roster and
// includes removed members only when their recorded receipt warrants a row.
// A live member can have no usable readiness report.
func (l *Launch) PlanApplyRoster(defined map[string]ApplyComparison, live map[string]MemberReadiness, templateReadable bool) ApplyRosterPlan {
	if !templateReadable {
		return ApplyRosterPlan{Broken: len(live) > 0}
	}
	plans := make(map[string]Plan, len(defined))
	for label, comparison := range defined {
		readiness, observed := live[label]
		plans[label] = l.PlanApply(label, comparison, observed, readiness)
	}
	for label, readiness := range live {
		if _, configured := defined[label]; configured {
			continue
		}
		if plan := l.PlanApply(label, ApplyComparison{}, true, readiness); plan.Changed() {
			plans[label] = plan
		}
	}
	return ApplyRosterPlan{Members: plans}
}
