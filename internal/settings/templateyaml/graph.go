package templateyaml

import (
	"strings"

	"github.com/aq2bq/hergy/internal/settings"

	"github.com/aq2bq/hergy/internal/i18n"
)

// GraphError is a template whose graph cannot hold: the file it was read
// from, and every problem, in the order Check reports them. It is one error, so
// a command that reads the template stops with all of them, the way a file
// that does not read does (I12a, I12b, d-edd4).
type GraphError struct {
	Path     string // the team.yaml the template was read from
	Problems []settings.Problem
}

// Error is every problem, one line each, with the file once at the front, the
// way the other read errors name it: a command that takes a team template name does not
// know which team.yaml that name means.
func (e *GraphError) Error() string {
	return e.Path + ": " + strings.Join(e.Messages(), "\n")
}

// Messages is the sentence of every problem, one line each, without the file:
// hergy validate writes the file itself (breakLine), and would otherwise write
// it twice.
func (e *GraphError) Messages() []string {
	out := make([]string, len(e.Problems))
	for i, problem := range e.Problems {
		out[i] = i18n.Tf(problem.Key, problem.Args...)
	}
	return out
}
