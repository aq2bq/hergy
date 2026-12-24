package web

import (
	"encoding/json"
	"net/http"

	"github.com/aq2bq/hergy/internal/settings"
)

type editorSuggestionInput struct {
	Operation string   `json:"operation"`
	Name      string   `json:"name"`
	Team      string   `json:"team"`
	Taken     []string `json:"taken"`
	Roles     []string `json:"roles"`
	Profiles  []string `json:"profiles"`
}

type editorSuggestion struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Profile string `json:"profile"`
}

// apiEditorSuggestion answers how to initialize an edit from the current draft.
func (s *Server) apiEditorSuggestion(w http.ResponseWriter, r *http.Request) {
	if !s.apiGuard(w, r) {
		return
	}
	var in editorSuggestionInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWrite)).Decode(&in); err != nil {
		apiAnswer(w, nil, refuseAt("operation", t("web.error.token")))
		return
	}
	names := settings.EditorNames(in.Taken)
	choices := settings.EditorChoices{Roles: in.Roles, Profiles: in.Profiles}
	var out editorSuggestion
	switch in.Operation {
	case "new-member":
		out.Role, out.Profile = choices.MemberDefaults()
		out.Name = names.NewMemberName(out.Role)
	case "new-worker":
		out.Profile = choices.WorkerProfile()
	case "duplicate-member":
		out.Name = names.DuplicateMemberName(in.Team, in.Name)
	case "duplicate-definition":
		out.Name = names.DuplicateDefinitionName(in.Name)
	case "duplicate-profile":
		out.Name = names.DuplicateProfileName(in.Name)
	case "duplicate-role":
		out.Name = settings.DuplicateRoleName(in.Name)
	default:
		apiAnswer(w, nil, refuseAt("operation", t("web.error.not_found")))
		return
	}
	apiAnswer(w, out, nil)
}
