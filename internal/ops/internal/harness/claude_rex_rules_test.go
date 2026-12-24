package harness

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/rexrules"
)

func TestClaudeRexResumeRuleCoversPlan(t *testing.T) {
	checkRexResumePlan(t, agentkind.FromProfile("claude"), []string{"--model", "fixture"}, func(rule rexrules.Rule) rexrules.Rule {
		if !rule.BuiltIn || rule.Extend {
			t.Fatal("Claude must use Rex's own rule")
		}
		// Rex 1.0.1 keeps these flags in its built-in Claude rule.
		rule.Flags = rexrules.Keep("--settings --model", "")
		return rule
	})
}
