// Package archspec defines ownership and import direction for internal packages.
package archspec

import "slices"

const (
	settingsLayer    = "Settings"
	staffingLayer    = "Staffing"
	recoveryLayer    = "Recovery"
	turntakingLayer  = "Turn-taking"
	sharedLayer      = "shared domain"
	boundaryLayer    = "external boundary"
	displayLayer     = "display"
	applicationLayer = "app"
	cliLayer         = "CLI"
	webLayer         = "Web"
	toolLayer        = "tool"
)

// Layer describes the owner of packages listed relative to internal/.
type Layer struct {
	Name           string
	Responsibility string
	BoundedContext bool
	Packages       []string
	Imports        []string
	Unrestricted   bool
}

var layers = []Layer{
	{Name: settingsLayer, Responsibility: "Reads and validates team templates, profiles, rule documents, and settings changes.",
		BoundedContext: true,
		Packages: []string{"settings", "settings/catalog", "settings/check", "settings/config",
			"settings/environment", "settings/migrate", "settings/newtemplate", "settings/profilecheck",
			"settings/profileyaml", "settings/prompt", "settings/prompttext", "settings/resource",
			"settings/resourcewrite", "settings/ruleyaml", "settings/templatediff", "settings/templatefile",
			"settings/templateyaml"},
		Imports: []string{boundaryLayer},
	},
	{Name: staffingLayer, Responsibility: "Owns team launches, roster participation, agent placement and replacement, and relations between launches.",
		BoundedContext: true,
		Packages: []string{"staffing", "staffing/progress", "staffing/rexadapter", "staffing/startrequest",
			"staffing/statefile", "staffing/worktree"},
		Imports: []string{settingsLayer, boundaryLayer},
	},
	{Name: recoveryLayer, Responsibility: "Observes agent recovery after Rex disruptions and decides when to wait, replace an agent, or ask for intervention.",
		BoundedContext: true,
		Packages:       []string{"recovery", "recovery/rexadapter", "recovery/statefile"},
		Imports:        []string{staffingLayer, boundaryLayer},
	},
	{Name: turntakingLayer, Responsibility: "Owns turns, handoffs, message delivery, and activity decisions within and between team instances.",
		BoundedContext: true,
		Packages:       []string{"turntaking", "turntaking/rexadapter", "turntaking/statefile"},
		Imports:        []string{recoveryLayer, staffingLayer, settingsLayer, boundaryLayer},
	},
	{Name: sharedLayer, Responsibility: "Defines value types shared by the contexts.",
		Packages: []string{"domain"},
	},
	{Name: boundaryLayer, Responsibility: "Adapts external systems and reads or writes data at their boundaries.",
		Packages: []string{"agentcli", "browser", "gycli", "projectinput",
			"rexclient", "selection", "source", "statefile"},
	},
	{Name: displayLayer, Responsibility: "Projects context and adapter readings into display data.",
		Packages: []string{"activity", "display"},
		Imports:  []string{settingsLayer, staffingLayer, recoveryLayer, turntakingLayer, boundaryLayer},
	},
	{Name: applicationLayer, Responsibility: "Coordinates the contexts and adapters to carry out operations.",
		Packages:     []string{"app"},
		Unrestricted: true,
	},
	{Name: cliLayer, Responsibility: "Parses command lines and presents command help, output, and errors.",
		Packages:     []string{"cheat", "cli", "options"},
		Unrestricted: true,
	},
	{Name: webLayer, Responsibility: "Serves the browser interface and its API.",
		Packages:     []string{"web"},
		Unrestricted: true,
	},
	{Name: toolLayer, Responsibility: "Provides shared infrastructure, contracts, generation, and verification.",
		Packages: []string{"apicontract", "archspec", "i18n", "layout",
			"prose", "scaffold", "version", "words",
			"yamledit"},
	},
}

// Layers returns the ownership and import policy in documentation order.
// Each restricted layer can use itself, the shared domain, and tools.
func Layers() []Layer {
	out := slices.Clone(layers)
	for i := range out {
		spec := &out[i]
		spec.Packages = slices.Clone(spec.Packages)
		if !spec.Unrestricted {
			spec.Imports = slices.Concat([]string{sharedLayer, toolLayer}, spec.Imports)
			if !slices.Contains(spec.Imports, spec.Name) {
				spec.Imports = append(spec.Imports, spec.Name)
			}
		}
	}
	return out
}
