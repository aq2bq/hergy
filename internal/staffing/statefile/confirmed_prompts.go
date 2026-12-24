package statefile

import (
	"time"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// Confirmation carries the facts from the operation that handed a prompt.
type Confirmation struct {
	Command, Executable, Language string
	Now                           func() time.Time
	Started, CreatedPane          func(string) bool
}

// SaveConfirmedPrompts saves only accepted prompts in the order of pane creation,
// agent replacement and reprompt. The last two retain existing pane fingerprints.
func SaveConfirmedPrompts(team domainname.TeamName, run staffing.LaunchRef, members []staffing.MemberStart, confirmation Confirmation) error {
	if len(members) == 0 {
		return nil
	}
	store, err := Open()
	if err != nil {
		return err
	}
	// Read no rules and create no state for teams that predate this store.
	if _, exists, err := store.Read(team); err != nil || !exists {
		return err
	}
	at := confirmation.Now()
	var receipts, restarts, resends []Receipt
	for i := range members {
		member := &members[i]
		receipt := Receipt{Name: member.Name.String(), Short: member.Short.String(),
			Prompt: member.Prompt, Command: confirmation.Command, Time: at, Executable: confirmation.Executable, Lang: confirmation.Language,
			Start: StartFingerprint(member.Kind.String(), member.Args), Env: EnvFingerprint(member.Env)}
		for _, doc := range member.Documents {
			receipt.Docs = append(receipt.Docs, Doc{Path: doc.Doc.Path, Layer: doc.Doc.Layer, Text: doc.Text})
		}
		switch {
		case !confirmation.Started(member.Name.String()):
			resends = append(resends, receipt)
		case confirmation.CreatedPane(member.Name.String()):
			receipts = append(receipts, receipt)
		default:
			restarts = append(restarts, receipt)
		}
	}
	if err := store.Receive(team, run, receipts); err != nil {
		return err
	}
	if err := store.Restart(team, run, restarts); err != nil {
		return err
	}
	return store.Resend(team, run, resends)
}

// SaveHire records a worker start as a hire for this launch.
func SaveHire(team domainname.TeamName, run staffing.LaunchRef, worker staffing.MemberStart, now func() time.Time) error {
	store, err := Open()
	if err != nil {
		return err
	}
	workerName, _ := domainname.ParseWorkerName(worker.Short.String())
	return store.Hire(team, run, Worker{Name: worker.Name.String(), From: worker.From.String(),
		Purpose: worker.Purpose, Tab: team.WorkerTab(workerName).String(), Time: now()})
}
