package options

import (
	target "github.com/aq2bq/hergy/internal/selection"
	"github.com/aq2bq/hergy/internal/staffing/startrequest"
)

type binding[T any] struct {
	use Use
	set func(T, flagValue)
}

func bind[T any, V any](f *Flag, desc Text, field func(T) *V, value func(flagValue) V) binding[T] {
	return binding[T]{use: Use{Flag: f, Desc: desc}, set: func(out T, v flagValue) { *field(out) = value(v) }}
}

func toggle[T any](f *Flag, desc Text, field func(T) *bool) binding[T] {
	return bind(f, desc, field, func(flagValue) bool { return true })
}

func word[T any](f *Flag, desc Text, field func(T) *string) binding[T] {
	return bind(f, desc, field, func(v flagValue) string { return v.text })
}

func selection[T any](f *Flag, desc Text, field func(T) *target.Input) binding[T] {
	return bind(f, desc, field, func(v flagValue) target.Input { return target.Unresolved(v.text) })
}

func number[T any](f *Flag, desc Text, field func(T) *int) binding[T] {
	return bind(f, desc, field, func(v flagValue) int { return v.number })
}

func resumeChoice[T any](f *Flag, desc Text, field func(T) *[]startrequest.ResumeOverride) binding[T] {
	return binding[T]{use: Use{Flag: f, Desc: desc}, set: func(out T, v flagValue) {
		choices := field(out)
		*choices = append(*choices, v.resume)
	}}
}

func required[T any](b binding[T]) binding[T] {
	b.use.Required = true
	return b
}

type commandPointer[T any] interface {
	*T
	Command
}

func commandSpec[T any, P commandPointer[T]](spec Spec, positionals func(P, []string) error, validate func(P, arguments) error, bindings ...binding[P]) Spec {
	var zero T
	spec.Kind = P(&zero).kind()
	setters := make(map[*Flag]func(P, flagValue), len(bindings))
	for _, b := range bindings {
		spec.Flags = append(spec.Flags, b.use)
		setters[b.use.Flag] = b.set
	}
	spec.input = func(args arguments) (Command, error) {
		var input T
		out := P(&input)
		for _, arg := range args.flags {
			if set := setters[arg.flag]; set != nil {
				set(out, arg.value)
			}
		}
		if positionals != nil {
			if err := positionals(out, args.words); err != nil {
				return nil, err
			}
		} else if len(args.words) != 0 {
			return nil, problem("error.no_positionals", spec.Name, args.words, spec.Name)
		}
		if err := spec.validateFlags(args); err != nil {
			return nil, err
		}
		if validate != nil {
			if err := validate(out, args); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return spec
}
