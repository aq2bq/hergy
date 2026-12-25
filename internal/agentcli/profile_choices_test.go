package agentcli

import (
	"slices"
	"testing"
)

func TestCodexModelChoicesUseVisibleModelMetadata(t *testing.T) {
	models, err := codexModelChoices([]byte(`{"models":[
		{"slug":"hidden","visibility":"hide"},
		{"slug":"visible","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"max"}],"service_tiers":[{"id":"priority"}]}
	]}`))
	if err != nil || len(models) != 1 || models[0].Name != "visible" || !slices.Equal(models[0].Efforts, []string{"low", "max"}) || !models[0].Fast {
		t.Fatalf("choices = %+v", models)
	}
}

func TestAgyModelChoicesUseBaseNamesAndKeepFixedModels(t *testing.T) {
	models, err := agyModelChoices([]byte("gemini-4-neon-high\tGemini Neon (High)\ngemini-4-neon-low\tGemini Neon (Low)\ngemini-pro-orchestrator\tOrchestrator\n"))
	if err != nil || len(models) != 2 || models[0].Name != "gemini-4-neon" ||
		!slices.Equal(models[0].Efforts, []string{"low", "high"}) || models[1].Name != "gemini-pro-orchestrator" || len(models[1].Efforts) != 0 {
		t.Fatalf("choices = %+v", models)
	}
}
