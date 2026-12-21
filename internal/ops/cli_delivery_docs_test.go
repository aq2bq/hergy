package ops

import (
	"testing"

	"github.com/aq2bq/hergy/internal/ops/internal/runningstate"
)

func TestPreviousDocumentsBelongToTheirReader(t *testing.T) {
	receipt := runningstate.Receipt{Docs: []runningstate.Doc{{Path: "/roles/old.md", Text: "same text"}, {Path: "/agreement.md", Text: ""}}}
	got := oldDocs(receipt)
	if len(got) != 2 || got["/roles/old.md"] != "same text" {
		t.Fatalf("member documents: %+v", got)
	}
	receipt.Docs = nil
	if got := oldDocs(receipt); len(got) != 0 {
		t.Fatalf("empty reading: %+v", got)
	}
}
