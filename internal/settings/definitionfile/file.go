// Package definitionfile carries a Settings definition and its source locations.
package definitionfile

import (
	"github.com/aq2bq/hergy/internal/domain/document"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
)

// File is a team definition with its YAML and agreement locations.
type File struct {
	settings.Definition
	// Version is the format version team.yaml wrote.
	Version int
	// Dir is the definition's own directory, and TeamYAML the file it was read
	// from.
	Dir      string
	TeamYAML domainplace.Seen
	// Layer is where it was found (local or global). The layer stays inside
	// hergy: it is not a word a person reads (I11).
	Layer string

	// Agreement is the team's own agreement: agreement.md in the definition's
	// own directory, with HasAgreement saying whether the team wrote one. It is
	// optional. A member's role document is not the definition's to carry: the
	// catalog looks it up (catalog.Role), because a name is looked up in one
	// place (K1).
	Agreement    document.Doc
	HasAgreement bool
}
