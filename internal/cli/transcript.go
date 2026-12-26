package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
)

func runTranscript(ctx context.Context, opts *options.Transcript, out io.Writer) error {
	name, err := domainname.ParseInstanceName(opts.Instance.String())
	if err != nil {
		return err
	}
	result, err := app.ReadTranscript(ctx, app.TranscriptInput{Instance: name, Run: opts.Run})
	if err != nil {
		return err
	}
	if opts.JSON {
		if err := json.NewEncoder(out).Encode(result); err != nil {
			return err
		}
	} else if err := writeTranscript(out, result); err != nil {
		return err
	}
	if result.Incomplete() {
		return reportedError{err: i18n.Errorf("transcript.reason.read_error"), code: 2}
	}
	return nil
}

func writeTranscript(out io.Writer, result app.TranscriptResult) error {
	if _, err := fmt.Fprintln(out, i18n.Tf("transcript.header", result.Instance, result.Run)); err != nil {
		return err
	}
	for _, row := range result.Rows {
		kind := i18n.T("transcript.kind." + string(row.Kind))
		if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%q\n", row.Time.Format(time.RFC3339Nano), row.Name, kind, row.Body); err != nil {
			return err
		}
	}
	for _, session := range result.Sessions {
		if err := writeTranscriptNote(out, session); err != nil {
			return err
		}
	}
	return nil
}

func writeTranscriptNote(out io.Writer, session app.TranscriptSession) error {
	if session.Reason != "" {
		if _, err := fmt.Fprintln(out, i18n.Tf("transcript.unreadable", session.Name, display.TranscriptReasonText(session.Reason))); err != nil {
			return err
		}
	}
	var notes []string
	if session.Before != 0 || session.After != 0 {
		notes = append(notes, i18n.Tf("transcript.outside", session.Before, session.After))
	}
	if session.NoTimestamp != 0 {
		notes = append(notes, i18n.Tf("transcript.no_timestamp", session.NoTimestamp))
	}
	if session.Malformed != 0 {
		notes = append(notes, i18n.Tf("transcript.malformed", session.Malformed))
	}
	for _, note := range notes {
		if _, err := fmt.Fprintf(out, "%s\t%s\n", session.Name, note); err != nil {
			return err
		}
	}
	return nil
}
