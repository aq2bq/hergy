package options

import (
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/words"
)

// Link selects two running team instances and the relation between them.
type Link struct {
	Instance, Other string
	Kind            staffing.RelationKind
}

func (*Link) command() {}

// Unlink selects two running team instances whose relation should be removed.
type Unlink struct{ Instance, Other string }

func (*Unlink) command() {}

var (
	flagParent = &Flag{Name: "parent", Value: words.Label("value.team")}
	flagPair   = &Flag{Name: "pair", Value: words.Label("value.team")}
)

func relationArg() Arg {
	return Arg{Name: words.Label("argument.team"), Desc: words.Label("argument.team-name")}
}

func linkSpec() Spec {
	return commandSpec[Link](Spec{
		Name:    "link",
		Summary: words.Label("link.summary"),
		Args:    []Arg{relationArg()},
		oneOf:   []*Flag{flagParent, flagPair},
	}, func(o *Link, names []string) error {
		if len(names) != 1 {
			return missingSelection("link")
		}
		o.Instance = names[0]
		return nil
	}, nil,
		linkFlag(flagParent, "flag.parent.link", staffing.ParentChild),
		linkFlag(flagPair, "flag.pair.link", staffing.Pair),
	)
}

func linkFlag(flag *Flag, desc string, kind staffing.RelationKind) binding[*Link] {
	return binding[*Link]{use: Use{Flag: flag, Desc: words.Label(desc)}, set: func(o *Link, value flagValue) {
		o.Other, o.Kind = value.text, kind
	}}
}

func unlinkSpec() Spec {
	return commandSpec[Unlink](Spec{
		Name:    "unlink",
		Summary: words.Label("unlink.summary"),
		Args:    []Arg{relationArg(), {Name: words.Label("argument.other-team"), Desc: words.Label("argument.other-team-name")}},
	}, func(o *Unlink, names []string) error {
		if len(names) != 2 {
			return missingSelection("unlink")
		}
		o.Instance, o.Other = names[0], names[1]
		return nil
	}, nil)
}
