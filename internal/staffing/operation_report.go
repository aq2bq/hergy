package staffing

// OperationReport is a fact or outcome a caller can render while an operation runs.
//
//sumtype:decl
type OperationReport interface{ staffingReport() }

type (
	// BootCompleted identifies the instance and tab that finished booting.
	BootCompleted struct{ Instance, TabID string }
	// BootPromptsSubmitted reports that the boot prompts were submitted.
	BootPromptsSubmitted struct{}
	// WatcherFailed reports a failure to start the instance's watcher.
	WatcherFailed struct {
		Instance string
		Cause    error
	}
	// WatcherStarted identifies the pane running the instance's watcher.
	WatcherStarted struct {
		Instance string
		Pane     PaneRef
	}
	// WatcherSized reports how many rows the watcher pane occupies.
	WatcherSized struct {
		Pane PaneRef
		Rows int
	}
	// MemberFocused identifies the member that received focus.
	MemberFocused struct{ Member string }
	// WorkerHired identifies the new worker and its tab.
	WorkerHired struct{ Member, TabID string }
	// MemberPromptSubmitted identifies the member and pane that received a prompt.
	MemberPromptSubmitted struct {
		Member string
		Pane   PaneRef
	}
	// StartupResumed identifies the member whose startup resumed.
	StartupResumed struct{ Member string }
	// MembersRestarted lists the members restarted during placement.
	MembersRestarted struct{ Members []string }
	// MembersAdded lists the members added to the named tab during placement.
	MembersAdded struct {
		Members    []string
		Tab, TabID string
	}
	// ResendSuggested identifies the instance whose members could receive a resend.
	ResendSuggested struct{ Instance string }
	// PromptsResent lists the members that received a resend.
	PromptsResent struct{ Members []string }
)

func (BootCompleted) staffingReport()         {}
func (BootPromptsSubmitted) staffingReport()  {}
func (WatcherFailed) staffingReport()         {}
func (WatcherStarted) staffingReport()        {}
func (WatcherSized) staffingReport()          {}
func (MemberFocused) staffingReport()         {}
func (WorkerHired) staffingReport()           {}
func (MemberPromptSubmitted) staffingReport() {}
func (StartupResumed) staffingReport()        {}
func (MembersRestarted) staffingReport()      {}
func (MembersAdded) staffingReport()          {}
func (ResendSuggested) staffingReport()       {}
func (PromptsResent) staffingReport()         {}

// PlacementReport keeps members in execution order within each outcome.
type PlacementReport struct {
	Restarted, Added     []string
	Instance, Tab, TabID string
	SuggestResend        bool
}

// Notices gives the placement summaries in their reporting order.
func (r PlacementReport) Notices() []OperationReport {
	var notices []OperationReport
	if len(r.Restarted) != 0 {
		notices = append(notices, MembersRestarted{Members: r.Restarted})
	}
	if len(r.Added) != 0 {
		notices = append(notices, MembersAdded{Members: r.Added, Tab: r.Tab, TabID: r.TabID})
		if r.SuggestResend {
			notices = append(notices, ResendSuggested{Instance: r.Instance})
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
func (r ResendReport) Notice() (PromptsResent, bool) {
	if len(r.Received) == 0 {
		return PromptsResent{}, false
	}
	return PromptsResent{Members: r.Received}, true
}

// Record includes a member once its resend completes without an error.
func (r *ResendReport) Record(member string, err error) {
	if err == nil {
		r.Received = append(r.Received, member)
	}
}

// StartupContinuation identifies how to continue an interrupted startup.
//
//sumtype:decl
type StartupContinuation interface{ startupContinuation() }

// StartupUp carries the instance and the original up command to run again.
type StartupUp struct{ Instance, Command string }

// StartupHire continues an interrupted hire.
type StartupHire struct{}

// StartupRefresh continues an interrupted refresh or apply for the member.
type StartupRefresh struct{}

func (StartupUp) startupContinuation()      {}
func (StartupHire) startupContinuation()    {}
func (StartupRefresh) startupContinuation() {}

// StartupWait identifies the question and where it needs an answer.
type StartupWait struct {
	Continuation             StartupContinuation
	Member, Kind, Tab, TabID string
	Pane                     PaneRef
}

func (StartupWait) staffingReport() {}

// StartupEnded is an agent exit while waiting for an answer.
type StartupEnded struct {
	Continuation StartupContinuation
	Member, Kind string
}

func (e *StartupEnded) Error() string { return "agent exited while waiting for a startup answer" }
