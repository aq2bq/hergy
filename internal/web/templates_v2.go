package web

import (
	"bytes"
	"encoding/json"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"

	"html/template"
	"net/http"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
)

// This file draws the team-template screen's two pages (r-0f8c): the list,
// with the figure and the team template's own agreement, and the YAML tab. The page is a
// shell: the client script draws everything from the island, and every check and
// write goes through /api/team (spec-boundary 5). The checks themselves are
// check.Team template and check.Agreement, in api_team.go.

// t2PageData is one tab's page.
type t2PageData struct {
	Nav   navData
	Tab   string
	Token string
	Data  template.JS
}

// t2Page draws one tab of the team template screen. The client script draws the tabs,
// the rows, the figure and the agreement from the data island.
func (s *Server) t2Page(w http.ResponseWriter, r *http.Request, tab string) {
	scoped, refusal := s.withProjectInput(projectQuery(r))
	if refusal != nil {
		writeJSON(w, refusal.status, refusal)
		return
	}
	s = scoped
	raw, err := json.Marshal(s.t2Island())
	if err != nil {
		s.problem(w, r, err)
		return
	}
	data := t2PageData{
		Nav: s.navOf("teams"), Tab: tab,
		Token: s.token, Data: template.JS(raw), //nolint:gosec // raw is json.Marshal output, which escapes <, > and &, so it cannot close the script element that carries it
	}
	var buf bytes.Buffer
	if err := s.tpl.ExecuteTemplate(&buf, "t2_page", data); err != nil {
		s.problem(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

// t2Island is everything the screen draws from: the same list answer GET
// /api/team gives, plus the words and the paths a page carries so the screen
// builds no sentence and no path of its own.
type memberNameConstraints struct {
	Pattern   string `json:"pattern"`
	MemberMax int    `json:"memberMax"`
	AgentMax  int    `json:"agentMax"`
	Unique    bool   `json:"unique"`
}

type t2Island struct {
	MemberName memberNameConstraints `json:"memberName"`
	Team       apiList               `json:"team"`
	Project    string                `json:"project"`
	Places     map[string]string     `json:"places"`
	Dirs       map[string]string     `json:"dirs"`
	Texts      map[string]string     `json:"texts"`
	Profiles   []string              `json:"profiles"`
	// HQ is the headquarters lists (d-73fc): the projects' groups of templates,
	// roles and profiles. Absent when the server has no headquarters reading.
	HQ *hqScreenIsland `json:"hq,omitempty"`
}

// t2Island reads the catalog into the page's island.
func (s *Server) t2Island() t2Island {
	rule := settings.MemberConstraints()
	out := t2Island{Project: filepath.Base(s.cat.Base().String()), Team: s.t2List(), HQ: s.hqScreenIsland(apiTeamKind),
		MemberName: memberNameConstraints{Pattern: rule.Pattern, MemberMax: rule.MemberMax, AgentMax: rule.AgentMax, Unique: rule.UniqueWithinTeam}}
	out.Places = map[string]string{
		catalog.PlaceProject: "プロジェクト",
		catalog.PlaceGlobal:  "グローバル",
	}
	out.Dirs = map[string]string{
		catalog.PlaceProject: s.cat.Display(s.cat.LayerDir(domainplace.Selection(catalog.PlaceProject).Layer())) + "/teams/",
		catalog.PlaceGlobal:  s.cat.Display(s.cat.LayerDir(domainplace.Selection(catalog.PlaceGlobal).Layer())) + "/teams/",
	}
	out.Texts = map[string]string{
		"separator": t("list.separator"),
	}
	out.Profiles = s.t2SortedNames()
	return out
}
