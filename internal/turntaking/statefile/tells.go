package statefile

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/recovery"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// Tell is one hergy tell as hergy turns reads it: who handed what turn to
// whom. From is a member's short name, or "" for the person. To is a short
// name, or Human when the member marked its text as the person's.
type Tell struct {
	From         string
	To           string
	At           time.Time
	Body         string
	OriginPane   string
	OriginMember staffing.MemberRef
	TeamAddress  name.TeamAddress
	TeamMember   staffing.MemberRef
}

type savedTellNote struct {
	From         string           `json:"from"`
	To           string           `json:"to"`
	At           time.Time        `json:"at"`
	Body         string           `json:"body,omitempty"`
	OriginPane   string           `json:"origin_pane,omitempty"`
	OriginMember savedMemberRef   `json:"origin_member,omitzero"`
	TeamAddress  name.TeamAddress `json:"team_address,omitzero"`
	TeamMember   savedMemberRef   `json:"team_member,omitzero"`
}

func (note Tell) saved() savedTellNote {
	return savedTellNote{
		From: note.From, To: note.To, At: note.At, Body: note.Body, OriginPane: note.OriginPane,
		OriginMember: saveMemberRef(note.OriginMember), TeamAddress: note.TeamAddress, TeamMember: saveMemberRef(note.TeamMember),
	}
}

// MarshalJSON writes the queued tell with its persisted Staffing reference.
func (note Tell) MarshalJSON() ([]byte, error) { return json.Marshal(note.saved()) }

// UnmarshalJSON reads the persisted reference into the queued tell.
func (note *Tell) UnmarshalJSON(raw []byte) error {
	saved := note.saved()
	err := json.Unmarshal(raw, &saved)
	*note = Tell{
		From: saved.From, To: saved.To, At: saved.At, Body: saved.Body, OriginPane: saved.OriginPane,
		OriginMember: saved.OriginMember.restore(), TeamAddress: saved.TeamAddress, TeamMember: saved.TeamMember.restore(),
	}
	return err
}

// TellDir is where one team instance's tells wait for the watcher:
// <stateDir>/turns/<team>.tells/, one file each, written by hergy tell and
// taken by hergy turns the way signals are (d-8b4e). A tell is how hergy knows
// who opened whose turn.
func TellDir(stateDir, teamInstance string) string {
	return filepath.Join(stateDir, "turns", teamInstance+".tells")
}

// WriteTell puts one tell in the team instance's directory, through a temporary file
// and a rename. The name orders them by time.
func WriteTell(dir string, tell Tell) error {
	return writeNote(dir, tell, tell.At, tell.To)
}

// TakeTells reads every tell waiting in the directory, oldest first, and
// removes them. A directory that is not there holds none.
func TakeTells(dir string) ([]Tell, error) {
	return takeNotes[Tell](dir)
}

// writeNote writes one JSON note into dir under a name that sorts by at.
func writeNote(dir string, note any, at time.Time, who string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(note)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".note-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	name := strconv.FormatInt(at.UnixNano(), 10) + "-" + who + ".json"
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// takeNotes reads every JSON note in dir, oldest first by name, and removes
// them. A directory that is not there holds none.
func takeNotes[T any](dir string) ([]T, error) {
	return takeNotesIf[T](dir, nil)
}

func takeNotesIf[T any](dir string, selectNote func(T) NoteAction) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".json" && e.Name()[0] != '.' {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var out []T
	for _, name := range names {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return out, err
		}
		var note T
		if err := json.Unmarshal(raw, &note); err == nil {
			action := TakeNote
			if selectNote != nil {
				action = selectNote(note)
			}
			switch action {
			case KeepNote:
				continue
			case TakeNote:
				out = append(out, note)
			case DiscardNote:
			}
		}
		if err := os.Remove(path); err != nil {
			return out, err
		}
	}
	return out, nil
}

// Record feeds the note into the watched Team instance. Only old notes have no pane
// origin. New notes carry the origin Staffing accepted.
func (note Tell) Record(teamInstance *turntaking.Instance, origin staffing.AcceptedTellOrigin) *turntaking.Tell {
	to := turntaking.FromOutside(turntaking.Human)
	var disposition recovery.RecipientDisposition
	if note.TeamAddress != (name.TeamAddress{}) {
		to = turntaking.OutsideMember(note.TeamAddress, note.TeamMember)
	} else if note.To != to.Label() {
		member := teamInstance.NamedMember(note.To)
		if member == nil {
			return nil
		}
		to = member.Party()
		if note.Body != "" {
			// The wire format includes a body only when the original input
			// could not be delivered and was held.
			var ref staffing.AgentRef
			if agent := member.Agent(); agent != nil {
				ref = agent.Ref()
			}
			disposition = recovery.RestoreHeldTell(ref)
		}
	}
	if note.OriginPane == "" {
		return teamInstance.RecordLegacyTell(note.From, note.To, note.Body, note.At, disposition)
	}
	return teamInstance.RecordTell(origin, to, note.Body, note.At, disposition)
}
