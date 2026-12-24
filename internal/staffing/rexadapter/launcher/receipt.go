package launcher

import (
	"errors"
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/staffing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/progress"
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

// Received reads the existing progress record; it is also how apply avoids
// recording or claiming success for a member whose prompt did not arrive.
func (l *Launcher) Received(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.progress.States[name]
	return state == progress.StartupPromptReceived || state == progress.PromptResent
}

// Started reports that this operation started the member and received its prompt.
func (l *Launcher) Started(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.started, name)
}

// CreatedPane reports that this operation created the member's pane.
func (l *Launcher) CreatedPane(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.created, name)
}

// hireRetry reconstructs the original task and effective hiring member, rather
// than the generated bootstrap prompt. Quotes keep tasks as data in the shell.
func hireRetry(project, team string, worker *staffing.MemberStart, task string) string {
	projectSetup, projectWord := recoveryWord(project, "project")
	purposeSetup, purposeWord := recoveryWord(worker.Purpose, "purpose")
	taskSetup, taskWord := recoveryWord(task, "task")
	return projectSetup + purposeSetup + taskSetup +
		"hergy down " + worker.Name.String() + " -C " + projectWord + " && hergy hire " + worker.Short.String() +
		" --team " + team + " -C " + projectWord + " --purpose " + purposeWord +
		" --task " + taskWord + " --from " + worker.From.String()
}

func repromptRetry(project, team, member string) string {
	setup, word := recoveryWord(project, "project")
	return setup + "hergy reprompt " + member + " --team " + team + " -C " + word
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
