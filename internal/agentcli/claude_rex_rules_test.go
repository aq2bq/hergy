package agentcli

import (
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func TestClaudeRexResumeRuleCoversPlan(t *testing.T) {
	// Rex keeps these flags in its built-in Claude rule.
	checkRexResumePlan(t, agentkind.FromProfile("claude"), []string{"--model", "fixture", "--append-system-prompt-file", "/state/instructions.md"}, func(Here) rexrules.Rule {
		return rexrules.Rule{
			Name: "claude", BuiltIn: true, Extend: true,
			Command: []rexrules.Word{rexrules.Literal("claude"), rexrules.Literal("--resume"), rexrules.UUID()},
		}
	}, rexrules.Keep("--settings --model", ""))
}
