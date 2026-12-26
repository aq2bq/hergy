package app

import (
	"context"
	"fmt"
	"time"

	"github.com/aq2bq/hergy/internal/display"

	"github.com/aq2bq/hergy/internal/i18n"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// PromptRuns is every team instance of one template that runs, in Rex's order: the
// same filter PromptHistory used when it chose a team instance itself.
func (a *Reader) PromptRuns(project domainplace.Project, template, place string) ([]display.PromptRun, error) {
	live := a.Running(context.Background())
	if !live.Rex.OK {
		return nil, fmt.Errorf("%s", live.Rex.Text)
	}
	return promptRunsOf(live, project, template, place), nil
}

// promptRunsOf projects live runs that use the requested Settings template.
func promptRunsOf(live display.HQRunning, project domainplace.Project, template, place string) []display.PromptRun {
	out := []display.PromptRun{}
	at := domainplace.Selection(place).At(project)
	for _, r := range live.Instances {
		if r.Template == template && r.Place == place && at.IncludesProject(r.Project) {
			out = append(out, display.PromptRun{Instance: r.Instance, Project: r.Project})
		}
	}
	return out
}

// PromptHistory is the recorded body of one member and the live state of the
// team instance it was asked for. The team instance is chosen by the web owner now; this reads the
// record and says whether the member is live.
func (a *Reader) PromptHistory(_ domainplace.Project, template, place, member, running string) (display.PromptHistory, error) {
	out := display.PromptHistory{Runs: []display.PromptRun{}, Status: "missing", Reason: i18n.T("web.prompt.no_record")}
	live := a.Running(context.Background())
	if !live.Rex.OK {
		return out, fmt.Errorf("%s", live.Rex.Text)
	}
	var teamInstance *display.HQRunningInstance
	for i := range live.Instances {
		if live.Instances[i].Instance.String() != running {
			continue
		}
		teamInstance = &live.Instances[i]
		break
	}
	if teamInstance == nil {
		out.Status = "stopped"
		out.Reason = i18n.T("web.prompt.no_running")
		return out, nil
	}
	active := false
	for _, m := range teamInstance.Members {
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
	key, err := domainname.ParseInstanceName(teamInstance.Instance.String())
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
	cat, err := a.hq.catalogAt(teamInstance.Project)
	if err != nil {
		return out, err
	}
	cat = catalogOfRun(cat, state.Launch())
	path := cat.TeamPath(template, domainplace.Selection(place).Layer())
	entry, ok := state.ReceiptFor(teamInstance.Project, path, template, member)
	if !ok {
		out.Status = "missing"
		out.Reason = i18n.T("web.prompt.ambiguous_record")
		return out, nil
	}
	out.Status = "recorded"
	out.Reason = ""
	out.Recorded = &display.RecordedPrompt{Text: entry.Prompt, Command: entry.Command, Time: entry.Time.Format(time.RFC3339)}
	return out, nil
}
