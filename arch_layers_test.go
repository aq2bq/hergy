package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

type packageLayer string

const (
	sharedLayer      packageLayer = "shared domain"
	boundaryLayer    packageLayer = "external boundary"
	settingsLayer    packageLayer = "Settings"
	staffingLayer    packageLayer = "Staffing"
	recoveryLayer    packageLayer = "Recovery"
	turntakingLayer  packageLayer = "Turn-taking"
	displayLayer     packageLayer = "display"
	applicationLayer packageLayer = "app"
	cliLayer         packageLayer = "CLI"
	webLayer         packageLayer = "Web"
	toolLayer        packageLayer = "tool"
)

// Each internal root has an owner. In a context, each immediate child also
// needs an entry: nested packages inherit the adapter's owner.
var packageLayers = map[string]packageLayer{
	"activity":     displayLayer,
	"agentcli":     boundaryLayer,
	"apicontract":  toolLayer,
	"app":          applicationLayer,
	"browser":      boundaryLayer,
	"cheat":        cliLayer,
	"cli":          cliLayer,
	"display":      displayLayer,
	"domain":       sharedLayer,
	"gycli":        boundaryLayer,
	"i18n":         toolLayer,
	"layout":       toolLayer,
	"options":      cliLayer,
	"progress":     displayLayer,
	"projectinput": boundaryLayer,
	"prose":        toolLayer,
	"recovery":     recoveryLayer,
	"rexclient":    boundaryLayer,
	"scaffold":     toolLayer,
	"selection":    boundaryLayer,
	"settings":     settingsLayer,
	"source":       boundaryLayer,
	"staffing":     staffingLayer,
	"statefile":    boundaryLayer,
	"turntaking":   turntakingLayer,
	"version":      toolLayer,
	"web":          webLayer,
	"words":        displayLayer,
	"yamledit":     toolLayer,

	"recovery/rexadapter": recoveryLayer,
	"recovery/statefile":  recoveryLayer,

	"settings/catalog":        settingsLayer,
	"settings/check":          settingsLayer,
	"settings/config":         settingsLayer,
	"settings/defdiff":        settingsLayer,
	"settings/definitionfile": settingsLayer,
	"settings/definitionyaml": settingsLayer,
	"settings/environment":    settingsLayer,
	"settings/migrate":        settingsLayer,
	"settings/newteam":        settingsLayer,
	"settings/profilecheck":   settingsLayer,
	"settings/profileyaml":    settingsLayer,
	"settings/prompt":         settingsLayer,
	"settings/prompttext":     settingsLayer,
	"settings/resource":       settingsLayer,
	"settings/resourcewrite":  settingsLayer,
	"settings/ruleyaml":       settingsLayer,

	"staffing/promptdiff":   staffingLayer,
	"staffing/rexadapter":   staffingLayer,
	"staffing/startrequest": staffingLayer,
	"staffing/statefile":    staffingLayer,
	"staffing/worktree":     staffingLayer,

	"turntaking/rexadapter": turntakingLayer,
	"turntaking/statefile":  turntakingLayer,
}

// App and entry points can compose all layers. The file-level checks and
// depguard still apply, for example when a context domain may not use adapters.
var allowedLayerImports = map[packageLayer][]packageLayer{
	sharedLayer:     nil,
	toolLayer:       nil,
	boundaryLayer:   {sharedLayer},
	settingsLayer:   {settingsLayer, sharedLayer, boundaryLayer},
	staffingLayer:   {staffingLayer, settingsLayer, sharedLayer, boundaryLayer},
	recoveryLayer:   {recoveryLayer, staffingLayer, sharedLayer, boundaryLayer},
	turntakingLayer: {turntakingLayer, recoveryLayer, staffingLayer, settingsLayer, sharedLayer, boundaryLayer},
	displayLayer:    {displayLayer, settingsLayer, staffingLayer, recoveryLayer, turntakingLayer, sharedLayer},
}

type packageImport struct{ from, to string }

const internalImportPrefix = modulePath + "/internal/"

