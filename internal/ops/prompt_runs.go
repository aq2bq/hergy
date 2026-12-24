package ops

import (
	"context"
	"fmt"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/settings/catalog"
)

// PromptRuns is every team of one definition that runs, in Rex's order: the
// same filter PromptHistory used when it chose a team itself.
func (a *Reader) PromptRuns(project domainplace.Project, definition, place string) ([]PromptRun, error) {
	live := a.Running(context.Background())
	if !live.Rex.OK {
		return nil, fmt.Errorf("%s", live.Rex.Text)
	}
	return promptRunsOf(live, project, definition, place), nil
}

// promptRunsOf is the filter both readers use: the teams of one definition, in
// the project and place it names.
func promptRunsOf(live HQRunning, project domainplace.Project, definition, place string) []PromptRun {
	out := []PromptRun{}
	for _, r := range live.Teams {
		if r.Definition != definition || r.Place != place {
			continue
		}
		if place != catalog.PlaceGlobal && r.Project.Compare(project) != domainplace.Same {
			continue
		}
		out = append(out, PromptRun{Team: r.Team, Project: r.Project})
	}
	return out
}

// PromptHistory is the recorded body of one member and the live state of the
// team it was asked for. The team is chosen by the web owner now; this reads the
// record and says whether the member is live.
func (a *Reader) PromptHistory(_ domainplace.Project, definition, place, member, running string) (PromptHistory, error) {
	out := PromptHistory{Runs: []PromptRun{}, Status: "missing", Reason: i18n.T("web.prompt.no_record")}
	live := a.Running(context.Background())
	if !live.Rex.OK {
		return out, fmt.Errorf("%s", live.Rex.Text)
	}
	var team *HQRunningTeam
	for i := range live.Teams {
		if live.Teams[i].Team.String() != running {
			continue
		}
		team = &live.Teams[i]
		break
	}
	if team == nil {
		out.Status = "stopped"
		out.Reason = i18n.T("web.prompt.no_running")
		return out, nil
	}
	active := false
	for _, m := range team.Members {
		if m.Name == member && m.Live {
			active = true
		}
	}
	if !active {
		out.Status = "stopped"
		out.Reason = i18n.T("web.prompt.member_not_running")
		return out, nil
	}
	store, err := staffingfile.Open()
	if err != nil {
		return out, err
	}
	key, err := domainname.ParseTeamName(team.Team.String())
	if err != nil {
		return out, err
	}
	state, exists, err := store.Read(key)
	if err != nil {
		return out, err
	}
	if !exists {
		return out, nil
	}
	cat, err := a.hq.catalogAt(team.Project)
	if err != nil {
		return out, err
	}
	cat = catalogOfRun(cat, state.Launch())
	path := cat.TeamPath(definition, domainplace.Selection(place).Layer())
	entry, ok := lastPromptReceipt(state, team.Project, path, definition, member)
	if !ok {
		out.Status = "missing"
		out.Reason = i18n.T("web.prompt.ambiguous_record")
		return out, nil
	}
	out.Status = "recorded"
	out.Reason = ""
	out.Recorded = &RecordedPrompt{Text: entry.Prompt, Command: entry.Command, Time: entry.Time.Format(time.RFC3339)}
	return out, nil
}
