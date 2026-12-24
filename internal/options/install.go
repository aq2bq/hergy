package options

import (
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/words"
)

// InstallTarget identifies a supported integration.
type InstallTarget string

// InstallRex selects the Rex resume rules.
const InstallRex InstallTarget = "rex"

// Install requests an integration listing, preview or installation.
type Install struct {
	Target InstallTarget // empty lists the integrations
	Dry    bool
}

func (*Install) kind() Kind { return KindInstall }

func installSpec() Spec {
	choices := []InstallTarget{InstallRex}
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		names = append(names, string(choice))
	}
	syntax := strings.Join(names, "|")
	reject := func() error { return problem("install.error.syntax", syntax) }
	return commandSpec[Install](Spec{
		Name: "install", Summary: words.Label("install.summary"),
		Args: []Arg{{Name: Text{i18n.English: syntax}, Desc: words.Label("install.argument.desc"), Optional: true, Word: true, Choices: names}},
	}, func(o *Install, words []string) error {
		if len(words) == 0 {
			return nil
		}
		if len(words) == 1 {
			for _, choice := range choices {
				if words[0] == string(choice) {
					o.Target = choice
					return nil
				}
			}
		}
		return reject()
	}, func(o *Install, _ arguments) error {
		if o.Dry && o.Target == "" {
			return reject()
		}
		return nil
	}, toggle(flagDry, words.Label("install.dry"), func(o *Install) *bool { return &o.Dry }))
}
