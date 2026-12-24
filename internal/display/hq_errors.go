package display

import (
	"net/http"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/projectinput"
)

// ProjectPathError renders the Settings path validation for a headquarters request.
func ProjectPathError(path domainplace.Input) error {
	text, issue := projectinput.Check(path)
	switch issue {
	case projectinput.PathEmpty:
		return &HQError{Status: http.StatusUnprocessableEntity, Text: i18n.T("web.hq.path_empty")}
	case projectinput.PathRelative:
		return &HQError{Status: http.StatusUnprocessableEntity, Text: i18n.Tf("web.hq.path_relative", text)}
	case projectinput.PathOK:
		return nil
	}
	return nil
}

// OperationRefusal renders the response for a refused operation.
func OperationRefusal(kind, text, at, suggestedName string, cause error) *HQError {
	status := http.StatusUnprocessableEntity
	switch kind {
	case "conflict":
		status = http.StatusConflict
	case "unavailable":
		status = http.StatusServiceUnavailable
	case "notfound":
		status = http.StatusNotFound
	case "internal":
		status = http.StatusInternalServerError
	}
	return &HQError{Status: status, Text: text, At: at, SuggestedName: suggestedName, cause: cause}
}
