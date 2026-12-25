package web

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/prompttext"
	"github.com/aq2bq/hergy/internal/source"
)

// This file is the one boundary the screens read and write through
// (spec-boundary 5, d-89b7): every kind of thing a screen shows is handled by
// one Go type with the same five methods, and one set of handlers serves them
// all under /api/. The server hands out JSON only, and the screen draws from it.
//
// The promises the write side keeps are the ones the old per-screen handlers
// kept: an Origin that comes with a write must be this server's own, the body is
// capped, and the token of this run has to travel on the request. The token
// travels in the X-Hergy-Token header, so one shape covers POST, PUT and DELETE
// alike (a DELETE carries no body).

// apiIn is one check's or one write's payload. The fields a kind does not read
// stay empty; each kind is the one that says which fields it means.
type apiIn struct {
	// Project names the listed project a read or write is about (d-73fc): the
	// kind then reads and writes that project's .hergy/ instead of the project
	// serve was started in. Empty keeps the old behaviour.
	Project  domainplace.Input     `json:"project"`
	Place    domainplace.Selection `json:"place"`
	Name     string                `json:"name"`
	Part     string                `json:"part"`
	Original string                `json:"original"`
	Doc      json.RawMessage       `json:"doc"`
	Text     string                `json:"text"`
	Hash     string                `json:"hash"`
	// RunningTeam is the running team a screen picked for a prompt reading
	// (⑤ r-ba9b): empty means it picked none.
	RunningTeam     string          `json:"running_team"`
	Run             string          `json:"run"`
	Reset           bool            `json:"reset"`
	RenameUsers     bool            `json:"rename_users"`
	RenameTo        *string         `json:"rename_to"`
	RoleContext     string          `json:"role_context"`
	AgreementExists *bool           `json:"agreement_exists"`
	Changes         json.RawMessage `json:"changes"`
	Base            *apiBase        `json:"base"`
	// New says the name is one that is not there yet: the starter team's own
	// files are the text its draft stands on (spec-teams B2, C8).
	New bool `json:"new"`
	// AgreementHash is the second file's hash, for a kind whose one name is a
	// folder of two documents: it rides a DELETE in the query beside Hash
	// (spec-teams B6).
	AgreementHash string `json:"agreement_hash"`
	// Members is the Rex names a POST /api/delivery hands the prompt to.
	Members []string `json:"members"`
	// StarterRoles says the person chose the starter roles for a definition that
	// is not there yet: a starter role document neither place holds is written
	// (r-54b8, d-86b1).
	StarterRoles bool `json:"starter_roles"`
	// StarterProfile says the same for the starter profile.
	StarterProfile bool `json:"starter_profile"`
	// CarryRoles and CarryProfiles are the names a person chose to write into
	// this place with a copy: the role documents and profiles the place does not
	// hold, read from the layer the definition the row stands on reads (r-7e4a,
	// d-dc81). A name not here is not written.
	CarryRoles    []string `json:"carry_roles"`
	CarryProfiles []string `json:"carry_profiles"`
}

// apiBase is the file a duplicate or a copy stands on (spec-roles 1.2.9).
//
// Project names the listed project the base stands in, when it is not the one
// serve was started in: the headquarters draws the rows of every listed
// project, and a copy of one of them stands in that project's place (r-a028,
// d-73fc). Empty keeps the old reading, which is serve's own project.
type apiBase struct {
	Place   domainplace.Selection `json:"place"`
	Name    string                `json:"name"`
	Project domainplace.Input     `json:"project,omitempty"`
}

// apiErr is a refusal: the status, the sentence a person reads, and, when the
// kind knows it, the field the sentence belongs to (422) or the hash of the file
// as it is now (409).
type apiErr struct {
	status int
	Text   string `json:"text"`
	At     string `json:"at,omitempty"`
	Hash   string `json:"hash,omitempty"`
	// File is the file a 409 is about: what it holds now and what the save would
	// have written, so the screen keeps the draft and lets the person choose
	// (r-3c77, d-a34a).
	File *apiChanged `json:"file,omitempty"`
}

// refuse is a refusal with the sentence alone.
func refuse(status int, text string) *apiErr { return &apiErr{status: status, Text: text} }

