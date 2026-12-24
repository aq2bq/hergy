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
	"words":        toolLayer,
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

	"staffing/progress":     staffingLayer,
	"staffing/promptdiff":   staffingLayer,
	"staffing/rexadapter":   staffingLayer,
	"staffing/startrequest": staffingLayer,
	"staffing/statefile":    staffingLayer,
	"staffing/worktree":     staffingLayer,

	"turntaking/rexadapter": turntakingLayer,
	"turntaking/statefile":  turntakingLayer,
}

// Every layer can use shared values, tools, and packages in its own layer.
// The display layer also reads diagnoses and data from external adapters.
// App and entry points can compose all layers. The file-level checks and
// depguard still enforce the narrower domain and adapter entry points.
var allowedLayerImports = map[packageLayer][]packageLayer{
	sharedLayer:     nil,
	toolLayer:       nil,
	boundaryLayer:   nil,
	settingsLayer:   {boundaryLayer},
	staffingLayer:   {settingsLayer, boundaryLayer},
	recoveryLayer:   {staffingLayer, boundaryLayer},
	turntakingLayer: {recoveryLayer, staffingLayer, settingsLayer, boundaryLayer},
	displayLayer:    {settingsLayer, staffingLayer, recoveryLayer, turntakingLayer, boundaryLayer},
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
	if count := len(layerExceptions); count > 1 {
		t.Errorf("S4 permits at most one package-layer exception; found %d", count)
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
		if !restricted || layer == target || target == sharedLayer || target == toolLayer || slices.Contains(allowed, target) {
			continue
		}
		if layerExceptions[packageImport{from, to}] != "" {
			continue
		}
		where := "production"
		if test {
			where = "tests"
		}
		t.Errorf("internal/%s (%s) imports internal/%s (%s) in %s", from, layer, to, target, where)
	}
}

// Keep the remaining reversed edge explicit so it cannot enable another
// external adapter to depend on Staffing.
var layerExceptions = map[packageImport]string{
	{"agentcli", "staffing"}: "Drivers still accept MemberStart and exchange launch, hook, resume, and conversation values; removing the edge requires separate driver inputs and mappings across all four integrations.",
}
