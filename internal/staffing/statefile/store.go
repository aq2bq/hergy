package statefile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/rexclient/rexid"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	atomicfile "github.com/aq2bq/hergy/internal/statefile"
)

// Store keeps launch registrations and the relations between them.
type Store struct {
	dir           string
	newGeneration func() string
	newInvocation func() string
}

// Open selects this machine's state directory using XDG's absolute-path rule.
func Open() (Store, error) {
	dir, err := atomicfile.DefaultDir()
	if err != nil {
		return Store{}, err
	}
	return At(filepath.Join(dir, "teams")), nil
}

// At selects the directory of team registrations, principally for tests.
func At(dir string) Store { return AtWithIDs(dir, rand.Text, rand.Text) }

// AtWithIDs selects the state directory and supplies the IDs generated when
// registering a launch and staging an invocation.
func AtWithIDs(dir string, newGeneration, newInvocation func() string) Store {
	return Store{dir: dir, newGeneration: newGeneration, newInvocation: newInvocation}
}

// Path is the one JSON file for a checked team instance name.
func (s Store) Path(name domainname.InstanceName) string {
	return filepath.Join(s.dir, name.String()+".json")
}

// Begin replaces the recorded run. Production starts use Reserve.
func (s Store) Begin(teamInstance domainname.InstanceName, launch LaunchInputs) (staffing.LaunchRef, error) {
	return s.begin(teamInstance, launch, nil, staffing.LaunchDown{})
}

// ErrReserved reports contention for a team instance name.
var ErrReserved = errors.New("team already reserved")

// Reserve claims a team instance name and rechecks under the write lock that the
// observation covers every pane of the previous launch.
func (s Store) Reserve(teamInstance domainname.InstanceName, launch LaunchInputs, previous staffing.LaunchRef, result staffing.LaunchDown) (staffing.LaunchRef, error) {
	return s.begin(teamInstance, launch, &previous, result)
}

func (s Store) begin(teamInstance domainname.InstanceName, launch LaunchInputs, previous *staffing.LaunchRef, result staffing.LaunchDown) (staffing.LaunchRef, error) {
	if _, err := rexid.ParseSession(launch.Workspace.ID); err != nil {
		return "", err
	}
	var generation staffing.LaunchRef
	err := s.locked(teamInstance, func() error {
		if previous != nil {
			current, _, err := s.Read(teamInstance)
			if err != nil {
				return err
			}
			if current.Generation() != *previous || current.model != nil && !current.model.CanUpWithInstanceName(result) {
				return ErrReserved
			}
		}
		generation = staffing.LaunchRef(s.newGeneration())
		reg := staffing.Registration{
			Ref: generation, Instance: teamInstance.String(), Template: launch.Template.String(),
			Place: staffing.LaunchPlace{Project: launch.Project.String(), Layer: string(launch.Layer),
				TeamYAML: launch.TeamYAML.String(), Workspace: staffing.Workspace(launch.Workspace)},
			StartedAt: launch.StartedAt, Executable: launch.Executable, Lang: launch.Lang, Reserved: previous != nil,
		}
		for _, slot := range launch.Workers {
			reg.WorkerProfilesAtLaunch = append(reg.WorkerProfilesAtLaunch, staffing.WorkerProfileAtLaunch(slot))
		}
		return s.writeLaunch(teamInstance, staffing.Restore(reg))
	})
	if err != nil {
		return "", err
	}
	return generation, nil
}

// Publish marks the reserved run as placed.
func (s Store) Publish(teamInstance domainname.InstanceName, generation staffing.LaunchRef) error {
	return s.update(teamInstance, generation, (*staffing.Launch).Publish)
}

// PublishStartup records the up outcome in the same write that publishes the run.
func (s Store) PublishStartup(teamInstance domainname.InstanceName, generation staffing.LaunchRef, result staffing.StartupResult) error {
	return s.update(teamInstance, generation, func(l *staffing.Launch) {
		l.RecordStartup(result)
		l.Publish()
	})
}