// refuseAt is a refusal that names the field the sentence belongs to: the
// screen draws it beside that field, so the sentence is never a page's alone
// (spec-boundary 3). Every name a kind refuses is one the person fixes in the
// field it stands on, which is why the status is not the caller's to pass.
func refuseAt(at, text string) *apiErr {
	return &apiErr{status: http.StatusUnprocessableEntity, At: at, Text: text}
}

// apiList is the answer of GET /api/{kind} (spec-boundary 5): one item per name
// the kind holds, the hashes of the files behind them, and, for a kind whose
// files hold many names, the files themselves — the reading the YAML tab draws.
type apiList struct {
	Items       []apiItem         `json:"items"`
	Hashes      map[string]string `json:"hashes"`
	Files       []apiFile         `json:"files,omitempty"`
	RoleReaders roleReadership    `json:"role_readers,omitempty"`
}

// apiItem is one name of a kind's list: where it stands, which place is in
// effect, the columns the list shows, and what is wrong with it.
type apiItem struct {
	Name      string              `json:"name"`
	Places    map[string]apiPlace `json:"places"`
	Effective string              `json:"effective"`
	Hidden    []string            `json:"hidden"`
	Summary   any                 `json:"summary"`
	Problems  apiCounts           `json:"problems"`
	// Mark is the owner's word for a name both layers hold: "in_effect" for the
	// project's row and "hidden" for the global one (r-ea17, d-0d00). A name
	// only one layer holds carries none. It is the row's mark, not its place.
	Mark string `json:"mark,omitempty"`
}

// markWord is the item's word for one row: the owner's InEffect/Hidden, or none.
func markWord(row catalog.ListedRow) string {
	switch {
	case row.InEffect:
		return "in_effect"
	case row.Hidden:
		return "hidden"
	}
	return ""
}

// effectiveOf is which place a name is in effect at, and which places are
// hidden: the owner's rows answer it (ListedRow.InEffect/Hidden, r-ea17), so a
// file that cannot be read does not change the answer.
func (s *Server) effectiveOf(kind, name string) (string, []string) {
	var presence settings.LayerPresence
	for _, one := range catalog.ListRows(s.cat, kind, source.LayerLocal) {
		if one.Name == name {
			presence.Project, presence.Global = true, one.InEffect
			break
		}
	}
	if !presence.Project {
		for _, one := range catalog.ListRows(s.cat, kind, source.LayerGlobal) {
			if one.Name == name {
				presence.Global = true
				break
			}
		}
	}
	return layerWords(presence.Resolve("project"))
}

func layerWords(resolved settings.LayerResolution) (string, []string) {
	var hidden []string
	if resolved.Hidden != "" {
		hidden = append(hidden, string(resolved.Hidden))
	}
	return string(resolved.Effective), hidden
}

// unreadable is the one place web names a file that cannot be read: the owner
// says whether it reads, and this answers the API's two words for it (problem
// and state, d-0d00). A file that is there and reads is ("", "").
func (s *Server) unreadable(path, ownerProblem string) (problem, state string) {
	if ownerProblem != "" {
		return ownerProblem, catalog.StateUnreadable
	}
	if path == "" {
		return "", ""
	}
	return s.cat.Unreadable(path)
}

// apiCounts is how many errors and warnings one row carries.
type apiCounts struct {
	Err  int `json:"err"`
	Warn int `json:"warn"`
}

// apiPlace is one place's reading of one name: the document in the kind's own
// shape, the text of the file it stands in, its hash, where it stands, and the
// few facts only a reading can know (who names it, whether it was just written).
type apiPlace struct {
	Doc  any    `json:"doc"`
	Text string `json:"text"`
	Hash string `json:"hash"`
	Path string `json:"path"`
	// RenameTargets is how many members and workers name this profile, so a
	// rename has that many places to write (d-36ef): readers is the people who
	// read a document, which is a different idea (n-3f6c).
	RenameTargets int       `json:"rename_targets,omitempty"`
	SavedLine     bool      `json:"savedLine,omitempty"`
	Problems      apiCounts `json:"problems"`
	Problem       string    `json:"problem,omitempty"`
	// State is the place's word for a file that cannot be read: "unreadable".
	// The list draws it the way the three kinds always draw a problem row
	// (r-ea17, d-0d00).
	State string `json:"state,omitempty"`
}

