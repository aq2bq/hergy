package runningstate

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/source"
	domainname "github.com/aq2bq/hergy/internal/staffing/statefile/internal/legacyname"
)

// Store writes one file per team. There is no log replay or backfill.
type Store struct {
	dir           string
	newGeneration func() string
}

// Open selects this machine's state directory using XDG's absolute-path rule.
func Open() (Store, error) {
	root := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return Store{}, err
		}
		root = filepath.Join(home, ".local", "state")
	}
	return At(filepath.Join(root, "hergy", "teams")), nil
}

// At selects an explicit state directory, principally for tests.
func At(dir string) Store { return Store{dir: dir, newGeneration: rand.Text} }

// Path is the one JSON file for a checked team name.
func (s Store) Path(name domainname.TeamName) string {
	return filepath.Join(s.dir, name.String()+".json")
}

// Begin replaces the recorded run. Production starts use Reserve.
func (s Store) Begin(team domainname.TeamName, launch Launch) (Generation, error) {
	return s.begin(team, launch, nil)
}

// ErrReserved reports contention for a team name.
var ErrReserved = errors.New("team already reserved")

// Reserve compares the generation observed before starting and claims the name
// until creation publishes the run or cleanup removes that generation.
func (s Store) Reserve(team domainname.TeamName, launch Launch, previous Generation) (Generation, error) {
	return s.begin(team, launch, &previous)
}

func (s Store) begin(team domainname.TeamName, launch Launch, previous *Generation) (Generation, error) {
	if _, err := rexid.ParseSession(launch.Workspace.ID); err != nil {
		return Generation{}, err
	}
	var generation Generation
	err := s.locked(team, func() error {
		if previous != nil {
			current, _, err := s.Read(team)
			if err != nil {
				return err
			}
			if current.Generation() != *previous || current.data.Reserved {
				return ErrReserved
			}
		}
		generation = Generation{value: s.newGeneration()}
		data := snapshot{Backend: "rex", Reserved: previous != nil, Generation: generation.value, Team: team.String(), Definition: launch.Definition.String(), Project: launch.Project.String(),
			Layer: launch.Layer, TeamYAML: launch.TeamYAML.String(), Workspace: launch.Workspace, StartedAt: launch.StartedAt,
			Executable: launch.Executable, Lang: launch.Lang, WorkerDefinitions: launch.Workers}
		return s.write(team, data)
	})
	if err != nil {
		return Generation{}, err
	}
	return generation, nil
}

// Publish marks the reserved run as placed.
func (s Store) Publish(team domainname.TeamName, generation Generation) error {
	return s.update(team, generation, func(data *snapshot) { data.Reserved = false })
}

// Read returns this run, or false when it is absent. A malformed file is an error.
func (s Store) Read(name domainname.TeamName) (State, bool, error) {
	return s.read(name, State{})
}

func (s Store) read(name domainname.TeamName, cached State) (State, bool, error) {
	if _, err := domainname.ParseTeamName(name.String()); err != nil {
		return State{}, false, err
	}
	file, err := os.Open(s.Path(name))
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return State{}, false, err
	}
	if source.SameVersion(info, cached.file) {
		return cached, true, nil
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return State{}, false, err
	}
	var data snapshot
	if err := json.Unmarshal(raw, &data); err != nil {
		return State{}, false, err
	}
	if data.Team != name.String() {
		return State{}, false, fmt.Errorf("%s: team name does not match", s.Path(name))
	}
	launch, err := readLaunch(data)
	if err != nil {
		return State{}, false, err
	}
	if data.Backend != "rex" {
		return State{}, false, nil
	}
	if _, err := rexid.ParseSession(data.Workspace.ID); err != nil {
		return State{}, false, fmt.Errorf("%s: %w", s.Path(name), err)
	}
	if err := validateRexAttempts(data); err != nil {
		return State{}, false, err
	}
	return State{data: data, file: info, launch: launch}, true, nil
}

func readLaunch(data snapshot) (Launch, error) {
	def, err := domainname.ParseDefinitionName(data.Definition)
	if err != nil {
		return Launch{}, err
	}
	project, err := launchPath(data.Project)
	if err != nil {
		return Launch{}, err
	}
	path, err := launchPath(data.TeamYAML)
	if err != nil {
		return Launch{}, err
	}
	return Launch{Definition: def, Project: project, Layer: data.Layer, TeamYAML: path,
		Workspace: data.Workspace, StartedAt: data.StartedAt, Executable: data.Executable, Lang: data.Lang, Workers: data.WorkerDefinitions}, nil
}

func launchPath(path string) (domainplace.Project, error) {
	if !filepath.IsAbs(path) {
		return domainplace.Project{}, fmt.Errorf("%s: expected absolute path", path)
	}
	return domainplace.NewProject(path)
}