// Read returns this run, or false when it is absent. A malformed file is an error.
func (s Store) Read(name domainname.InstanceName) (Reading, bool, error) {
	return s.read(name, Reading{})
}

// ReadLaunch returns current domain facts without retaining the file version.
func (s Store) ReadLaunch(name domainname.InstanceName) (*staffing.Launch, bool, error) {
	current, exists, err := s.Read(name)
	return current.model, exists, err
}

func (s Store) read(name domainname.InstanceName, cached Reading) (Reading, bool, error) {
	if _, err := domainname.ParseInstanceName(name.String()); err != nil {
		return Reading{}, false, err
	}
	file, err := os.Open(s.Path(name)) //nolint:gosec // G703: the name was validated above and the directory is configured state.
	if errors.Is(err, fs.ErrNotExist) {
		return Reading{}, false, nil
	}
	if err != nil {
		return Reading{}, false, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return Reading{}, false, err
	}
	if source.SameVersion(info, cached.file) {
		return cached, true, nil
	}
	raw, err := io.ReadAll(file)
	if err != nil {
		return Reading{}, false, err
	}
	model, active, err := Read(raw)
	if err != nil {
		return Reading{}, false, err
	}
	data := Project(model.Registration())
	if data.Instance != name.String() {
		return Reading{}, false, fmt.Errorf("%s: team name does not match", s.Path(name))
	}
	location, err := readLaunchLocation(model)
	if err != nil {
		return Reading{}, false, err
	}
	if !active {
		return Reading{}, false, nil
	}
	if _, err := rexid.ParseSession(data.Workspace.ID); err != nil {
		return Reading{}, false, fmt.Errorf("%s: %w", s.Path(name), err)
	}
	if err := validateRexAttempts(data); err != nil {
		return Reading{}, false, err
	}
	return Reading{model: model, file: info, location: location}, true, nil
}

// launchLocation keeps path resolution tied to the file version read.
type launchLocation struct {
	template          domainname.TemplateName
	project, teamYAML domainplace.Project
}

func readLaunchLocation(model *staffing.Launch) (launchLocation, error) {
	location := model.Location()
	def, err := domainname.ParseTemplateName(model.Template())
	if err != nil {
		return launchLocation{}, err
	}
	project, err := launchPath(location.Project)
	if err != nil {
		return launchLocation{}, err
	}
	path, err := launchPath(location.TeamYAML)
	if err != nil {
		return launchLocation{}, err
	}
	return launchLocation{template: def, project: project, teamYAML: path}, nil
}

func launchPath(path string) (domainplace.Project, error) {
	if !filepath.IsAbs(path) {
		return domainplace.Project{}, fmt.Errorf("%s: expected absolute path", path)
	}
	return domainplace.NewProject(path)
}

// SameFile reports whether the observation still names the published registration.
func (s Store) SameFile(state Reading) bool {
	current, err := os.Stat(s.Path(state.Name()))
	return err == nil && source.SameVersion(current, state.file)
}

// List reads current team instances in filename order. Lock files are in a subdirectory.
func (s Store) List() ([]Reading, error) {
	return s.list(s.Read)
}

