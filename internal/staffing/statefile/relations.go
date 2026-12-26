package statefile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
	atomicfile "github.com/aq2bq/hergy/internal/statefile"
)

type savedRelation struct {
	Kind staffing.RelationKind `json:"kind"`
	A    savedRun              `json:"a"`
	B    savedRun              `json:"b"`
}

type savedRun struct {
	Instance string             `json:"instance"`
	Launch   staffing.LaunchRef `json:"launch"`
}

// RelationsPath is the file that publishes changes to the live relations.
func (s Store) RelationsPath() string { return filepath.Join(filepath.Dir(s.dir), "relations.json") }

// Run is the launch identity used by the relations model.
func (s Reading) Run() staffing.Run {
	return staffing.Run{Instance: s.Name().String(), Launch: s.Generation()}
}

// Caller finds the registration owning a pane, including a hired worker or a
// pane awaiting replacement cleanup. An empty reading denotes a human caller.
func (s Store) Caller(pane staffing.PaneRef) (Reading, error) {
	if pane == "" {
		return Reading{}, nil
	}
	runs, err := s.List()
	if err != nil {
		return Reading{}, err
	}
	for _, run := range runs {
		if slices.Contains(run.model.PlanDown().Panes(), pane) {
			return run, nil
		}
	}
	return Reading{}, nil
}

// Relations reads one complete snapshot and filters it against current registrations.
func (s Store) Relations() (staffing.Relations, error) {
	active, _, err := s.readRelations()
	return active, err
}

func (s Store) readRelations() (staffing.Relations, bool, error) {
	var active staffing.Relations
	path := s.RelationsPath()
	raw, err := os.ReadFile(path) //nolint:gosec // G703: a fixed file name in the configured state directory.
	if errors.Is(err, fs.ErrNotExist) {
		return active, false, nil
	}
	if err != nil {
		return active, false, err
	}
	var saved []savedRelation
	if err := json.Unmarshal(raw, &saved); err != nil {
		return active, false, fmt.Errorf("%s: %w", path, err)
	}
	if saved == nil {
		return active, false, fmt.Errorf("%s: expected an array of relations", path)
	}

	current := make(map[string]staffing.LaunchRef)
	var stale []staffing.Run
	var all staffing.Relations
	for _, row := range saved {
		relation := staffing.Relation{Kind: row.Kind, A: staffing.Run(row.A), B: staffing.Run(row.B)}
		for _, run := range []staffing.Run{relation.A, relation.B} {
			team, err := name.ParseInstanceName(run.Instance)
			if err != nil {
				return active, false, fmt.Errorf("%s: %w", path, err)
			}
			if run.Launch == "" {
				return active, false, fmt.Errorf("%s: missing launch for %s", path, run.Instance)
			}
			gen, read := current[run.Instance]
			if !read {
				reg, _, err := s.Read(team)
				if err != nil {
					return active, false, fmt.Errorf("read registration for %s: %w", team, err)
				}
				gen = reg.Generation()
				current[run.Instance] = gen
			}
			if run.Launch != gen {
				stale = append(stale, run)
			}
		}
		if err := all.Link(relation); err != nil {
			return active, false, fmt.Errorf("%s: %w", path, err)
		}
	}
	for _, run := range stale {
		all.Retire(run)
	}
	return all, len(stale) > 0, nil
}

// Link adds a relation if both observed launches are still registered and published.
func (s Store) Link(relation staffing.Relation) error {
	return s.changeRelation(relation.A, relation.B, false, func(relations *staffing.Relations) error {
		return relations.Link(relation)
	})
}

// Unlink removes the relation between two still-registered, published launches.
func (s Store) Unlink(a, b staffing.Run) error {
	return s.changeRelation(a, b, false, func(relations *staffing.Relations) error {
		return relations.Unlink(a, b)
	})
}

// LinkParentForStartup links a published parent to a child reserved by up.
func (s Store) LinkParentForStartup(parent, child staffing.Run) error {
	return s.changeRelation(parent, child, true, func(relations *staffing.Relations) error {
		return relations.Link(staffing.Relation{Kind: staffing.ParentChild, A: parent, B: child})
	})
}

// RetireStartupRelations removes links made before publishing a failed start.
func (s Store) RetireStartupRelations(team name.InstanceName, generation staffing.LaunchRef) error {
	return s.WithGeneration(team, generation, func(current Reading) error {
		_, err := s.retireRelations(current.Run())
		return err
	})
}

func (s Store) changeRelation(a, b staffing.Run, reservedB bool, change func(*staffing.Relations) error) error {
	aName, err := name.ParseInstanceName(a.Instance)
	if err != nil {
		return err
	}
	bName, err := name.ParseInstanceName(b.Instance)
	if err != nil {
		return err
	}
	first, second := aName, bName
	if second.String() < first.String() {
		first, second = second, first
	}
	apply := func() error {
		if err := s.requireRun(aName, a, false); err != nil {
			return err
		}
		if err := s.requireRun(bName, b, reservedB); err != nil {
			return err
		}
		return s.updateRelations(change)
	}
	return s.locked(first, func() error {
		if first == second {
			return apply()
		}
		return s.locked(second, apply)
	})
}

func (s Store) requireRun(team name.InstanceName, run staffing.Run, reserved bool) error {
	reg, exists, err := s.Read(team)
	if err != nil {
		return err
	}
	if !exists || reg.Generation() != run.Launch || reg.model.Reserved() != reserved {
		return staffing.LinkRefusal{Reason: staffing.RunNotLive, Run: run}
	}
	return nil
}

// retireRelations runs while Finish holds the retiring launch's name lock.
func (s Store) retireRelations(run staffing.Run) ([]staffing.Counterpart, error) {
	var counterparts []staffing.Counterpart
	err := s.updateRelations(func(relations *staffing.Relations) error {
		counterparts = relations.Of(run)
		relations.Retire(run)
		return nil
	})
	return counterparts, err
}

func (s Store) updateRelations(change func(*staffing.Relations) error) error {
	lock, err := atomicfile.Lock(filepath.Join(filepath.Dir(s.dir), "relations.lock"))
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	active, stale, err := s.readRelations()
	if err != nil {
		return err
	}
	before := active.All()
	if err := change(&active); err != nil {
		return err
	}
	after := active.All()
	if !stale && slices.Equal(before, after) {
		return nil
	}
	return s.writeRelations(after)
}

func (s Store) writeRelations(relations []staffing.Relation) error {
	rows := make([]savedRelation, 0, len(relations))
	for _, relation := range relations {
		rows = append(rows, savedRelation{Kind: relation.Kind, A: savedRun(relation.A), B: savedRun(relation.B)})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.RelationsPath(), ".relations-*", append(raw, '\n'))
}
