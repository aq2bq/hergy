package app

import (
	"fmt"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/launcher"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

func profileArguments(profile settings.Profile) ([]string, map[string]string, error) {
	driver := agentcli.Lookup(agentkind.FromProfile(profile.Kind))
	args, env, err := driver.ExpandProfileSettings(profile.ModelSettings, profile.Args, profile.Env)
	if err != nil {
		return nil, nil, fmt.Errorf("profile %s: %w", profile.Name.String(), err)
	}
	return args, env, nil
}

func configureProfileStart(start *staffing.MemberStart, profile settings.Profile, teamInstance string) error {
	args, env, err := profileArguments(profile)
	if err != nil {
		return err
	}
	start.Kind = agentkind.FromProfile(profile.Kind)
	start.Args = args
	start.Env = staffing.PaneEnv(env, start.Name.String())
	wireStart(start, teamInstance)
	return nil
}

func prepareProfileHire(r *Resolved, teamInstance domainname.InstanceName, name, purpose, task, from string) (*staffing.MemberStart, error) {
	start, err := launcher.PrepareHire(teamInstance, r.Starts, r.Profiles, name, purpose, task, from)
	if err != nil {
		return nil, err
	}
	if err := configureProfileStart(start, r.Profiles[start.Profile], teamInstance.String()); err != nil {
		return nil, err
	}
	return start, nil
}

func configuredWorkerProfiles(graph *settings.Graph, profiles map[string]settings.Profile) ([]staffing.WorkerProfileReading, error) {
	var out []staffing.WorkerProfileReading
	for _, worker := range graph.Workers {
		profile, known := profiles[worker.Profile]
		if !known {
			continue
		}
		args, env, err := profileArguments(profile)
		if err != nil {
			return nil, err
		}
		out = append(out, staffing.WorkerProfileReading{
			From: worker.From, Purpose: worker.Purpose.String(), Profile: worker.Profile,
			Start: staffingfile.StartFingerprint(profile.Kind, args),
			Env:   staffingfile.EnvFingerprint(env),
		})
	}
	return out, nil
}