// SameFile reports whether the observation still names the published registration.
func (s Store) SameFile(state State) bool {
	current, err := os.Stat(s.Path(state.Name()))
	return err == nil && source.SameVersion(current, state.file)
}

// List reads current teams in filename order. Lock files are in a subdirectory.
func (s Store) List() ([]State, error) {
	return s.list(s.Read)
}

func (s Store) list(read func(domainname.TeamName) (State, bool, error)) ([]State, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]State, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name, err := domainname.ParseTeamName(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		state, exists, err := read(name)
		if err != nil {
			return nil, err
		}
		if exists {
			out = append(out, state)
		}
	}
	return out, nil
}

// Receive records a confirmed body in a newly created pane: both process
// fingerprints are the values the pane and agent were actually created with.
func (s Store) Receive(name domainname.TeamName, generation Generation, receipts []Receipt) error {
	return s.receive(name, generation, receipts, newPane)
}

// Restart records a confirmed body after starting an agent in an existing pane.
// The start changes, while the pane's environment stays as it was.
func (s Store) Restart(name domainname.TeamName, generation Generation, receipts []Receipt) error {
	return s.receive(name, generation, receipts, newStart)
}

// Resend records a received body while retaining the process that is still running.
// A member without a previous receipt has unknown process fingerprints.
func (s Store) Resend(name domainname.TeamName, generation Generation, receipts []Receipt) error {
	return s.receive(name, generation, receipts, sameProcess)
}

type receiptProcess uint8

const (
	newPane receiptProcess = iota
	newStart
	sameProcess
)

func (s Store) receive(name domainname.TeamName, generation Generation, receipts []Receipt, process receiptProcess) error {
	if len(receipts) == 0 {
		return nil
	}
	return s.update(name, generation, func(data *snapshot) {
		for _, receipt := range receipts {
			index := slices.IndexFunc(data.Members, func(member Receipt) bool { return member.Name == receipt.Name })
			var previous Receipt
			if index >= 0 {
				previous = data.Members[index]
			}
			if process != newPane {
				receipt.Env = previous.Env
			}
			if process == sameProcess {
				receipt.Start = previous.Start
			}
			if index < 0 {
				data.Members = append(data.Members, receipt)
			} else {
				data.Members[index] = receipt
			}
		}
	})
}

// Hire adds or replaces one worker without changing the team's receipts.
func (s Store) Hire(name domainname.TeamName, generation Generation, worker Worker) error {
	return s.update(name, generation, func(data *snapshot) {
		index := slices.IndexFunc(data.Workers, func(old Worker) bool { return old.Name == worker.Name })
		if index < 0 {
			data.Workers = append(data.Workers, worker)
		} else {
			data.Workers[index] = worker
		}
	})
}

// RemoveWorker ends only this worker's membership.
func (s Store) RemoveWorker(name domainname.TeamName, generation Generation, worker string) error {
	return s.update(name, generation, func(data *snapshot) {
		data.Workers = slices.DeleteFunc(data.Workers, func(old Worker) bool { return old.Name == worker })
		delete(data.RexAttempts, worker)
	})
}

// End removes the team's state after its panes have been closed.
func (s Store) End(name domainname.TeamName) error {
	return s.locked(name, func() error {
		err := os.Remove(s.Path(name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func (s Store) update(name domainname.TeamName, generation Generation, change func(*snapshot)) error {
	return s.locked(name, func() error {
		state, exists, err := s.Read(name)
		if err != nil || !exists {
			return err
		}
		if generation.value == "" || state.data.Generation != generation.value {
			return nil
		}
		change(&state.data)
		return s.write(name, state.data)
	})
}

func (s Store) write(name domainname.TeamName, data snapshot) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".team-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path(name))
}

// EndGeneration removes only the specified generation.
func (s Store) EndGeneration(team domainname.TeamName, generation Generation) error {
	return s.WithGeneration(team, generation, func(State) error { return os.Remove(s.Path(team)) })
}

// WithGeneration holds the name's lock while using generation-sensitive data.
func (s Store) WithGeneration(team domainname.TeamName, generation Generation, fn func(State) error) error {
	return s.locked(team, func() error {
		state, exists, err := s.Read(team)
		if err != nil || !exists || state.Generation() != generation {
			return err
		}
		return fn(state)
	})
}

// Finish runs cleanup and removes the matching generation under its lock.
func (s Store) Finish(team domainname.TeamName, generation Generation, cleanup func() error) error {
	return s.WithGeneration(team, generation, func(State) error {
		return errors.Join(cleanup(), os.Remove(s.Path(team)))
	})
}

// IfUnregistered runs legacy cleanup only while the name has no registration.
func (s Store) IfUnregistered(team domainname.TeamName, apply func() error) error {
	return s.locked(team, func() error {
		_, exists, err := s.Read(team)
		if err != nil || exists {
			return err
		}
		return apply()
	})
}
