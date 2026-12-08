package sessionlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

// History holds the runs in the order they first appeared. Unassigned
// damage prevents relying on any run in that log.
type History struct {
	Team       domainname.TeamName
	Runs       []ArchivedRun
	Unassigned bool
}

// ArchivedRun holds observations for a single generation.
type ArchivedRun struct {
	Generation string
	Records    []Record
	Damaged    bool
}

// Teams lists the checked team names with a regular history file.
func (l Log) Teams() ([]domainname.TeamName, error) {
	entries, err := os.ReadDir(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var teams []domainname.TeamName
	for _, entry := range entries {
		raw, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if name, err := domainname.ParseTeamName(raw); err == nil {
			teams = append(teams, name)
		}
	}
	return teams, nil
}

// History reads one line at a time so a damaged run does not obscure an
// intact run. The recorder's strict Read still rejects damaged input.
func (l Log) History(team domainname.TeamName) (History, error) {
	out := History{Team: team}
	indices := make(map[string]int)
	path, err := l.path(team)
	if err != nil {
		return out, err
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer func() { _ = f.Close() }()
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			out.add(indices, line)
		}
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
	}
}

func (h *History) add(indices map[string]int, line []byte) {
	var record Record
	if json.Unmarshal(line, &record) == nil && record.Team == h.Team.String() && record.Generation != "" && validPhase(record.Phase) {
		run := h.run(indices, record.Generation)
		run.Records = append(run.Records, record)
		return
	}
	// The envelope can still be decoded when a field like the timestamp is
	// malformed. Keep other generations available in that case.
	var header struct {
		Team       string `json:"team"`
		Generation string `json:"generation"`
	}
	if json.Unmarshal(line, &header) == nil && header.Team == h.Team.String() && header.Generation != "" {
		h.run(indices, header.Generation).Damaged = true
		return
	}
	h.Unassigned = true
}

func (h *History) run(indices map[string]int, generation string) *ArchivedRun {
	if i, ok := indices[generation]; ok {
		return &h.Runs[i]
	}
	i := len(h.Runs)
	indices[generation] = i
	h.Runs = append(h.Runs, ArchivedRun{Generation: generation})
	return &h.Runs[i]
}

func validPhase(phase Phase) bool {
	switch phase {
	case Began, Started, Closing, CloseFailed:
		return true
	default:
		return false
	}
}

// SessionID identifies the native record. Different observations can report
// the same record through different integration sources.
type SessionID struct {
	Agent string
	Kind  string
	Value string
}

// SessionID returns a validated reference to the observed native record.
func (r Record) SessionID() (SessionID, bool) {
	ref := r.Reference
	if ref == nil || ref.Source == "" || ref.Agent != r.Kind || ref.Kind == "" || ref.Value == "" {
		return SessionID{}, false
	}
	return SessionID{Agent: ref.Agent, Kind: ref.Kind, Value: ref.Value}, true
}
