package staffing

import "slices"

// ApplySettings identifies a defined member and its current process fingerprints.
type ApplySettings struct {
	Name, Start, Env string
}

// RebuiltPrompt is the current prompt and its source documents, rebuilt in the
// context of the member's last receipt.
type RebuiltPrompt struct {
	Member    MemberStart
	Documents []PromptDocument
}

// ApplyComparison holds the changes for one defined member before observation.
// Its zero value describes a member outside the current definition.
type ApplyComparison struct {
	defined, oldRecord        bool
	promptChanged, start, env bool
	changes                   []DeliveryChange
}

// CompareApply compares a defined member with its last receipt. Rebuild is
// only called for a receipt and receives its executable and language. A nil
// prompt means the current settings could not supply a member; an error means
// its prompt could not be rebuilt.
func (l *Launch) CompareApply(current ApplySettings, rebuild func(executable, language string) (*RebuiltPrompt, error), readLegacy ReadLegacyRule) ApplyComparison {
	out := ApplyComparison{defined: true}
	receipt, ok := l.applyReceipt(current.Name)
	if !ok {
		return out
	}
	out.oldRecord = !receipt.KnowsStart()
	prompt, err := rebuild(receipt.Executable, receipt.Lang)
	switch {
	case err != nil:
		out.promptChanged = true
		out.changes = []DeliveryChange{{Kind: PromptChanged, message: "delivery.prompt_changed"}}
	case prompt != nil && receipt.Prompt != prompt.Member.Prompt:
		out.promptChanged = true
		out.changes = comparePrompt(l.Name(), receipt, prompt.Member, prompt.Documents, readLegacy)
	}
	out.start, out.env = receipt.ChangedStart(current.Start, current.Env)
	if out.start {
		out.changes = append(out.changes, DeliveryChange{Kind: StartChanged, message: "apply.start_changed"})
	}
	if out.env {
		out.changes = append(out.changes, DeliveryChange{Kind: EnvironmentChanged, message: "apply.env_changed"})
	}
	return out
}

// PlanApply combines a settings comparison with current terminal observations.
// An observed member outside the definition is listed only if the launch
// recorded a receipt for it.
func (l *Launch) PlanApply(name string, current ApplyComparison, live bool, readiness MemberReadiness) Plan {
	s := applySituation{
		defined: current.defined, live: live, readiness: readiness,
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

func (l *Launch) applyReceipt(name string) (Receipt, bool) {
	if l != nil {
		for _, receipt := range slices.Backward(l.registration.Received) {
			if receipt.Name == name {
				return receipt, true
			}
		}
	}
	return Receipt{}, false
}
