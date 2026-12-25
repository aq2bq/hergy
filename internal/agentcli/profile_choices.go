package agentcli

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// ProfileModelChoice is a model and its known capabilities.
type ProfileModelChoice struct {
	Name    string   `json:"name"`
	Efforts []string `json:"efforts,omitempty"`
	Fast    bool     `json:"fast,omitempty"`
}

// ProfileChoices holds suggestions from the selected driver.
type ProfileChoices struct {
	Models  []ProfileModelChoice `json:"models,omitempty"`
	Efforts []string             `json:"efforts,omitempty"`
}

type modelCatalog struct {
	command []string
	parse   func([]byte) ([]ProfileModelChoice, error)
}

// ProfileChoices returns suggestions. An unavailable catalog leaves manual
// settings usable, including models the local installation does not list.
func (d Driver) ProfileChoices() (ProfileChoices, error) {
	choices := d.profile.choices
	catalog := d.profile.catalog
	if len(catalog.command) == 0 {
		return choices, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, catalog.command[0], catalog.command[1:]...) //nolint:gosec // drivers register fixed model-list commands
	raw, err := cmd.Output()
	if err != nil {
		return choices, err
	}
	choices.Models, err = catalog.parse(raw)
	return choices, err
}

func codexModelChoices(raw []byte) ([]ProfileModelChoice, error) {
	var catalog struct {
		Models []struct {
			Slug       string `json:"slug"`
			Visibility string `json:"visibility"`
			Levels     []struct {
				Effort string `json:"effort"`
			} `json:"supported_reasoning_levels"`
			Tiers []struct {
				ID string `json:"id"`
			} `json:"service_tiers"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, err
	}
	var choices []ProfileModelChoice
	for _, model := range catalog.Models {
		if model.Slug == "" || model.Visibility != "list" {
			continue
		}
		choice := ProfileModelChoice{Name: model.Slug}
		for _, level := range model.Levels {
			if level.Effort != "" {
				choice.Efforts = append(choice.Efforts, level.Effort)
			}
		}
		for _, tier := range model.Tiers {
			if tier.ID == "priority" || tier.ID == "fast" {
				choice.Fast = true
			}
		}
		choices = append(choices, choice)
	}
	return choices, nil
}

func agyModelChoices(raw []byte) ([]ProfileModelChoice, error) {
	var choices []ProfileModelChoice
	indices := map[string]int{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		name, _, ok := strings.Cut(line, "\t")
		if name = strings.TrimSpace(name); !ok || name == "" {
			continue
		}
		base, effort := agyModelEffort(name)
		if _, found := indices[base]; !found {
			indices[base] = len(choices)
			choices = append(choices, ProfileModelChoice{Name: base})
		}
		choice := &choices[indices[base]]
		if effort != "" && !slices.Contains(choice.Efforts, effort) {
			choice.Efforts = append(choice.Efforts, effort)
		}
	}
	for i := range choices {
		slices.SortFunc(choices[i].Efforts, func(a, b string) int {
			return slices.Index(agyEfforts, a) - slices.Index(agyEfforts, b)
		})
	}
	return choices, nil
}

func openCodeModelChoices(raw []byte) ([]ProfileModelChoice, error) {
	var choices []ProfileModelChoice
	for line := range strings.SplitSeq(string(raw), "\n") {
		name := strings.TrimSpace(line)
		if strings.Contains(name, "/") && !strings.ContainsAny(name, " \t") {
			choices = append(choices, ProfileModelChoice{Name: name})
		}
	}
	return choices, nil
}
