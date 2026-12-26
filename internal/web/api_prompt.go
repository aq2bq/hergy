package web

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/display"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/prompttext"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
)

// PromptReader reads recorded bodies and the live team instances of one template. It
// never sends or records a prompt.
type PromptReader interface {
	// PromptRuns is every team instance of one template that runs, in Rex's order.
	PromptRuns(project domainplace.Project, template, place string) ([]display.PromptRun, error)
	// PromptHistory is the recorded body of one member of the team instance named by
	// running. The team instance is chosen by promptsFor; this reads the record and says
	// whether the member is live.
	PromptHistory(project domainplace.Project, template, place, member, running string) (display.PromptHistory, error)
}

type promptComparisonIn struct {
	apiIn
	Member string `json:"member"`
}
type promptComparison struct {
	display.PromptHistory
	Segments     []prompttext.Segment `json:"segments"`
	Current      *string              `json:"current"`
	Problems     []apiProblem         `json:"problems"`
	Diff         []PromptDiffLine     `json:"diff"`
	Project      domainplace.Project  `json:"project"`
	Executable   string               `json:"executable"`
	Language     string               `json:"language"`
	InstanceName string               `json:"team"`
	Member       string               `json:"member"`
	Draft        bool                 `json:"draft"`
}

func (s *Server) apiPromptComparison(w http.ResponseWriter, r *http.Request) {
	if !s.apiGuard(w, r) {
		return
	}
	in, ok := readHQIn[promptComparisonIn](w, r)
	if !ok {
		return
	}
	scoped, refusal := s.withProjectInput(in.Project)
	if refusal != nil {
		apiAnswer(w, nil, refusal)
		return
	}
	if in.Place != "global" && in.Place != "project" {
		apiAnswer(w, nil, refuse(422, i18n.T("web.prompt.choose_place")))
		return
	}
	if in.Name == "" || in.Name == "." || in.Name == ".." || filepath.Base(in.Name) != in.Name || in.Member == "" {
		apiAnswer(w, nil, refuse(422, i18n.T("web.prompt.check_names")))
		return
	}
	out, refusal := scoped.comparePrompt(in)
	apiAnswer(w, out, refusal)
}

// promptAsk is one question to the assembly owner: the template and the draft
// (with the person's pick of a running team instance), and, for a caller that already
// read them, the catalog and template.
type promptAsk struct {
	In promptComparisonIn
	// WithRuns reads the live team instances and decides the name. The check of a draft
	// that is not saved yet has none.
	WithRuns bool
	// Cat and Def are what the caller already built (the check's overlay): the
	// owner assembles with them instead of reading the template again.
	Cat      *catalog.Catalog
	Template *templatefile.File
	// Worker asks for one worker's preview (a hire's text) instead of members.
	Worker *apiWorkerIn
}

// promptText is one member's built text, before it is put in an answer's shape.
type promptText struct {
	Name     string
	Text     string
	Segments []prompttext.Segment
}

// promptBuilt is what the owner answers: the name and why, the built texts, and
// the catalog and template the caller may need for its own readings (the
// comparison's problem gate).
type promptBuilt struct {
	Names app.ResourcePromptNames
	Built []promptText
	// Worker is the one worker's text when the ask named a worker, and WorkerErr
	// is why it could not be built (no member hires for that purpose, and so on).
	Worker      *promptText
	WorkerErr   error
	Problems    []apiProblem
	Project     domainplace.Project
	Cat         *catalog.Catalog
	Template    *templatefile.File
	TemplateErr error
	Errors      map[string]error
}

// promptsFor adapts the HTTP draft and runtime reader to the ops preview,
// then projects the complete prompt result into the WebUI's existing shape.
func (s *Server) promptsFor(ask promptAsk) (*promptBuilt, *apiErr) {
	in := ask.In
	target, bad := s.resourceSeen(domainplace.Template, in.Place.String(), in.Name)
	if bad != nil {
		return nil, bad
	}
	body, bad := t2DecodeOps(in.apiIn)
	if bad != nil {
		return nil, bad
	}
	query := app.ResourcePromptInput{Run: in.Run, Target: resource.ExistingTarget(target), Hash: in.Hash, Ops: body.ops, Pick: in.RunningInstance, Member: in.Member, WithRuns: ask.WithRuns, Catalog: ask.Cat, Template: ask.Template, Executable: promptExecutable(), Language: i18n.HandedLanguage()}
	if in.New || in.Base != nil {
		row, bad := s.t2DraftRowOf(in.apiIn)
		if bad != nil {
			return nil, bad
		}
		query.Draft = &resource.TemplateDraft{Team: row.Team, Agreement: row.Agree, AgreementExists: row.AgreementExists}
	}
	if ask.Worker != nil {
		w := ask.Worker
		query.Worker = &app.ResourceWorkerPrompt{Name: w.Name, Purpose: w.Purpose, Task: w.Task, From: w.From, Preview: w.Preview}
	}
	query.Runs = s.promptRuns
	query.AtProject = func(project domainplace.Project) (*catalog.Catalog, error) {
		cat, bad := s.catalogAt(project)
		if bad != nil {
			return nil, errors.New(bad.Text)
		}
		return cat, nil
	}
	out, failure := app.PreviewResourcePrompts(s.resources(), query)
	if failure != nil {
		return nil, s.resourceFailure(failure, nil, false)
	}
	built := &promptBuilt{Names: out.Names, Project: out.Project, Cat: out.Cat, Template: out.Template, TemplateErr: out.TemplateErr, WorkerErr: out.WorkerErr, Errors: out.Errors}
	for _, text := range out.Built {
		built.Built = append(built.Built, promptText{Name: text.Name, Text: text.Text, Segments: text.Segments})
	}
	if out.Worker != nil {
		w := out.Worker
		built.Worker = &promptText{Name: w.Name, Text: w.Text, Segments: w.Segments}
	}
	return built, nil
}

