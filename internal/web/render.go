package web

import (
	"html/template"
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/words"
)

// t is one message of the locale in use.
func t(key string) string { return i18n.T(key) }

// tf is one message with its values.
func tf(key string, args ...any) string { return i18n.Tf(key, args...) }

// Funcs are the functions shared by the templates.
func Funcs() template.FuncMap {
	return template.FuncMap{
		"term":      func(id words.TermID) string { return id.Text("ja") },
		"hasPrefix": strings.HasPrefix,
	}
}
