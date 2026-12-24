package staffing

// ChangeKind identifies an Apply difference from the member's last receipt.
type ChangeKind string

// The spellings are also the Apply output keys.
const (
	NoPromptReceipt      ChangeKind = "no_record"
	PromptChanged        ChangeKind = "prompt"
	RosterChanged        ChangeKind = "roster"
	TemplateChanged      ChangeKind = "template"
	TurnChanged          ChangeKind = "turn"
	WorkerChanged        ChangeKind = "worker"
	WorkerProfileChanged ChangeKind = "worker_profile"
	DocumentChanged      ChangeKind = "document"
	StartChanged         ChangeKind = "start"
	EnvironmentChanged   ChangeKind = "env"
)

// WorkerProfileReading identifies the configured worker and its current profile.
type WorkerProfileReading struct {
	From, Purpose, Profile, Start, Env string
}

// ChangedWorkerProfiles reports which configured workers would use a profile
// different from the launch's recorded choice. A worker with no recorded
// profile has no baseline for this comparison.
func (l *Launch) ChangedWorkerProfiles(current []WorkerProfileReading) []string {
	if l == nil || len(l.registration.WorkerProfilesAtLaunch) == 0 {
		return nil
	}
	before := make(map[string]WorkerProfileAtLaunch, len(l.registration.WorkerProfilesAtLaunch))
	for _, worker := range l.registration.WorkerProfilesAtLaunch {
		before[worker.From+"/"+worker.Purpose] = worker
	}
	var changed []string
	for _, worker := range current {
		if was, ok := before[worker.From+"/"+worker.Purpose]; ok &&
			!was.matches(worker.Profile, worker.Start, worker.Env) {
			changed = append(changed, worker.Purpose)
		}
	}
	return changed
}