func (s Store) list(read func(domainname.InstanceName) (Reading, bool, error)) ([]Reading, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Reading, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name, err := domainname.ParseInstanceName(strings.TrimSuffix(entry.Name(), ".json"))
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
func (s Store) Receive(name domainname.InstanceName, generation staffing.LaunchRef, receipts []Receipt) error {
	return s.receive(name, generation, receipts, staffing.PromptInitial)
}

// Resend records a received body while retaining the process that is still running.
// A member without a previous receipt has unknown process fingerprints.
func (s Store) Resend(name domainname.InstanceName, generation staffing.LaunchRef, receipts []Receipt) error {
	return s.receive(name, generation, receipts, staffing.PromptResend)
}

func (s Store) receive(name domainname.InstanceName, generation staffing.LaunchRef, receipts []Receipt, process staffing.PromptOperation) error {
	if len(receipts) == 0 {
		return nil
	}
	received := make([]staffing.Receipt, 0, len(receipts))
	for _, receipt := range receipts {
		received = append(received, ToReceipt(receipt))
	}
	return s.update(name, generation, func(l *staffing.Launch) { l.Receive(received, process) })
}

// Hire records one worker without changing the team instance's receipts.
func (s Store) Hire(name domainname.InstanceName, generation staffing.LaunchRef, worker Worker) error {
	return s.update(name, generation, func(l *staffing.Launch) { l.Hire(staffing.Hire(worker)) })
}

// RemoveWorker ends only this worker's membership.
func (s Store) RemoveWorker(name domainname.InstanceName, generation staffing.LaunchRef, worker string) error {
	return s.update(name, generation, func(l *staffing.Launch) { l.RemoveHire(worker) })
}

// End removes the team instance's state after its panes have been closed.
func (s Store) End(name domainname.InstanceName) error {
	return s.locked(name, func() error {
		err := os.Remove(s.Path(name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func (s Store) update(name domainname.InstanceName, generation staffing.LaunchRef, change func(*staffing.Launch)) error {
	return s.locked(name, func() error {
		state, exists, err := s.Read(name)
		if err != nil || !exists {
			return err
		}
		if generation == "" || state.Generation() != generation {
			return nil
		}
		change(state.model)
		return s.writeLaunch(name, state.model)
	})
}

func (s Store) writeLaunch(name domainname.InstanceName, l *staffing.Launch) error {
	return s.write(name, FromLaunch(l))
}

func (s Store) write(name domainname.InstanceName, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.Path(name), ".team-*", append(raw, '\n'))
}

// EndGeneration removes only the specified generation.
func (s Store) EndGeneration(teamInstance domainname.InstanceName, generation staffing.LaunchRef) error {
	return s.WithGeneration(teamInstance, generation, func(Reading) error { return os.Remove(s.Path(teamInstance)) })
}

// WithGeneration holds the name's lock while using generation-sensitive data.
func (s Store) WithGeneration(teamInstance domainname.InstanceName, generation staffing.LaunchRef, fn func(Reading) error) error {
	return s.locked(teamInstance, func() error {
		state, exists, err := s.Read(teamInstance)
		if err != nil || !exists || state.Generation() != generation {
			return err
		}
		return fn(state)
	})
}

// FinishResult describes the surviving counterparts and any relation cleanup error.
type FinishResult struct {
	Counterparts []staffing.Counterpart
	RelationErr  error
}

// Finish runs cleanup and removes the matching generation under its lock.
func (s Store) Finish(teamInstance domainname.InstanceName, generation staffing.LaunchRef, outcome staffing.LaunchDown, cleanup func() error) (FinishResult, error) {
	var result FinishResult
	err := s.WithGeneration(teamInstance, generation, func(current Reading) error {
		if !current.model.CanFinishDown(outcome) {
			return ErrRunChanged
		}
		cleanupErr := cleanup()
		result.Counterparts, result.RelationErr = s.retireRelations(current.Run())
		return errors.Join(cleanupErr, os.Remove(s.Path(teamInstance)))
	})
	return result, err
}

// IfUnregistered runs legacy cleanup only while the name has no registration.
func (s Store) IfUnregistered(teamInstance domainname.InstanceName, apply func() error) error {
	return s.locked(teamInstance, func() error {
		_, exists, err := s.Read(teamInstance)
		if err != nil || exists {
			return err
		}
		return apply()
	})
}

// FinishWorkerDown removes only the hire selected by the down plan.
func (s Store) FinishWorkerDown(name domainname.InstanceName, gen staffing.LaunchRef, plan staffing.Down, outcome staffing.LaunchDown) error {
	return s.mutateRex(name, gen, func(l *staffing.Launch) error {
		if !l.CanFinishWorkerDown(plan, outcome) {
			return ErrRunChanged
		}
		return l.FinishWorkerDown(plan)
	})
}
