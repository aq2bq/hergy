package app

import (
	"time"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	"github.com/aq2bq/hergy/internal/staffing/statefile/launchlog"
)

// recordReceivedLaunch records launch history when the operation met its
// existing receipt threshold.
func recordReceivedLaunch(env environment.Env, r *Resolved, command string, members []staffing.MemberStart, l *launcher.Launcher, workspace launchlog.Workspace) error {
	count := 0
	for _, member := range members {
		if l.Received(member.Name.String()) {
			count++
		}
	}
	if !launchlog.RecordsOperation(command, count) {
		return nil
	}
	return recordLaunchIn(env, r, command, workspace)
}

// recordLaunchIn writes one launch, naming the workspace its tab was made in
// (d-73fc). A launch that makes no tab passes the zero workspace.
func recordLaunchIn(env environment.Env, r *Resolved, command string, workspace launchlog.Workspace) error {
	log, err := launchlog.Open()
	if err == nil {
		err = writeLaunch(log, env, r, command, workspace)
	}
	return err
}

// writeLaunch appends only launch identity and workspace history. Receipt
// bodies, documents and fingerprints have already been saved in runningstate.
func writeLaunch(log launchlog.Log, env environment.Env, r *Resolved, command string, workspace launchlog.Workspace) error {
	return log.Append(launchlog.Record{
		Time: time.Now().Format(time.RFC3339), Command: command,
		Project: env.ProjectRoot.String(), Instance: r.Instance.Name.String(),
		TeamYAML:  r.Instance.Template.TeamYAML.Project().String(),
		Workspace: workspace.Label, WorkspaceID: workspace.ID,
	})
}