// apiFile is one file of a kind whose files hold many names: what the YAML tab
// draws, with the problems of the whole text. Name, Kind and Hidden belong to a
// kind whose one name holds more than one file (a team definition's team.yaml
// and agreement.md): the name the file belongs to, which of the two it is,
// and whether another place's file of the same name hides it.
type apiFile struct {
	Place    string       `json:"place"`
	Label    string       `json:"label"`
	Path     string       `json:"path"`
	Text     string       `json:"text"`
	Hash     string       `json:"hash"`
	Name     string       `json:"name,omitempty"`
	Kind     string       `json:"kind,omitempty"`
	Problems []apiProblem `json:"problems"`
	// Mark is the row's owner answer for a name both layers hold (r-ea17).
	Mark string `json:"mark,omitempty"`
	// Problem is why the file cannot be read: the YAML tab says it and offers no
	// save over it (r-ea17, d-0bf1).
	Problem string `json:"problem,omitempty"`
	// State is the place's word for a file that cannot be read: "unreadable".
	// The list draws it the way the three kinds always draw a problem row
	// (r-ea17, d-0d00).
	State string `json:"state,omitempty"`
}

// apiProblem is a finding with its field or line and server-written message.
type apiProblem struct {
	Sev        string `json:"sev"`
	At         string `json:"at"`
	Field      string `json:"field,omitempty"`
	Text       string `json:"text"`
	Line       int    `json:"line,omitempty"`
	Definition string `json:"definition,omitempty"`
	// Role names the role whose document the finding concerns.
	Role string `json:"role,omitempty"`
}

// problemSeverity writes the severity used by problem JSON and editor marks.
func problemSeverity(sev settings.Severity) string {
	switch sev {
	case settings.Error:
		return "err"
	case settings.Warning:
		return "warn"
	default:
		// Problems without a recognized severity have always shown as errors.
		return "err"
	}
}

// apiCheckDraft is what a check of a definition that is not there yet knows
// about the row it would make: its name and place, whether it is a starter, the
// files it would write, and the hash of the empty files it stands on. HasRoles
// and HasProfiles say which of the starter roles and the starter profile a
// person has to choose instead of write (r-54b8).
type apiCheckDraft struct {
	Name        string   `json:"name"`
	Place       string   `json:"place"`
	Starter     bool     `json:"starter"`
	Path        string   `json:"path"`
	Hash        string   `json:"hash"`
	Writes      []string `json:"writes"`
	HasRoles    bool     `json:"has_roles"`
	HasProfiles bool     `json:"has_profiles"`
	// Carry is what this copy can bring with it (r-7e4a): the role documents and
	// profiles the definition's members name that the place it would be written
	// to does not hold. It stands only for a copy of a project's definition into
	// the global layer, which is the one copy that carries nothing by itself; a
	// copy that needs nothing carries an empty list, and a row that is not a copy
	// of that kind has none at all.
	Carry *apiCheckCarry `json:"carry,omitempty"`
}

// apiCheckCarry is what one copy brings with it, by name (r-7e4a, d-dc81): the
// person chooses, and only what is chosen is written.
type apiCheckCarry struct {
	Roles    []string `json:"roles"`
	Profiles []string `json:"profiles"`
}

