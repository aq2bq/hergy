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

// History holds the runs in the order they first appeared. Damaged lines
// without a known or adjacent generation are recorded as Unassigned.
type History struct {
	Instance   domainname.InstanceName
	Runs       []ArchivedRun
	Unassigned []SessionID
}

// ArchivedRun holds observations for a single generation.
type ArchivedRun struct {
	Generation string
	Records    []Record
	Damaged    []SessionID
}

// Instances lists the checked team instance names with a regular history file.
func (l Log) Instances() ([]domainname.InstanceName, error) {
	entries, err := os.ReadDir(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var teamInstances []domainname.InstanceName
	for _, entry := range entries {
		raw, ok := strings.CutSuffix(entry.Name(), ".jsonl")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		if name, err := domainname.ParseInstanceName(raw); err == nil {
			teamInstances = append(teamInstances, name)
		}
	}
	return teamInstances, nil
}

// History reads one line at a time so a damaged run does not obscure an
// intact run. The recorder's strict Read still rejects damaged input.
func (l Log) History(teamInstance domainname.InstanceName) (History, error) {
	path, err := l.path(teamInstance)
	if err != nil {
		return History{Instance: teamInstance}, err
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return History{Instance: teamInstance}, nil
	}
	if err != nil {
		return History{Instance: teamInstance}, err
	}
	defer func() { _ = f.Close() }()
	return readHistory(f, teamInstance)
}

func readHistory(f *os.File, teamInstance domainname.InstanceName) (History, error) {
	h := historyReader{History: History{Instance: teamInstance}, indices: make(map[string]int)}
	reader := bufio.NewReader(f)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			h.add(line)
		}
		if errors.Is(err, io.EOF) {
			h.assignUnreadable("")
			return h.History, nil
		}
		if err != nil {
			return h.History, err
		}
	}
}

type historyReader struct {
	History
	indices map[string]int
	before  string
	pending bool
}

func (h *historyReader) add(line []byte) {
	var record Record
	if json.Unmarshal(line, &record) == nil && record.Instance == h.Instance.String() && record.Generation != "" && validPhase(record.Phase) {
		if record.Reason == unknownReason && record.unknownReason == "herdr_error" {
			record.Reason = AgentReadError
		}
		h.assignUnreadable(record.Generation)
		run := h.run(record.Generation)
		run.Records = append(run.Records, record)
		h.before = record.Generation
		return
	}

	teamInstance, generation, id := damagedFields(line)
	switch {
	case teamInstance == h.Instance.String() && generation != "":
		run := h.run(generation)
		run.Damaged = append(run.Damaged, id)
	case id != (SessionID{}):
		h.Unassigned = append(h.Unassigned, id)
	default:
		h.pending = true
	}
}

// assignUnreadable attaches damage between readable lines to both possible
// generations. A tail has only the preceding generation.
func (h *historyReader) assignUnreadable(after string) {
	if !h.pending {
		return
	}
	h.pending = false
	if h.before == "" && after == "" {
		h.Unassigned = append(h.Unassigned, SessionID{})
		return
	}
	if h.before != "" {
		run := h.run(h.before)
		run.Damaged = append(run.Damaged, SessionID{})
	}
	if after != "" && after != h.before {
		run := h.run(after)
		run.Damaged = append(run.Damaged, SessionID{})
	}
}

// damagedFields recovers complete identity fields even if an unrelated
// value is invalid or the line ends partway through the object.
func damagedFields(line []byte) (teamInstance, generation string, id SessionID) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if opening, err := dec.Token(); err != nil || opening != json.Delim('{') {
		return
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			break
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			break
		}
		switch key {
		case "team":
			teamInstance = ""
			_ = json.Unmarshal(raw, &teamInstance)
		case "generation":
			generation = ""
			_ = json.Unmarshal(raw, &generation)
		case "reference":
			id = SessionID{}
			var ref reference
			if json.Unmarshal(raw, &ref) == nil && ref.Agent != "" && ref.Kind != "" && ref.Value != "" {
				id = SessionID{Agent: ref.Agent, Kind: ref.Kind, Value: ref.Value}
			}
		}
	}
	return
}

func (h *historyReader) run(generation string) *ArchivedRun {
	if i, ok := h.indices[generation]; ok {
		return &h.Runs[i]
	}
	i := len(h.Runs)
	h.indices[generation] = i
	h.Runs = append(h.Runs, ArchivedRun{Generation: generation})
	return &h.Runs[i]
}

func validPhase(phase Phase) bool {
	switch phase {
	case Began, Booted, Starting, Started, Observed, Gone, Closing, CloseFailed:
		return true
	default:
		return false
	}
}

// SessionID identifies the native record. Different observations can report
// the same record through different integration sources.
type SessionID struct {
	Agent string `json:"agent"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// SessionID returns a validated reference to the observed native record.
func (r Record) SessionID() (SessionID, bool) {
	ref := r.Reference
	if ref == nil || ref.Source == "" || ref.Agent != r.Kind || ref.Kind == "" || ref.Value == "" {
		return SessionID{}, false
	}
	return SessionID{Agent: ref.Agent, Kind: ref.Kind, Value: ref.Value}, true
}
