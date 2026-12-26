package app

import (
	"context"
	"errors"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"
)

// Link creates a relation between two running team instances by exact name.
// For ParentChild, the first name is the parent.
func Link(ctx context.Context, first, second string, kind staffing.RelationKind) error {
	store, a, b, err := relationRuns(ctx, first, second)
	if err != nil {
		return err
	}
	return store.Link(staffing.Relation{Kind: kind, A: a, B: b})
}

// Unlink removes the relation between two running team instances by exact name.
func Unlink(ctx context.Context, first, second string) error {
	store, a, b, err := relationRuns(ctx, first, second)
	if err != nil {
		return err
	}
	return store.Unlink(a, b)
}

func relationRuns(ctx context.Context, first, second string) (store staffingfile.Store, a, b staffing.Run, err error) {
	firstName, err := name.ParseInstanceName(first)
	if err != nil {
		return store, a, b, err
	}
	secondName, err := name.ParseInstanceName(second)
	if err != nil {
		return store, a, b, err
	}
	store, err = staffingfile.Open()
	if err != nil {
		return store, a, b, err
	}
	caller, err := store.Caller(staffing.PaneRef(CurrentPane()))
	if err != nil {
		return store, a, b, err
	}
	if caller.Generation() != "" && caller.Name() != firstName && caller.Name() != secondName {
		return store, a, b, i18n.Errorf("relations.caller", caller.Name())
	}

	reader, err := rexdriver.OpenRex(ctx, store)
	if err != nil {
		return store, a, b, err
	}
	defer reader.Close()
	a, err = runningRelationRun(ctx, reader, firstName)
	if err != nil {
		return store, a, b, err
	}
	b, err = runningRelationRun(ctx, reader, secondName)
	return store, a, b, err
}

func startParentRun(ctx context.Context, parent, child name.InstanceName) (staffing.Run, error) {
	if parent == child {
		return staffing.Run{}, i18n.Errorf("relations.self")
	}
	store, err := staffingfile.Open()
	if err != nil {
		return staffing.Run{}, err
	}
	caller, err := store.Caller(staffing.PaneRef(CurrentPane()))
	if err != nil {
		return staffing.Run{}, err
	}
	if caller.Generation() != "" && caller.Name() != parent {
		return staffing.Run{}, i18n.Errorf("up.parent.caller", caller.Name(), parent)
	}
	reader, err := rexdriver.OpenRex(ctx, store)
	if err != nil {
		return staffing.Run{}, err
	}
	defer reader.Close()
	run, err := runningRelationRun(ctx, reader, parent)
	if refusal, ok := errors.AsType[staffing.LinkRefusal](err); ok && refusal.Reason == staffing.RunNotLive {
		err = i18n.Errorf("relations.not_running", parent)
	}
	if err != nil {
		return staffing.Run{}, err
	}
	if caller.Generation() != "" && caller.Run() != run {
		return staffing.Run{}, staffing.ErrRunChanged
	}
	return run, nil
}

func relationWarning(err error) string {
	return i18n.Tf("relations.unavailable", err)
}

func runningRelationRun(ctx context.Context, reader *rexdriver.RexReader, team name.InstanceName) (staffing.Run, error) {
	read := observeLocatedSession(ctx, reader, team.String(), true)
	if read.Err != nil {
		return staffing.Run{}, read.Err
	}
	if len(read.Runs) != 0 {
		return read.Runs[0].State.Run(), nil
	}
	return staffing.Run{}, staffing.LinkRefusal{Reason: staffing.RunNotLive, Run: staffing.Run{Instance: team.String()}}
}
