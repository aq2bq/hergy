package statefile

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/staffing"
)

// TakeAcceptedSignals applies Staffing's admission result to each queued hook.
func TakeAcceptedSignals(dir string, launch *staffing.Launch) ([]staffing.AcceptedTurnDone, error) {
	var signals []staffing.AcceptedTurnDone
	_, err := TakeReadySignals(dir, func(signal Signal) NoteAction {
		accepted, action := acceptedTurnDone(launch, signal)
		if action == TakeNote {
			signals = append(signals, accepted)
		}
		return action
	})
	return signals, err
}

func acceptedTurnDone(launch *staffing.Launch, sig Signal) (staffing.AcceptedTurnDone, NoteAction) {
	short, err := domainname.ParseMemberName(sig.Member)
	if err != nil {
		return staffing.AcceptedTurnDone{}, DiscardNote
	}
	accepted, disposition := launch.AcceptTurnDone(staffing.TurnDoneSignal{
		Launch: staffing.LaunchRef(sig.Generation), Label: domainname.RunningNames(launch.Name().Ref()).Member(short),
		ID: staffing.InvocationID(sig.Attempt), Pane: staffing.PaneRef(sig.Block), At: sig.At, Text: sig.Text, Source: sig.Source,
	})
	switch disposition {
	case staffing.AwaitingPlacement:
		return staffing.AcceptedTurnDone{}, KeepNote
	case staffing.SignalAccepted:
		return accepted, TakeNote
	default:
		return staffing.AcceptedTurnDone{}, DiscardNote
	}
}
