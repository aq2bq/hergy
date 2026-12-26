package app

import (
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/domain/document"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/prompt"
	"github.com/aq2bq/hergy/internal/settings/prompttext"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/settings/templatefile"
	"github.com/aq2bq/hergy/internal/source"
)

// ResourcePromptNames is the shared resource model.
type ResourcePromptNames struct {
	Instance     string
	Naming       domainname.Naming
	Kind, Status string
	Runs         []display.PromptRun
	Selected     *display.PromptRun
	Reason       string
}

// ResourcePromptText is the shared resource model.
type ResourcePromptText struct {
	Name, Text string
	Segments   []prompttext.Segment
	Role       document.Doc
	HasRole    bool
	Read       []document.Doc
}

// ResourceWorkerPrompt is the shared resource model.
type ResourceWorkerPrompt struct {
	Name, Purpose, Task, From string
	Preview                   bool
}

// ResourcePrompts is the shared resource model.
type ResourcePrompts struct {
	Names       ResourcePromptNames
	Built       []ResourcePromptText
	Worker      *ResourcePromptText
	WorkerErr   error
	Project     domainplace.Project
	Cat         *catalog.Catalog
	Template    *templatefile.File
	TemplateErr error
	Errors      map[string]error
}

// ResourcePromptInput is the shared resource model.
type ResourcePromptInput struct {
	Run                                string
	Target                             resource.Target
	Hash                               string
	Ops                                []settings.TemplateEdit
	Draft                              *resource.TemplateDraft
	Pick, Member, Executable, Language string
	WithRuns                           bool
	Runs                               func(domainplace.Project, string, string) ([]display.PromptRun, error)
	AtProject                          func(domainplace.Project) (*catalog.Catalog, error)
	Catalog                            *catalog.Catalog
	Template                           *templatefile.File
	Worker                             *ResourceWorkerPrompt
}

// PreviewResourcePrompts chooses the run name and reads the complete draft once.
// All entry points receive complete texts; prompt builders remain private.
func PreviewResourcePrompts(s resource.Scope, in ResourcePromptInput) (*ResourcePrompts, *resource.Failure) {
	_, at, n := in.Target.Values()
	cat := s.Catalog
	project := cat.Base()
	if in.Catalog != nil {
		cat = in.Catalog
		project = cat.Base()
	}
	out := &ResourcePrompts{Names: in.promptNames(project, n, at.API()), Errors: map[string]error{}}
	if in.Run != "" {
		ref, err := resource.NewRef(domainplace.Template, at, n)
		if err != nil {
			return nil, &resource.Failure{Text: err.Error()}
		}
		topology, failure := OpenTopology(s, ref, in.Run, out.Names.Runs)
		if failure != nil {
			return nil, failure
		}
		if in.Hash != topology.Hash || topology.Problem != "" {
			return nil, topologyChanged()
		}
		cat = topology.scope.Catalog
		in.Hash = source.Hash(topology.Text)
	}
	if in.Catalog == nil && in.AtProject != nil && out.Names.Selected != nil &&
		out.Names.Selected.Project.Compare(project) != domainplace.Same &&
		(!out.Names.Selected.Project.IsZero() || !project.IsZero()) {
		next, err := in.AtProject(out.Names.Selected.Project)
		if err != nil {
			return nil, &resource.Failure{Text: err.Error()}
		}
		cat = next
		project = cat.Base()
	}
	overlay := cat
	if in.Catalog == nil {
		edited, bad := resource.PromptOverlay(cat, n, at, in.Hash, in.Draft, in.Ops)
		if bad != nil {
			return nil, bad
		}
		overlay = edited
	}
	out.Project, out.Cat = project, cat
	out.Template = in.Template
	if out.Template == nil {
		out.Template, out.TemplateErr = overlay.Template(n, at.Layer())
	}
	if out.Template == nil || out.Template.Graph == nil {
		return out, nil
	}
	if in.Worker != nil {
		worker := in.Worker
		names := out.Names.Naming
		built, err := prompt.WorkerPreview(out.Template, names, worker.From, worker.Purpose, worker.Name, worker.Task)
		if err != nil {
			out.WorkerErr = err
			return out, nil
		}
		out.Worker = &ResourcePromptText{Name: names.Worker(in.Worker.Name), Text: built.Text, Segments: built.Segments}
		return out, nil
	}
	run := prompt.Run{Instance: out.Names.Naming, Base: project, Executable: in.Executable, Lang: in.Language, Reader: overlay.Reader(), Sources: overlay, Display: overlay.Display}
	for i := range out.Template.Graph.Members {
		member := &out.Template.Graph.Members[i]
		if in.Member != "" && member.Name.String() != in.Member {
			continue
		}
		built, err := prompt.Member(out.Template, member, run)
		if err != nil {
			out.Errors[member.Name.String()] = err
			continue
		}
		out.Built = append(out.Built, ResourcePromptText{Name: member.Name.String(), Text: built.Text, Segments: built.Segments, Role: built.Role, HasRole: built.HasRole, Read: built.Read})
	}
	return out, nil
}

// A definition preview can choose an alias for the comparison. A running
// figure always uses the name of the run whose graph is being edited.
func (in ResourcePromptInput) promptNames(project domainplace.Project, name, place string) ResourcePromptNames {
	picked := in.Pick
	if in.Run != "" {
		picked = in.Run
	}
	names := ResourcePromptNames{Instance: name, Kind: "definition", Status: "none", Runs: []display.PromptRun{}}
	if in.WithRuns && in.Runs != nil {
		runs, err := in.Runs(project, name, place)
		if err != nil {
			names.Status, names.Reason = "error", err.Error()
		} else {
			names = SelectResourcePromptName(name, runs, picked)
		}
	}
	if names.Kind == "run" {
		names.Naming = domainname.RunningNames(names.Selected.Instance)
	} else {
		d, _ := domainname.ParseTemplateName(name)
		names.Naming = domainname.TemplateNames(d)
	}
	return names
}

// SelectResourcePromptName reads or changes the selected resource.
func SelectResourcePromptName(template string, runs []display.PromptRun, picked string) ResourcePromptNames {
	out := ResourcePromptNames{Runs: runs, Instance: template, Kind: "definition", Status: "none"}
	if picked != "" {
		for _, run := range runs {
			if run.Instance.String() == picked {
				out.Instance, out.Kind, out.Status, out.Selected = picked, "run", "picked", &run
				return out
			}
		}
		if len(runs) > 0 {
			out.Status = "choose"
		}
		return out
	}
	if len(runs) == 1 {
		selected := runs[0]
		out.Instance, out.Kind, out.Status, out.Selected = selected.Instance.String(), "run", "single", &selected
	} else if len(runs) > 1 {
		out.Status = "choose"
	}
	return out
}
