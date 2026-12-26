package check

import (
	"path/filepath"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
)

// AgreementInput is what one team template's agreement check needs (C6). It mirrors
// RoleInput, but the document is the team template's own agreement.md and the only
// readers are the members of this template.
type AgreementInput struct {
	Catalog *catalog.Catalog // the team.yaml draft is already overlaid by the caller
	Name    string           // the template name
	Place   string           // source.LayerLocal ("project") or source.LayerGlobal ("global")
	Text    string           // the complete Markdown document
}

// Agreement answers the rules tab with the team template's one check (d-a575):
// it lays the agreement's draft over the team.yaml the caller has already
// overlaid, checks the template with check.Team template, and shows the part of that
// answer that stands in agreement.md. The panel therefore counts the same
// findings as the row and the topology panel; nothing is checked a second way by
// the screen a person reached it through.
//
// The Markdown and the diff draw the draft. Turns shows the agreement's arrows
// judged against this team template's turns (the team template's own document, so this is the
// team template's check); Readers shows who reads it, by name only (d-8bbf).
func Agreement(in AgreementInput) DocReport {
	if in.Catalog == nil {
		return DocReport{}
	}
	path := agreementPath(in.Catalog, in.Place, in.Name)
	report := proseReport(in.Catalog, path, in.Text)
	overlay := in.Catalog.With(path, in.Text)
	if def, err := overlay.Template(in.Name, in.Place); err == nil {
		report.Readers = agreementReaders(def)
		report.TemplateChars = TemplateSizeChars(overlay, def) - report.Markdown.Chars
		for _, finding := range templateSizeFinding(overlay, def) {
			report.Problems = append(report.Problems, settings.Problem{Sev: settings.Warning, Field: "size", Text: finding.Text})
		}
	}
	report.Limit = TeamCharLimit
	return report
}

// agreementPath is where one layer keeps a team template's own agreement.
func agreementPath(cat *catalog.Catalog, place, name string) string {
	return filepath.Join(cat.LayerDir(place), "teams", name, "agreement.md")
}

// agreementReaders is the members that read this agreement, by name only: who
// uses it, not how much each is handed (d-8bbf).
func agreementReaders(def *templatefile.File) []RoleReader {
	out := make([]RoleReader, 0, len(def.Graph.Members))
	for i := range def.Graph.Members {
		member := &def.Graph.Members[i]
		out = append(out, RoleReader{Template: def.Name.String(), Member: domainname.TemplateNames(def.Name).Member(member.Name)})
	}
	return out
}
