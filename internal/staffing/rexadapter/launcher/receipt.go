package launcher

import (
	"errors"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/domain/instructions"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
	"github.com/aq2bq/hergy/internal/words"
)

// Undelivered names an initial prompt for which Rex did not observe receipt
// after the one retry. Only this error permits continuing with other members;
// startup and other sending failures keep their existing stop behavior.
type Undelivered struct {
	Name     string
	Pane     domainname.PaneID
	Recovery string
	Cause    error
}

func (e *Undelivered) Error() string {
	return words.Errorf("prompt.missing-receipt", i18n.English, e.Name, e.Pane, e.Cause.Error(), e.Recovery).Error()
}

// RuleID is the shared rule for an initial prompt without a receipt.
func (*Undelivered) RuleID() words.RuleID { return "prompt.missing-receipt" }

// IsUndelivered recognizes receipt failures, including the joined failures an
// operation returns after processing its remaining members.
func IsUndelivered(err error) bool {
	_, ok := errors.AsType[*Undelivered](err)
	return ok
}

// PromptRecording supplies the operation's prompt metadata and local save reporting.
// Command identifies the operation and is required for submission.
// A nil clock uses the launcher's clock. A nil reporter discards save errors.
type PromptRecording struct {
	Command, Executable, Lang string
	Now                       func() time.Time
	SaveFailed                func(error)
	Render                    func(*staffing.MemberStart) i18n.AgentText
}

func (r PromptRecording) render(member *staffing.MemberStart) i18n.AgentText {
	if r.Render != nil {
		return r.Render(member)
	}
	return i18n.AgentText(member.Prompt)
}

func (l *Launcher) prepareInstructions(member *staffing.MemberStart) {
	rexadapter.PrepareInstructions(member, string(l.prompt.render(member)), l.prompt.Lang)
}

func (r PromptRecording) inputOf(member *staffing.MemberStart, operation staffing.PromptOperation) staffing.PromptInput {
	input := staffing.PromptInput{
		Short: member.Short.String(), Body: member.Prompt, TurnDestinations: append([]string{}, member.Turns...),
		Command: r.Command, Executable: r.Executable, Lang: r.Lang, Operation: operation,
	}
	if delivery := member.Instructions; delivery != nil && operation != staffing.PromptResend {
		input.Delivery = delivery.Method
		if delivery.Method != instructions.Message {
			input.SystemBody = delivery.Body
		}
	}
	if operation == staffing.PromptInitial {
		input.Start = staffingfile.StartFingerprint(member.Kind.String(), member.Args)
		input.Env = staffingfile.EnvFingerprint(member.Env)
	}
	for _, doc := range member.Documents {
		input.Docs = append(input.Docs, staffing.RuleText{Path: doc.Doc.Path, Layer: doc.Doc.Layer, Text: doc.Text})
	}
	return input
}

// Received reports the terminal outcome for this operation's submission.
func (l *Launcher) Received(name string) bool {
	return l.receiptOf(name) == staffing.ReceiptConfirmed
}

func (l *Launcher) receiptOf(name string) staffing.ReceiptResult {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.receipts[name]
}

// hireRetry reconstructs the original task and effective hiring member, rather
// than the generated bootstrap prompt. Quotes keep tasks as data in the shell.
func hireRetry(project, teamInstance string, worker *staffing.MemberStart, task string) string {
	projectSetup, projectWord := recoveryWord(project, "project")
	purposeSetup, purposeWord := recoveryWord(worker.Purpose, "purpose")
	taskSetup, taskWord := recoveryWord(task, "task")
	return projectSetup + purposeSetup + taskSetup +
		"hergy down " + worker.Name.String() + " -C " + projectWord + " && hergy hire " + worker.Short.String() +
		" --team " + teamInstance + " -C " + projectWord + " --purpose " + purposeWord +
		" --task " + taskWord + " --from " + worker.From.String()
}

func repromptRetry(project, teamInstance, member string) string {
	setup, word := recoveryWord(project, "project")
	return setup + "hergy reprompt " + member + " --team " + teamInstance + " -C " + word
}

// recoveryWord keeps a recovery command on one physical line in POSIX shells.
// For multiline values, the sentinel protects trailing newlines from command
// substitution; parameter expansion removes only that final sentinel.
func recoveryWord(value, name string) (setup, word string) {
	if !strings.ContainsAny(value, "\r\n") {
		return "", shellWord(value)
	}
	encoded := strings.ReplaceAll(value, "\\", "\\\\")
	encoded = strings.ReplaceAll(encoded, "\n", "\\n")
	encoded = strings.ReplaceAll(encoded, "\r", "\\r")
	variable := "_hergy_retry_" + name
	return variable + "=$(printf '%b_' " + shellWord(encoded) + ") && ", "\"${" + variable + "%_}\""
}

func shellWord(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// RewriteInstructions installs a new file body and records it for this invocation.
func (l *Launcher) RewriteInstructions(member staffing.MemberStart, agent staffing.AgentRef) error {
	input := l.prompt.inputOf(&member, staffing.PromptFileUpdate)
	input.Agent = agent
	if err := l.terminal.RewriteMemberInstructions(input, l.prompt.Now); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.receipts[member.Name.String()] = staffing.ReceiptConfirmed
	return nil
}
