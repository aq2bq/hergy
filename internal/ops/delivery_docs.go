package ops

import staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

// oldDocs is exactly the rule text this member received, including empty files.
func oldDocs(receipt staffingfile.Receipt) map[string]string {
	out := make(map[string]string, len(receipt.Docs))
	for _, doc := range receipt.Docs {
		out[doc.Path] = doc.Text
	}
	return out
}
