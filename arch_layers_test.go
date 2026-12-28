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

	"github.com/aq2bq/hergy/internal/archspec"
)

var packageLayers = func() map[string]archspec.Layer {
	owners := map[string]archspec.Layer{}
	for _, layer := range archspec.Layers() {
		for _, pkg := range layer.Packages {
			if _, exists := owners[pkg]; exists {
				panic("multiple layer owners for internal/" + pkg)
			}
			owners[pkg] = layer
		}
	}
	return owners
}()

const internalImportPrefix = modulePath + "/internal/"

func layerOf(pkg string) archspec.Layer {
	parts := strings.SplitN(pkg, "/", 3)
	layer := packageLayers[parts[0]]
	if len(parts) == 1 {
		return layer
	}
	if layer.BoundedContext {
		return packageLayers[parts[0]+"/"+parts[1]]
	}
	return layer
}

type listedPackage struct {
	ImportPath   string   `json:"ImportPath"`
	Imports      []string `json:"Imports"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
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
	for _, pkg := range goListInternalPackages(t) {
		from := strings.TrimPrefix(pkg.ImportPath, internalImportPrefix)
		layer := layerOf(from)
		if layer.Name == "" {
			t.Errorf("internal/%s has no layer in packageLayers", from)
			continue
		}
		checkPackageLayerImports(t, from, layer, pkg.Imports, false)
		checkPackageLayerImports(t, from, layer, pkg.TestImports, true)
		checkPackageLayerImports(t, from, layer, pkg.XTestImports, true)
	}
}

func checkPackageLayerImports(t *testing.T, from string, layer archspec.Layer, imports []string, test bool) {
	t.Helper()
	for _, imp := range imports {
		to, internal := strings.CutPrefix(imp, internalImportPrefix)
		if !internal {
			continue
		}
		target := layerOf(to)
		if target.Name == "" {
			t.Errorf("internal/%s imports internal/%s, which has no layer in packageLayers", from, to)
			continue
		}
		if layer.Unrestricted || slices.Contains(layer.Imports, target.Name) {
			continue
		}
		where := "production"
		if test {
			where = "tests"
		}
		t.Errorf("internal/%s (%s) imports internal/%s (%s) in %s", from, layer.Name, to, target.Name, where)
	}
}
