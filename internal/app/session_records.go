package app

import (
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/statefile/sessionlog"
)

func sessionRecorder(run func() sessionlog.Run, now func() time.Time, report func(string)) *sessionlog.Recorder {
	reportError := func(err error) { report(i18n.Tf("session.not_recorded", err)) }
	log, err := sessionlog.Open()
	if err != nil {
		reportError(err)
		return nil
	}
	return &sessionlog.Recorder{Log: log, Run: run, Now: func() time.Time { return operationTime(now) }, Report: reportError}
}

func startSessionRecorder(r *Resolved, now func() time.Time, observe func(Event)) *sessionlog.Recorder {
	return sessionRecorder(func() sessionlog.Run {
		return sessionlog.Run{Instance: r.ModelInstanceName(), Generation: r.generation, Project: r.Project}
	}, now, func(text string) { warning(observe, text) })
}