// apiCheck is the answer of POST /api/{kind}/check (spec-boundary 5): what is
// wrong, and, where the kind has them, the Markdown a member reads, the effect
// of the change and the people that read it. A kind that has none of the latter
// leaves them out.
type apiCheck struct {
	TemplateSize int               `json:"template_size,omitempty"`
	Rename       *apiRenamePreview `json:"rename,omitempty"`
	Problems     []apiProblem      `json:"problems"`
	Preview      any               `json:"preview,omitempty"`
	Effect       any               `json:"effect,omitempty"`
	Readers      any               `json:"readers,omitempty"`
	// Limit is the provisional size budget the check holds this unit to, for a
	// screen that shows a document's size against it (d-8bbf). A kind whose
	// screen shows no budget leaves it out.
	Limit int `json:"limit,omitempty"`
	// Size is the unit's own size in characters, counted the way d-00a9 says:
	// the part of a guide that goes into the prompt. It is 0 when the kind has
	// no size to show.
	Size int `json:"size,omitempty"`
	// Draft is the block a check of a definition that is not there yet carries:
	// where a save would stand, and what it would write. A saved definition's
	// answer has none (n-3f6c).
	Draft *apiCheckDraft `json:"draft,omitempty"`
	// Doc is the document a draft would save, for the screen that draws the row
	// before anything is written. A saved definition's answer leaves it out.
	Doc any `json:"doc,omitempty"`
	// Prompt is one prompt's pieces, for a kind that answers a single prompt
	// (the worker preview). PromptTeam is the name those pieces were built
	// with: the running team's when one runs, the definition's otherwise
	// (⑤ r-ba9b).
	Prompt     []prompttext.Segment `json:"prompt,omitempty"`
	PromptTeam string               `json:"prompt_team,omitempty"`
}

// apiSaved is the answer of PUT /api/{kind}/{name}: the one document as GET
// /api/{kind}/{name} reads it now, and the whole list below it, because the
// counts move with the save (spec-boundary 5).
type apiSaved struct {
	Modified  bool              `json:"modified,omitempty"`
	Doc       any               `json:"doc"`
	Text      string            `json:"text"`
	Hash      string            `json:"hash"`
	Path      string            `json:"path"`
	Effective string            `json:"effective,omitempty"`
	Hidden    []string          `json:"hidden,omitempty"`
	Items     []apiItem         `json:"items,omitempty"`
	Hashes    map[string]string `json:"hashes,omitempty"`
	Files     []apiFile         `json:"files,omitempty"`
}

// apiKind is one kind of thing a screen reads and writes: profiles, roles, team
// definitions (and, in the request after this one, the team's agreement). One
// type holds each kind's own rules; the handlers below know none of them
// (spec-boundary 8).
type apiKind interface {
	// List is GET /api/{kind}: the items and the hashes of the files behind
	// them.
	List() (any, *apiErr)
	// Get is GET /api/{kind}/{name}?place=: one item's document.
	Get(name, place string) (any, *apiErr)
	// Check is POST /api/{kind}/check: what is wrong with a draft or a text.
	Check(in apiIn) (any, *apiErr)
	// Save is PUT /api/{kind}/{name}: write one document and answer with it and
	// the list as it now reads.
	Save(name string, in apiIn) (any, *apiErr)
	// Delete is DELETE /api/{kind}/{name}?place=&hash=&agreement_hash=: take
	// one document away.
	Delete(name string, in apiIn) (any, *apiErr)
}

// apiKindOf is the kind a path names, if a screen has one for it.
func (s *Server) apiKindOf(ctx context.Context, name string) (apiKind, bool) {
	switch name {
	case apiProfileKind:
		return apiProfile{s: s}, true
	case apiRoleKind:
		return apiRole{s: s}, true
	case apiTeamKind:
		return apiTeam{s: s}, true
	case apiActivityKind:
		return apiActivity{s: s, ctx: ctx}, true
	}
	return nil, false
}

// The names of the kinds, the words of the /api/ URLs. They are the wire's, not
// a person's: a screen reads them, a person never does.
const (
	apiProfileKind = "profile"
	apiRoleKind    = "role"
	apiTeamKind    = "team"
)

// apiList answers GET /api/{kind}.
func (s *Server) apiList(w http.ResponseWriter, r *http.Request) {
	scoped, refusal := s.withProjectInput(projectQuery(r))
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	kind, ok := scoped.apiKindOf(r.Context(), r.PathValue("kind"))
	if !ok {
		http.Error(w, t("web.error.not_found"), http.StatusNotFound)
		return
	}
	if activity, ok := kind.(apiActivity); ok {
		activity.board = r.URL.Query().Get("order") == "board"
		kind = activity
	}
	value, refusal := kind.List()
	apiAnswer(w, value, refusal)
}

