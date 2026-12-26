// Package sessionlog retains the native sessions observed for each team run.
package sessionlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Run identifies the Staffing launch described by a team history.
type Run struct {
	Instance   domainname.InstanceName
	Generation staffing.LaunchRef
	Project    domainplace.Project
}

// Phase identifies the point in a team or agent's lifetime that was recorded.
type Phase string

// Phases distinguish the creation of a run, a start, and a close attempt.
const (
	Began       Phase = "began"
	Booted      Phase = "booted"
	Starting    Phase = "starting"
	Started     Phase = "started"
	Observed    Phase = "observed"
	Gone        Phase = "gone"
	Closing     Phase = "closing"
	CloseFailed Phase = "close_failed"
)

type reference struct {
	Source string `json:"source"`
	Agent  string `json:"agent"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
}

// Record is one observation of a team run or one of its native sessions.
type Record struct {
	Instance        string               `json:"team"`
	Generation      string               `json:"generation"`
	Project         string               `json:"project"`
	Phase           Phase                `json:"phase"`
	At              time.Time            `json:"at"`
	RequestedAt     *time.Time           `json:"requested_at,omitempty"`
	Name            string               `json:"name,omitempty"`
	Agent           string               `json:"herdr,omitempty"`
	Pane            domainname.PaneID    `json:"pane,omitempty"`
	Worker          bool                 `json:"worker,omitempty"`
	Kind            string               `json:"kind,omitempty"`
	Reference       *reference           `json:"reference,omitempty"`
	ResumeReference *SessionID           `json:"resume_reference,omitempty"`
	PlannedResume   map[string]SessionID `json:"planned_resume,omitempty"`
	Reason          Reason               `json:"-"`
	unknownReason   string
}

// Log stores each team's history separately from its current running state.
type Log struct{ dir string }

// At selects the directory containing the team's history files.
func At(dir string) Log { return Log{dir: dir} }

func (l Log) path(team domainname.InstanceName) (string, error) {
	if _, err := domainname.ParseInstanceName(team.String()); err != nil {
		return "", err
	}
	return filepath.Join(l.dir, team.String()+".jsonl"), nil
}

func (l Log) append(team domainname.InstanceName, record Record) error {
	return l.update(team, true, func(f *os.File) error { return writeRecord(f, record) })
}

func writeRecord(f *os.File, record Record) error {
	if record.Phase != Starting && record.Phase != Started {
		record.ResumeReference = nil
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return err
}

// update serializes writes and lets the watcher verify its reading under the
// same lock. The append-only history keeps the same inode for a team.
func (l Log) update(team domainname.InstanceName, create bool, change func(*os.File) error) (err error) {
	path, err := l.path(team)
	if err != nil {
		return err
	}
	flags := os.O_RDWR | os.O_APPEND
	if create {
		if err := os.MkdirAll(l.dir, 0o700); err != nil {
			return err
		}
		flags |= os.O_CREATE
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := lock(f); err != nil {
		return err
	}
	return change(f)
}

// Read returns the records in append order. Added JSON fields are optional
// for readers of either older or newer records.
func (l Log) Read(team domainname.InstanceName) ([]Record, error) {
	path, err := l.path(team)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return readRecords(f, team)
}

func readRecords(f *os.File, team domainname.InstanceName) ([]Record, error) {
	decoder := json.NewDecoder(f)
	var records []Record
	for {
		var record Record
		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			return records, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%s: record %d: %w", f.Name(), len(records)+1, err)
		}
		if record.Instance != team.String() || record.Generation == "" {
			return nil, fmt.Errorf("%s: record %d has an invalid run", f.Name(), len(records)+1)
		}
		records = append(records, record)
	}
}
