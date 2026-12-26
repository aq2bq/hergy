package sessionlog

import (
	"errors"
	"os"
	"slices"

	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
)

// LiveAgent is an agent assigned to this team instance by its tab, including workers.
type LiveAgent struct {
	Agent  rexadapter.Agent
	Worker bool
}

// Watch takes one live reading and records changes to the current attempts.
// The reading also feeds the turn watcher, even if the log is unavailable.
func (r Recorder) Watch(read func() ([]LiveAgent, bool)) {
	run := r.Run()
	if run.Generation.String() == "" {
		read()
		return
	}
	path, err := r.Log.path(run.Instance)
	if err != nil {
		read()
		r.Report(err)
		return
	}
	before, err := os.Stat(path)
	agents, ok := read()
	if err == nil && ok {
		err = r.recordWatch(run, before, agents)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		r.Report(err)
	}
}

func (r Recorder) recordWatch(run Run, before os.FileInfo, agents []LiveAgent) error {
	at := r.Now()
	return r.Log.update(run.Instance, false, func(file *os.File) error {
		after, err := file.Stat()
		if err != nil {
			return err
		}
		// A launch may replace the agent in place while Agent is being read.
		// Discard this snapshot if the append-only log changed in that interval.
		if !os.SameFile(before, after) || before.Size() != after.Size() {
			return nil
		}
		history, err := readHistory(file, run.Instance)
		if err != nil {
			return err
		}
		generation := run.Generation.String()
		index := slices.IndexFunc(history.Runs, func(run ArchivedRun) bool { return run.Generation == generation })
		if index < 0 || len(history.Unassigned) != 0 || len(history.Runs[index].Damaged) != 0 {
			return nil
		}
		for _, attempt := range Attempts(history.Runs[index].Records, generation) {
			if observation, ok := watchObservation(attempt, agents); ok {
				observation.At = at
				if err := writeRecord(file, observation); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func watchObservation(attempt Attempt, agents []LiveAgent) (Record, bool) {
	if !attempt.canObserveLive() {
		return Record{}, false
	}
	record := attempt.Start
	for _, live := range agents {
		if live.Worker == record.Worker && record.matchesAgent(live.Agent) {
			observed := record.withSession(live.Agent)
			id, valid := observed.SessionID()
			if !valid || id == lastReference(attempt.Observations) {
				return Record{}, false
			}
			observed.Phase = Observed
			return observed, true
		}
	}
	record.Phase, record.Reference, record.Reason = Gone, nil, NoReason
	return record, true
}

func lastReference(observations []Record) SessionID {
	for _, record := range slices.Backward(observations) {
		if id, ok := record.SessionID(); ok {
			return id
		}
	}
	return SessionID{}
}
