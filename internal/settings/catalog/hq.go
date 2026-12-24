package catalog

import (
	"path/filepath"
	"sync"

	"github.com/aq2bq/hergy/internal/settings/profileyaml"
	"github.com/aq2bq/hergy/internal/source"
)

// This file is what the headquarters (d-73fc) reads of one project's layer: how
// many names it holds, whether a name is there, and a catalog that reads one
// layer alone. Everything else about a layer is the reading this package already
// does; these are the counts and the questions a screen asks per project.

// CountRows is the band's three numbers for one layer: the rows that layer's lists
// draw (listedrows.go owns the rule). A number is a number of rows, never a
// separate count of files (r-ea17, d-4d88).
func CountRows(c *Catalog, layer string) (definitions, roles, profiles int) {
	// The other layer's shadowing flags decorate lists and do not affect counts.
	return c.countRows(KindTeam, layer), c.countRows(KindRole, layer), c.countRows(KindProfile, layer)
}

func (c *Catalog) countRows(kind, layer string) int {
	n := 0
	for _, row := range c.rowsOf(kind, layer) {
		if c.rowShown(row) {
			n++
		}
	}
	return n
}

type countLayer struct {
	global, local, layer string
}

type rowCounts struct {
	defs, roles, profiles int
	inputs                *source.Dependencies
}

// Counts holds the latest count for each layer read by headquarters.
type Counts struct {
	mu     sync.Mutex
	layers map[countLayer]rowCounts
}

// Read reuses a count while the inputs that produced its rows have the same
// versions. Checks are shared by the projects served in one request.
func (counts *Counts) Read(c *Catalog, layer string, checks source.FileChecks) (int, int, int) {
	if _, disk := c.reader.(*source.Memo); !disk || globPath(c.globalDir) || globPath(c.localDir) {
		return CountRows(c, layer)
	}
	key := countLayer{global: c.globalDir, local: c.localDir, layer: layer}
	counts.mu.Lock()
	defer counts.mu.Unlock()
	held := counts.layers[key]
	if !held.inputs.Current(checks) {
		tracked, inputs := c.Track()
		held.defs, held.roles, held.profiles = CountRows(tracked, layer)
		held.inputs = inputs
		if counts.layers == nil {
			counts.layers = make(map[countLayer]rowCounts)
		}
		counts.layers[key] = held
	}
	return held.defs, held.roles, held.profiles
}

// HoldsDefinition reports whether one layer holds a team definition of this name.
func (c *Catalog) HoldsDefinition(name, layer string) bool {
	return c.hasFile(c.TeamYAML(name, layer))
}

// HoldsRole reports whether one layer holds a role document of this name: the
// .md hergy reads, or a legacy .yaml awaiting explicit migration.
func (c *Catalog) HoldsRole(name, layer string) bool {
	dir := c.LayerDir(layer)
	return c.hasFile(filepath.Join(dir, "roles", name+".yaml")) ||
		c.hasFile(filepath.Join(dir, "roles", name+".md"))
}

// HoldsProfile reports whether one layer's profiles.yaml defines this name.
func (c *Catalog) HoldsProfile(name, layer string) bool {
	for _, one := range c.layers() {
		if one.name != layer {
			continue
		}
		text, ok, err := c.fileText(filepath.Join(one.dir, "profiles.yaml"))
		if err != nil || !ok {
			return false
		}
		parsed, err := profileyaml.ParseProfiles(text, one.dir)
		if err != nil {
			return false
		}
		_, found := parsed[name]
		return found
	}
	return false
}
