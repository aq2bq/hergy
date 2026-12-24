package harness

import (
	"context"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/ops/internal/transcript"
)

// Transcript reads one native conversation from the harness's store.
type Transcript func(context.Context, string) (transcript.Records, error)

// Transcript supplies the native log reader when the kind has one.
func (d Driver) Transcript() (Transcript, bool) { return d.transcript, d.transcript != nil }

// ReadTranscript reads an exact native conversation reference.
func ReadTranscript(ctx context.Context, agent, kind, id string) (transcript.Records, error) {
	read, ok := Lookup(agentkind.FromRecord(agent)).Transcript()
	if !ok || kind != "id" || id == "" {
		return transcript.Records{}, transcript.ErrUnsupported
	}
	return read(ctx, id)
}
