// Package statefile stores a team alongside the v0.17 view in one atomic write.
package statefile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

type savedTeam struct {
	Checkpoint
	Team              string                  `json:"team"`
	RollbackQuestions []savedRollbackQuestion `json:"rollback_questions,omitempty"`
}

// Read reads the model if present. The legacy keys are used only when there
// is no model field, including when an old watcher has rewritten the file.
func Read(path string) (*turntaking.Team, LegacyState, error) {
	team, name, legacy, err := readTeam(path)
	if err == nil && team != nil {
		legacy = ProjectLegacy(team, name)
	}
	return team, legacy, err
}

// ReadTeam reads the model or exposes the old facts for a one-time import.
func ReadTeam(path string) (*turntaking.Team, *LegacyState, error) {
	team, _, legacy, err := readTeam(path)
	if err != nil || legacy.Team == "" {
		return team, nil, err
	}
	return team, &legacy, nil
}

// ReadDisplay reads the model's display facts or their legacy equivalents.
// A missing turns file has no display reading.
func ReadDisplay(path string) (*turntaking.DisplayReading, error) {
	team, _, legacy, err := readTeam(path)
	if err != nil {
		return nil, err
	}
	if team != nil {
		display := team.DisplayReading()
		return &display, nil
	}
	if legacy.Team == "" {
		return nil, nil
	}
	display := legacy.DisplayReading()
	return &display, nil
}

func readTeam(path string) (*turntaking.Team, string, LegacyState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", LegacyState{}, nil
	}
	if err != nil {
		return nil, "", LegacyState{}, err
	}
	var header struct {
		Model json.RawMessage `json:"turntaking"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, "", LegacyState{}, err
	}
	if len(header.Model) != 0 {
		var checkpoint savedTeam
		if err := json.Unmarshal(header.Model, &checkpoint); err != nil {
			return nil, "", LegacyState{}, err
		}
		team, err := restoreCheckpoint(checkpoint.Checkpoint)
		if err != nil {
			return nil, "", LegacyState{}, err
		}
		return team, checkpoint.Team, LegacyState{}, nil
	}
	var legacy LegacyState
	err = json.Unmarshal(raw, &legacy)
	return nil, "", legacy, err
}

// Write publishes both representations together. Only the legacy view is
// read by an older watcher.
func Write(path, name string, team *turntaking.Team) error {
	record := team.Record()
	value := struct {
		LegacyState
		Model savedTeam `json:"turntaking"`
	}{projectLegacy(team.DisplayReading(), record, name), savedTeam{Checkpoint: captureCheckpoint(record), Team: name, RollbackQuestions: rollbackWire(team)}}
	return writeTurns(path, value)
}

// WriteLegacy writes only the v0.17 keys for a caller that read a legacy file.
func WriteLegacy(path string, old *LegacyState) error {
	return writeTurns(path, old)
}

func writeTurns(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return statefile.Write(path, ".turns-*", append(raw, '\n'))
}

type savedRollbackQuestion struct {
	Member  string   `json:"member"`
	Reply   string   `json:"reply"`
	Waiting []string `json:"waiting"`
}

func rollbackWire(team *turntaking.Team) []savedRollbackQuestion {
	var rows []savedRollbackQuestion
	for _, question := range team.RollbackQuestions() {
		rows = append(rows, savedRollbackQuestion(question))
	}
	return rows
}
