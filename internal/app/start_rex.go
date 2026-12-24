package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing/rexadapter/rexdriver"
)

// StartExit is the exit status and failure of hergy up in a new session.
type StartExit struct {
	Code int
	Err  error
}

func (e *StartExit) Error() string { return e.Err.Error() }
func (e *StartExit) Unwrap() error { return e.Err }

const envNewRexSession = "HERGY_UP_NEW_REX_SESSION"

func startInNewRexSession(ctx context.Context, in StartInput, dest domainplace.RexSession, local *Resolved) error {
	req := rexdriver.RexSessionRequest{Label: dest.Label(), Server: dest.Server(), Dir: in.RemoteDir, Env: []string{envNewRexSession + "=1"}}
	bin, definition, name, lang := "hergy", in.Definition.String(), strings.TrimSpace(in.Name), in.Lang
	if local != nil {
		var err error
		bin, err = os.Executable()
		if err != nil {
			return err
		}
		req.Dir = in.Env.ProjectRoot.String()
		for _, key := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
			if value := os.Getenv(key); value != "" {
				req.Env = append(req.Env, key+"="+value)
			}
		}
		definition, name, lang = local.Team.Definition.Name.String(), local.Team.Name.String(), i18n.HandedLanguage()
	}
	req.Command = rexUpCommand(bin, definition, name, lang, in)
	req.Output = func(screen string, failed bool) {
		if failed {
			emit(in.Observe, Event{Diagnostics: screen})
		} else {
			emit(in.Observe, Event{Text: screen})
		}
	}
	result, err := startRexSession(ctx, req, in, local)
	if errors.Is(err, rexdriver.ErrRexSessionTaken) {
		return i18n.Errorf("up.destination.session_taken", dest.Label())
	}
	if result.Warning != nil {
		warning(in.Observe, result.Warning.Error())
	}
	if result.ExitCode != 0 {
		failure := i18n.Errorf("up.destination.child_failed", dest.Label(), result.ExitCode)
		return &StartExit{Code: result.ExitCode, Err: errors.Join(err, failure)}
	}
	if errors.Is(err, context.Canceled) {
		emit(in.Observe, Event{Cancelled: true})
		return &OperationError{Err: err, Cancelled: true}
	}
	return err
}

func startRexSession(ctx context.Context, req rexdriver.RexSessionRequest, in StartInput, local *Resolved) (rexdriver.RexSessionResult, error) {
	if req.Server != "" {
		return rexdriver.StartRemoteRexSession(ctx, req)
	}
	session, err := rexdriver.CheckLocalRexSession(ctx, req)
	if err != nil {
		return rexdriver.RexSessionResult{}, err
	}
	if local != nil {
		if err := checkStartNameAvailable(ctx, in, local); err != nil {
			return rexdriver.RexSessionResult{}, err
		}
		plan := &Plan{Resolved: local, Members: slices.Clone(local.Starts), Mode: "boot"}
		if err := prepareResume(ctx, in, plan); err != nil {
			return rexdriver.RexSessionResult{}, err
		}
	}
	return session.Start(ctx)
}

func rexUpCommand(bin, definition, name, lang string, in StartInput) []string {
	args := []string{bin, "up"}
	if definition != "" {
		args = append(args, definition)
	}
	if name != "" {
		args = append(args, "--as", name)
	}
	if in.Resume {
		args = append(args, "--resume")
	}
	for _, override := range in.ResumeOverrides {
		args = append(args, override.Args()...)
	}
	if in.TimeoutSpecified {
		args = append(args, "--timeout", strconv.Itoa(in.Timeout))
	}
	if lang != "" {
		args = append(args, "--lang", lang)
	}
	return args
}
