// Package statefile stores a team instance alongside the v0.17 view in one atomic write.
package statefile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

type savedInstance struct {
	Checkpoint
	Instance          string                  `json:"team"`
	RollbackQuestions []savedRollbackQuestion `json:"rollback_questions,omitempty"`
}

// ReadInstance reads the model or exposes the old facts for a one-time import.
func ReadInstance(path string) (*turntaking.Instance, *LegacyState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var header struct {
		Model json.RawMessage `json:"turntaking"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, nil, err
	}
	if len(header.Model) != 0 {
		var checkpoint savedInstance
		if err := json.Unmarshal(header.Model, &checkpoint); err != nil {
			return nil, nil, err
		}
		teamInstance, err := restoreCheckpoint(checkpoint.Checkpoint)
		return teamInstance, nil, err
	}
	var legacy LegacyState
	if err := json.Unmarshal(raw, &legacy); err != nil || legacy.Instance == "" {
		return nil, nil, err
	}
	return nil, &legacy, nil
}

// ReadDisplay reads the model's display facts or their legacy equivalents.
// A missing turns file has no display reading.
func ReadDisplay(path string) (*turntaking.DisplayReading, error) {
	teamInstance, legacy, err := ReadInstance(path)
	if err != nil {
		return nil, err
	}
	if teamInstance != nil {
		display := teamInstance.DisplayReading()
		return &display, nil
	}
	if legacy == nil {
		return nil, nil
	}
	display := legacy.DisplayReading()
	return &display, nil
}

// Write publishes both representations together. Only the legacy view is
// read by an older watcher.
func Write(path, name string, teamInstance *turntaking.Instance) error {
	record := teamInstance.Record()
	value := struct {
		LegacyState
		Model savedInstance `json:"turntaking"`
	}{projectLegacy(teamInstance.DisplayReading(), record, name), savedInstance{Checkpoint: captureCheckpoint(record), Instance: name, RollbackQuestions: rollbackWire(teamInstance)}}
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

func rollbackWire(teamInstance *turntaking.Instance) []savedRollbackQuestion {
	var rows []savedRollbackQuestion
	for _, question := range teamInstance.RollbackQuestions() {
		rows = append(rows, savedRollbackQuestion(question))
	}
	return rows
}
