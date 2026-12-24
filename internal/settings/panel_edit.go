package settings

// PanelOperation is the write requested by a resource editor.
type PanelOperation uint8

const (
	// SavePanel updates or creates the named resource in place.
	SavePanel PanelOperation = iota
	// CopyPanel writes a draft derived from a source resource.
	CopyPanel
	// RenamePanel moves the previous resource to a different name.
	RenamePanel
)

// PanelEdit describes the original name and any source of the draft.
type PanelEdit struct {
	Original, Destination string
	HasCopySource         bool
}

// Operation resolves the panel write. A changed original name is a rename
// even if the editor has kept the source it originally copied from.
func (e PanelEdit) Operation() PanelOperation {
	if e.Original != "" && e.Original != e.Destination {
		return RenamePanel
	}
	if e.HasCopySource {
		return CopyPanel
	}
	return SavePanel
}
