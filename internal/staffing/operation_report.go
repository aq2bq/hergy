package staffing

// OperationReport is a fact or outcome a caller can render while an operation runs.
type OperationReport interface{ staffingReport() }

// LaunchNoticeKind identifies one launch milestone.
type LaunchNoticeKind uint8

// Milestones shared by the launch and member operations.
const (
	BootCompleted LaunchNoticeKind = iota + 1
	BootPromptsSubmitted
	WatcherFailed
	WatcherStarted
	WatcherSized
	MemberFocused
	WorkerHired
	MemberPromptSubmitted
	StartupResumed
	MembersRestarted
	MembersAdded
	ResendSuggested
	PromptsResent
)

// LaunchNotice carries the facts of one milestone.
type LaunchNotice struct {
	Kind     LaunchNoticeKind
	Instance string
	Member   string
	Members  []string
	Tab      string
	TabID    string
	Pane     PaneRef
	Rows     int
	Cause    error
}

func (LaunchNotice) staffingReport() {}

// PlacementReport keeps members in execution order within each outcome.
type PlacementReport struct {
	Restarted, Added     []string
	Instance, Tab, TabID string
	SuggestResend        bool
}

// Notices gives the placement summaries in their reporting order.
func (r PlacementReport) Notices() []LaunchNotice {
	var notices []LaunchNotice
	if len(r.Restarted) != 0 {
		notices = append(notices, LaunchNotice{Kind: MembersRestarted, Members: r.Restarted})
	}
	if len(r.Added) != 0 {
		notices = append(notices, LaunchNotice{Kind: MembersAdded, Members: r.Added, Tab: r.Tab, TabID: r.TabID})
		if r.SuggestResend {
			notices = append(notices, LaunchNotice{Kind: ResendSuggested, Instance: r.Instance})
		}
	}
	return notices
}

// Record keeps successful restarts and additions with a confirmed bootstrap.
func (r *PlacementReport) Record(member string, action Action, startErr error, receipt ReceiptResult) {
	if action == Start {
		if receipt == ReceiptConfirmed {
			r.Added = append(r.Added, member)
		}
		return
	}
	if startErr == nil {
		r.Restarted = append(r.Restarted, member)
	}
}

// ResendReport lists recipients in submission order.
type ResendReport struct{ Received []string }

// Notice reports a resend only when at least one member received it.
func (r ResendReport) Notice() (LaunchNotice, bool) {
	if len(r.Received) == 0 {
		return LaunchNotice{}, false
	}
	return LaunchNotice{Kind: PromptsResent, Members: r.Received}, true
}

// Record includes a member once its resend completes without an error.
func (r *ResendReport) Record(member string, err error) {
	if err == nil {
		r.Received = append(r.Received, member)
	}
}

// StartupOperation identifies how the user can continue an interrupted startup.
type StartupOperation uint8

// Startup questions can interrupt up, hire, or refresh.
const (
	StartupUp StartupOperation = iota + 1
	StartupHire
	StartupRefresh
)

// StartupContinuation carries the operation and its original command when needed.
type StartupContinuation struct {
	Operation    StartupOperation
	Instance, Up string
}

// StartupWait identifies the question and where it needs an answer.
type StartupWait struct {
	StartupContinuation
	Member, Kind, Tab, TabID string
	Pane                     PaneRef
}

func (StartupWait) staffingReport() {}

// StartupEnded is an agent exit while waiting for an answer.
type StartupEnded struct {
	StartupContinuation
	Member, Kind string
}

func (e *StartupEnded) Error() string { return "agent exited while waiting for a startup answer" }
