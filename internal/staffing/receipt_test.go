package staffing

import (
	"testing"
)

func TestPreviousDocumentsBelongToTheirReader(t *testing.T) {
	receipt := Receipt{Docs: []RuleText{{Path: "/roles/old.md", Text: "same text"}, {Path: "/agreement.md", Text: ""}}}
	got := receipt.DocumentTexts()
	if len(got) != 2 || got["/roles/old.md"] != "same text" {
		t.Fatalf("member documents: %+v", got)
	}
	receipt.Docs = nil
	if got := receipt.DocumentTexts(); len(got) != 0 {
		t.Fatalf("empty reading: %+v", got)
	}
}
