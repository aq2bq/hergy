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
func Read(path string) (*turntaking.Team, turntaking.LegacyState, error) {
	team, name, legacy, err := readTeam(path)
	if err == nil && team != nil {
		legacy = team.LegacyProjection(name)
	}
	return team, legacy, err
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

func readTeam(path string) (*turntaking.Team, string, turntaking.LegacyState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", turntaking.LegacyState{}, nil
	}
	if err != nil {
		return nil, "", turntaking.LegacyState{}, err
	}
	var header struct {
		Model json.RawMessage `json:"turntaking"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, "", turntaking.LegacyState{}, err
	}
	if len(header.Model) != 0 {
		var checkpoint savedTeam
		if err := json.Unmarshal(header.Model, &checkpoint); err != nil {
			return nil, "", turntaking.LegacyState{}, err
		}
		team, err := restoreCheckpoint(checkpoint.Checkpoint)
		if err != nil {
			return nil, "", turntaking.LegacyState{}, err
		}
		return team, checkpoint.Team, turntaking.LegacyState{}, nil
	}
	var legacy turntaking.LegacyState
	err = json.Unmarshal(raw, &legacy)
	return nil, "", legacy, err
}

// Write publishes both representations together. Only the legacy view is
// read by an older watcher.
func Write(path, name string, team *turntaking.Team) error {
	value := struct {
		turntaking.LegacyState
		Model savedTeam `json:"turntaking"`
	}{team.LegacyProjection(name), savedTeam{Checkpoint: captureCheckpoint(team.Record()), Team: name, RollbackQuestions: rollbackWire(team)}}
	raw, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return statefile.Write(path, append(raw, '\n'))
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
