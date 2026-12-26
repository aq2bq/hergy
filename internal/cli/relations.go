package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

func runRelationCommand(ctx context.Context, command options.Command, stdout io.Writer) error {
	if link, ok := command.(*options.Link); ok {
		return runLink(ctx, link, stdout)
	}
	if unlink, ok := command.(*options.Unlink); ok {
		return runUnlink(ctx, unlink, stdout)
	}
	return i18n.Errorf("error.unhandled_command")
}

func runLink(ctx context.Context, opts *options.Link, stdout io.Writer) error {
	if err := app.Link(ctx, opts.Other, opts.Instance, opts.Kind); err != nil {
		return relationError(err)
	}
	if _, err := fmt.Fprintln(stdout, i18n.Tf("relations.linked", opts.Instance, opts.Other)); err != nil {
		return err
	}
	instance, _ := name.ParseInstanceName(opts.Instance)
	other, _ := name.ParseInstanceName(opts.Other)
	_, err := fmt.Fprintln(stdout, i18n.Tf("relations.tell_hint", instance, staffing.TeamAddress{Instance: other},
		other, staffing.TeamAddress{Instance: instance}))
	return err
}

func runUnlink(ctx context.Context, opts *options.Unlink, stdout io.Writer) error {
	if err := app.Unlink(ctx, opts.Instance, opts.Other); err != nil {
		return relationError(err)
	}
	_, err := fmt.Fprintln(stdout, i18n.Tf("relations.unlinked", opts.Instance, opts.Other))
	return err
}

func relationError(err error) error {
	var refusal staffing.LinkRefusal
	if !errors.As(err, &refusal) {
		return err
	}
	switch refusal.Reason {
	case staffing.RunNotLive:
		return i18n.Errorf("relations.not_running", refusal.Run.Instance)
	case staffing.SelfRelation:
		return i18n.Errorf("relations.self")
	case staffing.RelationExists:
		return i18n.Errorf("relations.exists")
	case staffing.RelationLimit:
		return i18n.Errorf("relations.limit", refusal.Run.Instance, words.TermID(refusal.Role).Text(i18n.English))
	case staffing.NoRelation:
		return i18n.Errorf("relations.none")
	case staffing.RelationCycle:
		return i18n.Errorf("relations.cycle")
	default:
		return err
	}
}
