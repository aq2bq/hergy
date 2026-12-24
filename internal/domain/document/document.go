// Package document carries a file's location and the text read from it.
package document

// Doc names a file or directory. Layer records its origin when the caller knows it.
type Doc struct {
	Layer string
	Path  string
}

// Display is the document path as supplied by its reader.
func (d Doc) Display() string { return d.Path }

// ReadDocument is a document and the exact text read from it.
type ReadDocument struct {
	Doc  Doc
	Text string
}
