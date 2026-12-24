package settings

import "testing"

func TestPanelEditDistinguishesSavingCopyingAndRenaming(t *testing.T) {
	for _, tc := range []struct {
		edit PanelEdit
		want PanelOperation
	}{
		{PanelEdit{Destination: "new"}, SavePanel},
		{PanelEdit{Original: "same", Destination: "same"}, SavePanel},
		{PanelEdit{Destination: "copy", HasCopySource: true}, CopyPanel},
		{PanelEdit{Original: "same", Destination: "same", HasCopySource: true}, CopyPanel},
		{PanelEdit{Original: "old", Destination: "new"}, RenamePanel},
		{PanelEdit{Original: "old", Destination: "new", HasCopySource: true}, RenamePanel},
	} {
		if got := tc.edit.Operation(); got != tc.want {
			t.Errorf("%+v selects %v, want %v", tc.edit, got, tc.want)
		}
	}
}