// apiGet answers GET /api/{kind}/{name}.
func (s *Server) apiGet(w http.ResponseWriter, r *http.Request) {
	scoped, refusal := s.withProjectInput(projectQuery(r))
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	kind, ok := scoped.apiKindOf(r.Context(), r.PathValue("kind"))
	if !ok {
		http.Error(w, t("web.error.not_found"), http.StatusNotFound)
		return
	}
	if team, ok := kind.(apiTeam); ok && r.URL.Query().Has("run") {
		value, bad := team.getTopology(r.PathValue("name"), r.URL.Query().Get("place"), r.URL.Query().Get("run"))
		apiAnswer(w, value, bad)
		return
	}
	value, refusal := kind.Get(r.PathValue("name"), r.URL.Query().Get("place"))
	apiAnswer(w, value, refusal)
}

// apiCheck answers POST /api/{kind}/check.
func (s *Server) apiCheck(w http.ResponseWriter, r *http.Request) {
	in, ok := s.apiRead(w, r)
	if !ok {
		return
	}
	scoped, refusal := s.withProjectInput(in.Project)
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	kind, ok := scoped.apiKindOf(r.Context(), r.PathValue("kind"))
	if !ok {
		http.Error(w, t("web.error.not_found"), http.StatusNotFound)
		return
	}
	value, refusal := kind.Check(in)
	apiAnswer(w, value, refusal)
}

// apiSave answers PUT /api/{kind}/{name}.
func (s *Server) apiSave(w http.ResponseWriter, r *http.Request) {
	in, ok := s.apiRead(w, r)
	if !ok {
		return
	}
	scoped, refusal := s.withProjectInput(in.Project)
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	kind, ok := scoped.apiKindOf(r.Context(), r.PathValue("kind"))
	if !ok {
		http.Error(w, t("web.error.not_found"), http.StatusNotFound)
		return
	}
	value, refusal := kind.Save(r.PathValue("name"), in)
	apiAnswer(w, value, refusal)
}

// apiDelete answers DELETE /api/{kind}/{name}. A delete carries no body, so its
// place and hash travel in the query and its token in the header.
func (s *Server) apiDelete(w http.ResponseWriter, r *http.Request) {
	if !s.apiGuard(w, r) {
		return
	}
	scoped, refusal := s.withProjectInput(projectQuery(r))
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	kind, ok := scoped.apiKindOf(r.Context(), r.PathValue("kind"))
	if !ok {
		http.Error(w, t("web.error.not_found"), http.StatusNotFound)
		return
	}
	value, refusal := kind.Delete(r.PathValue("name"), apiIn{
		Project:       projectQuery(r),
		Place:         domainplace.Selection(r.URL.Query().Get("place")),
		Hash:          r.URL.Query().Get("hash"),
		AgreementHash: r.URL.Query().Get("agreement_hash"),
	})
	apiAnswer(w, value, refusal)
}

// apiRead is the guard and the payload every write but a delete carries.
func (s *Server) apiRead(w http.ResponseWriter, r *http.Request) (apiIn, bool) {
	if !s.apiGuard(w, r) {
		return apiIn{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWrite)
	var in apiIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, t("web.error.token"), http.StatusUnprocessableEntity)
		return apiIn{}, false
	}
	return in, true
}

// apiGuard holds the two promises in front of a write: the Origin, when one
// travels, is this server's own, and the token of this run is on the request
// (spec-boundary 5, 設計 6 節).
func (s *Server) apiGuard(w http.ResponseWriter, r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		http.Error(w, t("web.error.origin"), http.StatusForbidden)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hergy-Token")), []byte(s.token)) != 1 {
		http.Error(w, t("web.error.token"), http.StatusForbidden)
		return false
	}
	return true
}

// apiAnswer writes one answer: the value as JSON, or the refusal with the status
// and the sentence it carries.
func apiAnswer(w http.ResponseWriter, value any, refusal *apiErr) {
	if refusal != nil {
		writeJSON(w, refusal.status, refusal)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

// writeJSON writes one JSON body with its status.
func writeJSON(w http.ResponseWriter, status int, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		http.Error(w, i18n.Tf("web.error.internal", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