func layerOf(pkg string) packageLayer {
	parts := strings.SplitN(pkg, "/", 3)
	layer := packageLayers[parts[0]]
	if len(parts) == 1 {
		return layer
	}
	switch layer {
	case settingsLayer, staffingLayer, recoveryLayer, turntakingLayer:
		return packageLayers[parts[0]+"/"+parts[1]]
	default:
		return layer
	}
}

type listedPackage struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

func goListInternalPackages(t *testing.T) []listedPackage {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-json=ImportPath,Imports,TestImports,XTestImports", "./internal/...")
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			t.Fatalf("go list: %v\n%s", err, exit.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	var packages []listedPackage
	for {
		var pkg listedPackage
		err := decoder.Decode(&pkg)
		if err == io.EOF {
			return packages
		}
		if err != nil {
			t.Fatalf("decode go list: %v", err)
		}
		packages = append(packages, pkg)
	}
}

func checkLayerImports(t *testing.T) {
	t.Helper()
	// The S4 graph is a ceiling. Product and test-only exceptions can be
	// deleted as the imports disappear. A test-only exception cannot allow a
	// production import.
	if count := len(productLayerExceptions) + len(testLayerExceptions); count > 59 {
		t.Errorf("S4 permits at most 59 layer exceptions; found %d", count)
	}
	for _, pkg := range goListInternalPackages(t) {
		from := strings.TrimPrefix(pkg.ImportPath, internalImportPrefix)
		layer := layerOf(from)
		if layer == "" {
			t.Errorf("internal/%s has no layer in packageLayers", from)
			continue
		}
		checkPackageLayerImports(t, from, layer, pkg.Imports, false)
		checkPackageLayerImports(t, from, layer, pkg.TestImports, true)
		checkPackageLayerImports(t, from, layer, pkg.XTestImports, true)
	}
}

func checkPackageLayerImports(t *testing.T, from string, layer packageLayer, imports []string, test bool) {
	t.Helper()
	allowed, restricted := allowedLayerImports[layer]
	for _, imp := range imports {
		to, internal := strings.CutPrefix(imp, internalImportPrefix)
		if !internal {
			continue
		}
		target := layerOf(to)
		if target == "" {
			t.Errorf("internal/%s imports internal/%s, which has no layer in packageLayers", from, to)
			continue
		}
		// An external test package can import the package it tests.
		if from == to || !restricted || slices.Contains(allowed, target) {
			continue
		}
		edge := packageImport{from, to}
		if productLayerExceptions[edge] != "" || (test && testLayerExceptions[edge] != "") {
			continue
		}
		where := "production"
		if test {
			where = "tests"
		}
		t.Errorf("internal/%s (%s) imports internal/%s (%s) in %s", from, layer, to, target, where)
	}
}

// S4 exceptions name the exact importing package and target. Preserve these
// dependencies while their callers are migrated without relaxing a whole layer.
var productLayerExceptions = map[packageImport]string{
	{"activity", "i18n"}:                         "renders the Activity line and its elapsed time",
	{"agentcli", "agentcli/transcript"}:          "uses the native parsers for conversation history",
	{"agentcli", "i18n"}:                         "prepares localized agent hook and startup text",
	{"agentcli", "recovery"}:                     "Driver screen adapters return Recovery observations",
	{"agentcli", "rexclient"}:                    "uses Rex's canonical process identity",
	{"agentcli", "rexclient/rexrules"}:           "Driver registers the Rex rules required for native resume",
	{"agentcli", "staffing"}:                     "Driver prepares a Staffing member start and checks the conversation reference",
	{"agentcli", "statefile"}:                    "places agent hook files beneath the shared state directory",
	{"display", "i18n"}:                          "renders localized CLI and Web readings",
	{"display", "projectinput"}:                  "renders the existing project path rejection from the input check",
	{"display", "rexclient/rexrules"}:            "renders Rex native-resume rejection reasons for the user",
	{"display/status", "i18n"}:                   "renders Status rows and missing observations",
	{"display/status/screenlog", "statefile"}:    "shares the state root and atomic writer for screens.json",
	{"domain/place", "domain/name"}:              "ties a place observation to the shared project and team names",
	{"gycli", "activity"}:                        "decodes gy questions into the existing Question value",
	{"progress", "i18n"}:                         "renders the shared startup progress lines",
	{"projectinput", "i18n"}:                     "reports the existing project path input errors",
	{"rexclient", "rexclient/rexid"}:             "validates Rex wire identifiers with the Rex parser",
	{"rexclient/rexrules", "rexclient"}:          "reads and verifies rules through the Rex client",
	{"selection", "i18n"}:                        "reports malformed operation selections in the caller's language",
	{"settings/catalog", "i18n"}:                 "reports configuration catalog errors",
	{"settings/check", "i18n"}:                   "renders settings validation findings",
	{"settings/check", "prose"}:                  "measures role text and prompt size",
	{"settings/check", "scaffold"}:               "recognizes an untouched template description",
	{"settings/check", "yamledit"}:               "locates findings in the original YAML",
	{"settings/config", "i18n"}:                  "reads configured language and reports parse errors",
	{"settings/definitionyaml", "i18n"}:          "reports definition YAML and edit errors",
	{"settings/definitionyaml", "yamledit"}:      "edits definitions while preserving comments and values",
	{"settings/environment", "i18n"}:             "reports workspace and global configuration errors",
	{"settings/environment", "yamledit"}:         "updates project entries while preserving config text",
	{"settings/migrate", "prose"}:                "returns parsed prose when converting an old agreement",
	{"settings/newteam", "scaffold"}:             "supplies the initial roles and profile for a new team",
	{"settings/profilecheck", "i18n"}:            "reports profile validation findings",
	{"settings/profileyaml", "i18n"}:             "reports profile YAML and edit errors",
	{"settings/profileyaml", "yamledit"}:         "preserves source text when editing profile fields",
	{"settings/prompt", "i18n"}:                  "builds localized agent prompt text",
	{"settings/prompt", "prose"}:                 "extracts role titles for the prompt",
	{"settings/resource", "i18n"}:                "reports Settings resource and document errors",
	{"settings/resource", "scaffold"}:            "writes and identifies bundled project and role files",
	{"settings/resource", "words"}:               "supplies the existing reference-update error text",
	{"settings/ruleyaml", "i18n"}:                "reports rule YAML and conversion errors",
	{"staffing/promptdiff", "i18n"}:              "prepares the localized reprompt preface",
	{"staffing/rexadapter", "i18n"}:              "reports Rex roster and selection errors",
	{"staffing/rexadapter", "words"}:             "identifies and formats the existing Rex refresh diagnostics",
	{"staffing/rexadapter/launcher", "i18n"}:     "supplies the launch and hire messages sent to the caller",
	{"staffing/rexadapter/launcher", "layout"}:   "calculates pane placement for startup",
	{"staffing/rexadapter/launcher", "progress"}: "records startup and prompt receipts as progress events",
	{"staffing/rexadapter/launcher", "words"}:    "identifies and formats existing hire and receipt errors",
	{"staffing/rexadapter/rexdriver", "i18n"}:    "reports Rex runtime and prompt delivery errors",
	{"staffing/rexadapter/rexdriver", "words"}:   "identifies and formats Rex workspace diagnostics",
	{"turntaking/rexadapter", "i18n"}:            "formats watcher bands and pane input messages",
	{"yamledit", "i18n"}:                         "formats source shape and edit fidelity errors",
}

// These edges serve external compatibility and projection tests only.
var testLayerExceptions = map[packageImport]string{
	{"settings/defdiff", "i18n"}:              "checks the localized prompt delta",
	{"statefile", "display/status/screenlog"}: "checks screens.json and its temporary name using the actual writer",
	{"statefile", "recovery"}:                 "constructs the Recovery record for the writer contract",
	{"statefile", "recovery/statefile"}:       "checks the Recovery path and temporary name using the actual writer",
	{"statefile", "staffing/statefile"}:       "checks the registration path and temporary name using the actual writer",
	{"statefile", "turntaking"}:               "constructs the Turn-taking values for the writer contract",
	{"statefile", "turntaking/statefile"}:     "checks turn paths and temporary names using the actual writers",
}
