package ops

import (
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/ops/internal/screenlog"
	"github.com/aq2bq/hergy/internal/ops/internal/sessionlog"
)

func openSessionLog() (sessionlog.Log, error) {
	dir, err := screenlog.DefaultDir()
	if err != nil {
		return sessionlog.Log{}, err
	}
	return sessionlog.At(filepath.Join(dir, "sessions")), nil
}

func sessionRecorder(run func() sessionlog.Run, now func() time.Time, report func(string)) *sessionlog.Recorder {
	reportError := func(err error) { report(i18n.Tf("session.not_recorded", err)) }
	log, err := openSessionLog()
	if err != nil {
		reportError(err)
		return nil
	}
	return &sessionlog.Recorder{Log: log, Run: run, Now: func() time.Time { return operationTime(now) }, Report: reportError}
}

func startSessionRecorder(r *Resolved, now func() time.Time, observe func(Event)) *sessionlog.Recorder {
	return sessionRecorder(func() sessionlog.Run {
		return sessionlog.Run{Team: r.ModelTeamName(), Generation: r.generation, Project: r.Project}
	}, now, func(text string) { warning(observe, text) })
}
