package launchlog

import (
	"slices"
	"sync"

	"github.com/aq2bq/hergy/internal/source"
)

// Readings retains the decoded history for a serve.
type Readings struct {
	mu      sync.Mutex
	text    string
	records []Record
	err     error
}

// Read returns records parsed from the currently readable log.
func (r *Readings) Read(log Log, reader source.Reader) ([]Record, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text, err := log.read(reader)
	if err != nil {
		return nil, err
	}
	if text != r.text {
		r.records, r.err = parseRecords(text)
		r.text = text
	}
	return slices.Clone(r.records), r.err
}