func (s *Server) promptRuns(project domainplace.Project, template, place string) ([]display.PromptRun, error) {
	if reader, ok := s.act.(PromptReader); ok {
		return reader.PromptRuns(project, template, place)
	}
	return []display.PromptRun{}, nil
}

// legacyHistory is the answer's history shape from the name facts and the
// record: the answer keeps its fields while the team instance's choice moved to the owner.
func legacyHistory(names app.ResourcePromptNames, readerOK, asked bool, history display.PromptHistory, readErr error) display.PromptHistory {
	out := display.PromptHistory{Runs: names.Runs, Selected: names.Selected}
	// The comparison always sends an array of runs, even without a live reading.
	if out.Runs == nil {
		out.Runs = []display.PromptRun{}
	}
	if !readerOK {
		out.Status, out.Reason = "missing", i18n.T("web.prompt.no_record")
		return out
	}
	switch names.Status {
	case "error":
		out.Status, out.Reason = "error", names.Reason
	case "choose":
		out.Status, out.Reason = "choose", i18n.T("web.prompt.choose_running")
	case "none":
		out.Status, out.Reason = "stopped", i18n.T("web.prompt.no_running")
	}
	if asked {
		if readErr != nil {
			out.Status, out.Reason = "error", readErr.Error()
		} else {
			out.Status, out.Reason, out.Recorded = history.Status, history.Reason, history.Recorded
		}
	}
	if out.Status == "" {
		out.Status, out.Reason = "missing", i18n.T("web.prompt.no_record")
	}
	return out
}

func (s *Server) comparePrompt(in promptComparisonIn) (*promptComparison, *apiErr) {
	body, refusal := t2DecodeOps(in.apiIn)
	if refusal != nil {
		return nil, refusal
	}
	out := &promptComparison{
		Segments: []prompttext.Segment{},
		Problems: []apiProblem{}, Diff: []PromptDiffLine{}, InstanceName: in.Name, Member: in.Member,
		Draft:      len(body.ops) > 0 || in.New || in.Base != nil,
		Executable: promptExecutable(), Language: i18n.HandedLanguage(), Project: s.cat.Base(),
	}
	withRuns := !in.New && in.Base == nil
	built, refusal := s.promptsFor(promptAsk{In: in, WithRuns: withRuns})
	if refusal != nil {
		return nil, refusal
	}
	out.Project = built.Project
	out.InstanceName = built.Names.Instance
	readerOK, asked := false, false
	var history display.PromptHistory
	var readErr error
	if withRuns {
		if reader, ok := s.act.(PromptReader); ok {
			readerOK = true
			if built.Names.Selected != nil {
				asked = true
				history, readErr = reader.PromptHistory(built.Project, in.Name, in.Place.String(), in.Member, built.Names.Selected.Instance.String())
			}
		}
	}
	out.PromptHistory = legacyHistory(built.Names, readerOK, asked, history, readErr)
	if built.Cat != nil {
		report := check.InspectTemplate(check.TemplateInput{Catalog: built.Cat, Name: in.Name, Layer: in.Place.Layer(), Ops: body.ops})
		out.Problems = t2FigureProblems(report.Problems, built.Cat.Display(built.Cat.TeamYAML(in.Name, in.Place.Layer())))
		for _, p := range out.Problems {
			if p.Sev == "err" {
				return out, nil
			}
		}
	}
	if built.TemplateErr != nil {
		return nil, refuse(422, built.TemplateErr.Error())
	}
	if len(built.Built) == 0 {
		if err := built.Errors[in.Member]; err != nil {
			return nil, refuse(422, err.Error())
		}
		return nil, refuse(422, i18n.T("web.prompt.no_members"))
	}
	text := built.Built[0]
	out.Current = &text.Text
	out.Segments = text.Segments
	if out.Recorded != nil {
		out.Diff = PromptDiff(out.Recorded.Text, text.Text)
	}
	return out, nil
}
