package options

import (
	"slices"

	target "github.com/aq2bq/hergy/internal/selection"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/staffing"
)

func (s Spec) accepts(flag *Flag) bool {
	return slices.ContainsFunc(s.Flags, func(u Use) bool { return u.Flag == flag }) ||
		slices.ContainsFunc(common, func(u Use) bool { return u.Flag == flag })
}

func (s Spec) validateFlags(args arguments) error {
	if err := s.validateRetiredFlags(args); err != nil {
		return err
	}
	for flag := range args.last {
		if !s.accepts(flag) {
			return problem("error.flag_not_allowed", flag.Name, s.Name)
		}
	}
	if value, present := args.last[flagTimeout]; present && !staffing.AllowsStartupTimeout(value.number) {
		return problem("error.timeout_range", minTimeoutMS, maxTimeoutMS)
	}
	if port := args.last[flagPort].number; port < 0 || port > maxPort {
		return problem("error.port_range", maxPort)
	}
	if args.has(flagJSON) && s.accepts(flagDry) && !args.has(flagDry) {
		return problem("error.json_needs_dry")
	}
	return nil
}

func (s Spec) validateRetiredFlags(args arguments) error {
	for _, flag := range []*Flag{flagGlobal, flagLocal} {
		if args.has(flag) && !s.accepts(flag) {
			return parseMessage{key: "error.layer_flag_gone", args: []any{flag.Name, flag.Name}, tail: s.layerHint}
		}
	}
	if args.has(flagProfile) {
		return problem("error.profile_flag_gone")
	}
	return nil
}

func noPositionals[T any](message string) func(T, []string) error {
	return func(_ T, words []string) error {
		if len(words) > 0 {
			return problem(message, words)
		}
		return nil
	}
}

func optionalWord[T any](set func(T, string)) func(T, []string) error {
	return func(input T, words []string) error {
		if len(words) > 1 {
			return problem("error.too_many_args", words)
		}
		if len(words) == 1 {
			set(input, words[0])
		}
		return nil
	}
}

func memberWord[T any](command string, field func(T) *string) func(T, []string) error {
	return func(input T, words []string) error {
		if len(words) != 1 {
			return problem("error.one_member", command)
		}
		*field(input) = words[0]
		return nil
	}
}

func memberOrAll(command, member string, all bool) error {
	switch {
	case member != "" && all:
		return problem("error.member_and_all", command)
	case member == "" && !all:
		return problem("error.needs_member", command)
	}
	return nil
}

func requireInstance(team target.Input, kind Kind) error {
	if team.String() == "" {
		return missingSelection(kind)
	}
	return nil
}

type missingSelection Kind

func (m missingSelection) Error() string { return Synopsis(Kind(m), i18n.English) }
