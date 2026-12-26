package options

import (
	"slices"
	"strings"

	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
	"github.com/aq2bq/hergy/internal/words"
)

// Up combines the startup selection with the CLI invocation details.
type Up struct {
	projectOption
	startrequest.Request
	JSON                  bool
	Lang                  string
	Argv                  []string
	session, host, parent string
}

func (*Up) command() {}

var (
	flagSession    = &Flag{Name: "session", Value: words.Label("value.name")}
	flagHost       = &Flag{Name: "host", Value: words.Label("value.name")}
	flagResume     = &Flag{Name: "resume"}
	flagResumeFrom = &Flag{Name: "resume-from", Value: words.Label("value.member-session"), read: readResumeFrom}
	flagFresh      = &Flag{Name: "fresh", Value: words.Label("value.member"), read: readFresh}
)

func upSpec() Spec {
	return commandSpec[Up](Spec{
		flagRules: []flagRule{startupTimeoutRange, jsonRequiresDryRun},
		Name:      "up",
		Summary:   words.Label("up.summary"),
		Args: []Arg{{
			Name: words.Label("argument.template"), Optional: true,
			Desc: words.Label("argument.up-template"),
		}},
	}, optionalWord(func(o *Up, raw string) { o.Template, _ = name.ParseTemplateName(raw) }), validateUp,
		word(&Flag{Name: "as", Value: words.Label("value.team")}, words.Sentences("flag.as.up"), func(o *Up) *string { return &o.Name }),
		word(flagSession, words.Sentences("flag.session.up"), func(o *Up) *string { return &o.session }),
		word(flagParent, words.Sentences("flag.parent.up"), func(o *Up) *string { return &o.parent }),
		word(flagHost, words.Sentences("flag.host.up"), func(o *Up) *string { return &o.host }),
		toggle(flagResume, words.Sentences("flag.resume.up"), func(o *Up) *bool { return &o.Resume }),
		resumeChoice(flagResumeFrom, words.Sentences("flag.resume-from.up"), func(o *Up) *[]startrequest.ResumeOverride { return &o.ResumeOverrides }),
		resumeChoice(flagFresh, words.Sentences("flag.fresh.up"), func(o *Up) *[]startrequest.ResumeOverride { return &o.ResumeOverrides }),
		toggle(flagDry, words.Sentences("flag.dry.up"), func(o *Up) *bool { return &o.Dry }),
		toggle(flagJSON, descJSON, func(o *Up) *bool { return &o.JSON }),
		number(flagTimeout, descTimeout, func(o *Up) *int { return &o.Timeout }),
		word(flagDir, descDir, func(o *Up) *string { return &o.Dir }),
	)
}

func validateUp(o *Up, args arguments) error {
	o.Timeout = startupTimeout(o.Timeout)
	o.TimeoutSpecified = args.has(flagTimeout)
	o.Lang = args.last[flagLang].text
	o.Argv = slices.Clone(args.argv)
	if !o.Resume && len(o.ResumeOverrides) > 0 {
		return problem("up.resume.override_needs_resume", o.ResumeOverrides[0].Flag())
	}
	hasSession, hasHost := args.has(flagSession), args.has(flagHost)
	if args.has(flagParent) {
		if hasHost {
			return problem("up.parent.local_only")
		}
		parent, err := name.ParseInstanceName(o.parent)
		if err != nil {
			return err
		}
		o.Parent = parent
	}
	if hasHost && !hasSession {
		return problem("up.destination.host_requires_session")
	}
	if hasSession && strings.TrimSpace(o.session) == "" {
		return problem("error.flag_needs_value", flagSession.Name)
	}
	if hasHost && strings.TrimSpace(o.host) == "" {
		return problem("error.flag_needs_value", flagHost.Name)
	}
	if hasSession {
		o.Destination = place.NewRexSession(o.session, o.host)
	}
	if o.Dry && o.RemoteUp() {
		return problem("error.flag_not_allowed", "host", "up --dry")
	}
	return nil
}

// RemoteUp indicates that the directory and template belong to a remote host.
func (o *Up) RemoteUp() bool {
	session, ok := o.Destination.(place.RexSession)
	return ok && session.Server() != ""
}
