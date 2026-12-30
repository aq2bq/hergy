// Package cli is the edge of the CLI: arguments, environment, files, output
// and exit codes. Everything it decides comes from the packages below it.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"

	"github.com/aq2bq/hergy/internal/domain/document"

	"github.com/aq2bq/hergy/internal/settings/environment"

	"github.com/aq2bq/hergy/internal/app"
	"github.com/aq2bq/hergy/internal/cheat"
	"github.com/aq2bq/hergy/internal/display"
	"github.com/aq2bq/hergy/internal/display/status"
	"github.com/aq2bq/hergy/internal/domain/instructions"
	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/options"
	"github.com/aq2bq/hergy/internal/scaffold"
	"github.com/aq2bq/hergy/internal/settings"
	"github.com/aq2bq/hergy/internal/settings/catalog"
	"github.com/aq2bq/hergy/internal/settings/check"
	"github.com/aq2bq/hergy/internal/settings/config"
	"github.com/aq2bq/hergy/internal/settings/profilecheck"
	"github.com/aq2bq/hergy/internal/settings/resource"
	"github.com/aq2bq/hergy/internal/source"
	"github.com/aq2bq/hergy/internal/staffing"
	"github.com/aq2bq/hergy/internal/version"
)

// reportedError marks a failure whose detail was already printed, and carries
// the exit code (1 for a failure, 130 for an interrupt).
type reportedError struct {
	err  error
	code int
}

func (e reportedError) Error() string { return e.err.Error() }

func (e reportedError) Unwrap() error { return e.err }

// Run executes one command line and returns the process exit code.
func Run(argv []string, stdout, stderr io.Writer) int {
	if handled, code, err := app.RunInternal(argv); handled {
		if err != nil {
			fmt.Fprintln(stderr, err)
		}
		return code
	}
	// Load the locales and check them before anything can print. The failures
	// below happen before a language is in use, so they keep a plain prefix.
	if err := i18n.Init(); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	// The global config.yaml names the language, but the usage (help, version,
	// cheat) does not stand on it: a person reads the usage to get out of a
	// broken file, so it prints anyway and says the file is broken at its end
	// (d-dfdd).
	invocation := options.Read(argv)
	ok, problem := chooseLanguage(invocation.ExplicitLanguage(), stderr)
	if !ok {
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	opts, err := invocation.Command()
	if err != nil {
		fail(stderr, err)
		return 1
	}
	var env environment.Env
	if _, usage := opts.(options.UsageCommand); !usage {
		env, err = commandEnvironment(opts, problem)
		if err != nil {
			fail(stderr, err)
			return 1
		}
	}
	if err := dispatch(ctx, env, opts, problem, stdout, stderr); err != nil {
		if reported, ok := errors.AsType[reportedError](err); ok {
			return reported.code
		}
		fail(stderr, err)
		return 1
	}
	return 0
}

func isRemoteUp(command options.Command) bool {
	up, ok := command.(*options.Up)
	return ok && up.RemoteUp()
}

func commandEnvironment(command options.Command, problem error) (environment.Env, error) {
	// Validate reports the broken configuration itself. Remote up leaves
	// machine-local settings to the destination.
	_, validating := command.(*options.Validate)
	if problem != nil && !validating && !isRemoteUp(command) {
		return environment.Env{}, problem
	}
	return localEnvironment(command)
}

func localEnvironment(command options.Command) (environment.Env, error) {
	if isRemoteUp(command) {
		return environment.Env{}, nil
	}
	env, err := environment.NewEnv(agentcli.ProfileRules{})
	override, ok := command.(interface{ ProjectDir() string })
	if err != nil || !ok || override.ProjectDir() == "" {
		return env, err
	}
	project, err := domainplace.NewProject(override.ProjectDir())
	if err != nil {
		return environment.Env{}, err
	}
	return env.WithProject(project)
}

// chooseLanguage picks the language this run prints in, and says what keeps the
// settings from standing: the global config.yaml cannot be read, or it names a
// language hergy does not know. The language is --lang, then the config.yaml,
// then English (d-dfdd). An unknown --lang is a command-line mistake and stops
// the run: ok is false and the reason is already on stderr.
func chooseLanguage(explicit string, stderr io.Writer) (ok bool, problem error) {
	configured, configErr := environment.Lang()
	lang, err := i18n.Resolve(explicit, configured)
	if err != nil && explicit != "" {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return false, nil
	}
	// An unknown language in config.yaml is one way the file is broken: the run
	// goes on in the default language and says so where it prints usage.
	unknownLang := err != nil
	if unknownLang {
		lang = i18n.Fallback
	}
	if err := i18n.Use(lang); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return false, nil
	}
	if configErr == nil && !unknownLang {
		return true, nil
	}
	// The reads above happen before a language is chosen, so their sentences are
	// in the default one. Read them again, so the line a person reads speaks the
	// same language as the usage it stands under.
	if _, configErr = environment.Lang(); configErr != nil {
		return true, configErr
	}
	return true, err
}

// fail writes one error line in the language in use.
func fail(stderr io.Writer, err error) {
	fmt.Fprintln(stderr, i18n.Tf("error.prefix", err))
}

func dispatch(ctx context.Context, env environment.Env, command options.Command, problem error, stdout, stderr io.Writer) error {
	switch opts := command.(type) {
	case *options.Help, *options.Version, *options.Cheat:
		return dispatchUsage(command.(options.UsageCommand), problem, stdout)
	case *options.Install:
		return runInstall(ctx, opts, stdout)
	case *options.Ls:
		return runLs(env, stdout)
	case *options.Show:
		return runShow(env, opts, stdout)
	case *options.New:
		return runNew(env, opts, stdout)
	case *options.Migrate:
		return runMigrate(env, opts, stdout)
	case *options.Validate:
		return runValidate(env, stdout)
	case *options.Serve:
		return runServe(ctx, env, opts, stdout, stderr)
	case *options.Projects:
		return runProjects(env, opts, stdout)
	case *options.Up:
		return runUp(ctx, env, opts, stdout, stderr)
	case *options.Down:
		return runDown(ctx, env, opts, options.DefaultTimeoutMS, stdout, stderr)
	case *options.Status:
		return runStatus(env, opts, stdout, stderr)
	case *options.Link, *options.Unlink:
		return runRelationCommand(ctx, opts, stdout)
	case *options.Transcript:
		return runTranscript(ctx, opts, stdout)
	case *options.Refresh:
		return runRefresh(ctx, env, opts, stdout, stderr)
	case *options.Reprompt:
		return runReprompt(ctx, env, opts, stdout, stderr)
	case *options.Apply:
		return runApply(ctx, env, opts, stdout, stderr)
	case *options.Focus:
		return runFocus(env, opts, stdout)
	case *options.Nudge:
		return runNudge(env, opts, stdout)
	case *options.Stop:
		return runStop(env, opts, stdout)
	case *options.Tell:
		return runTell(env, opts, stdout)
	case *options.Hire:
		return runHire(ctx, env, opts, stdout, stderr)
	case *options.Turns:
		return runTurns(ctx, env, opts, stdout)
	case *options.TurnDone:
		return runTurnDone(ctx, opts, os.Stdin, stdout)
	}
	return i18n.Errorf("error.unhandled_command")
}

func dispatchUsage(command options.UsageCommand, problem error, stdout io.Writer) error {
	switch input := command.(type) {
	case *options.Help:
		fmt.Fprint(stdout, input.Text())
		if problem != nil {
			fmt.Fprintf(stdout, "\n%s\n", i18n.Tf("usage.config_unreadable", problem))
		}
		return nil
	case *options.Version:
		fmt.Fprintln(stdout, version.Line())
		return nil
	case *options.Cheat:
		if input.AI {
			fmt.Fprint(stdout, cheat.Machine)
		} else {
			fmt.Fprint(stdout, cheat.People())
		}
		return nil
	}
	return i18n.Errorf("error.unhandled_command")
}

func runLs(env environment.Env, stdout io.Writer) error {
	// The running teams, grouped by the team template they were booted from.
	// Outside Rex the tabs cannot be read; then only the templates show.
	running := app.RunningTemplates()
	shown := 0
	for _, row := range env.Catalog(source.Disk{}).Templates() {
		var path, other string
		if row.Local {
			path = row.LocalPath
			if row.Global {
				other = row.GlobalPath
			}
		} else {
			path = row.GlobalPath
		}
		shown++
		field(stdout, label("template"), row.Name)
		indentField(stdout, 1, label("path"), env.Display(path))
		if other != "" {
			indentField(stdout, 1, label("note"), i18n.Tf("note.elsewhere", env.Display(other)))
		}
		if teams := running[row.Name]; len(teams) > 0 {
			indentField(stdout, 1, label("running"), strings.Join(teams, i18n.T("list.separator")))
		}
	}
	if shown == 0 {
		field(stdout, label("template"), i18n.T("value.none"))
	}
	return nil
}

func runShow(env environment.Env, opts *options.Show, stdout io.Writer) error {
	cat := env.Catalog(source.Disk{})
	r, err := app.ReadTemplate(cat, env.ProjectRoot, opts.Template.TemplateName().String(), "")
	if err != nil {
		return err
	}
	members := app.PreviewInstructions(r.Starts, domainname.InstanceName{})
	if opts.JSON {
		plans := make([]map[string]any, len(members))
		for i, member := range members {
			plans[i] = member.ToPlan()
		}
		return writeJSON(stdout, map[string]any{
			"template":    opts.Template.TemplateName().String(),
			"description": r.DescriptionLine(),
			"members":     plans,
		})
	}
	// show is where a person reads a template, so it prints the description
	// the team list and the start sheet read (d-5f55).
	if description := r.DescriptionLine(); description != "" {
		field(stdout, label("description"), description)
	}
	printHeader(stdout, r, env, false)
	docs := agreementDocs(r)
	if len(docs) == 0 {
		field(stdout, label("document"), i18n.T("value.none"))
	}
	for _, doc := range docs {
		field(stdout, label("document"), env.Display(doc.Path))
	}
	for i := range members {
		printMember(stdout, r, &members[i], env)
	}
	return nil
}

// agreementDocs is what every member of a template reads besides its own role
// document: the team's own agreement (段 4). It is read off the built prompts, so
// the list a person sees cannot disagree with what the members were handed. A
// document two members read stands once.
func agreementDocs(r *app.Resolved) []document.Doc {
	var docs []document.Doc
	seen := map[string]bool{}
	for i := range r.Starts {
		for _, doc := range r.Starts[i].Read {
			if seen[doc.Path] {
				continue
			}
			seen[doc.Path] = true
			docs = append(docs, doc)
		}
	}
	return docs
}

// runNew writes a starter team's files. It never overwrites: an existing team
// directory stops it before anything is written, and a role document that is
// already in the layer is left as it is. The files themselves come from the
// embedded scaffold for the language in use.
func runNew(env environment.Env, opts *options.New, stdout io.Writer) error {
	name := opts.Template.String()
	if _, err := domainname.NewTemplateName(name); err != nil {
		return i18n.Errorf("error.new_name_pattern", name)
	}
	// hergy new writes where the person is (K2): inside a git repository that
	// is the project's own layer, and outside one the global layer. The place
	// comes from the catalog (C13), so a screen that makes a role document or
	// adds a profile writes in the same one.
	layer := source.LayerGlobal
	if env.InRepo() {
		layer = source.LayerLocal
	}
	cat := env.Catalog(source.Disk{})
	dir := cat.NewPlace(catalog.NewTeam, name)
	checkedName, _ := domainname.NewTemplateName(name)
	result, err := resource.CreateStarterTemplate(cat, checkedName, layer, i18n.HandedLanguage())
	if err != nil {
		return err
	}
	written := result.Written
	configPath, madeConfig, err := env.EnsureGlobalConfig(i18n.HandedLanguage())
	if err != nil {
		return err
	}
	field(stdout, label("template"), name)
	field(stdout, label("dir"), env.Display(dir))
	for _, path := range written.Files {
		field(stdout, label("file"), cat.Display(path))
	}
	for _, path := range written.Roles {
		field(stdout, label("role_file"), cat.Display(path))
	}
	for _, path := range written.Kept {
		field(stdout, label("note"), i18n.Tf("new.role_kept", cat.Display(path)))
	}
	if written.Profile != "" {
		field(stdout, label("profile"), scaffold.ProfileName)
		field(stdout, label("file"), env.Display(written.Profile))
	}
	// A template whose members name a role or profile no place holds is kept as
	// it stands: the files are the person's to write, and the sentence says which
	// member keys to fill from what the places hold (r-54b8).
	missing := false
	if len(written.Missing) > 0 {
		field(stdout, label("note"), i18n.Tf("new.roles_missing", joinNames(written.Missing), joinNames(existingRoleNames(cat))))
		missing = true
	}
	if written.ProfileMissing {
		field(stdout, label("note"), i18n.Tf("new.profile_missing", scaffold.ProfileName, joinNames(existingProfileNames(cat))))
		missing = true
	}
	if madeConfig {
		field(stdout, label("config"), env.Display(configPath))
	}
	if missing {
		printNext(stdout, "validate")
	} else {
		printNext(stdout, "up "+name+" --dry")
	}
	return nil
}

// joinNames writes the names one sentence lists, in the language in use.
func joinNames(names []string) string {
	return strings.Join(names, i18n.T("list.separator"))
}

// existingRoleNames is the role documents either place holds, by name: what a
// template's members choose from (r-54b8).
func existingRoleNames(cat *catalog.Catalog) []string {
	var out []string
	for _, role := range cat.Roles() {
		if role.HasDocument {
			out = append(out, role.Name)
		}
	}
	return out
}

// existingProfileNames is the profiles either place defines, by name, sorted.
func existingProfileNames(cat *catalog.Catalog) []string {
	profiles, _, err := cat.Profiles()
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(profiles))
	for name := range profiles {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// teamFindingsFor is what validate prints for one place's template. The
// effective template prints every finding. A hidden one prints only what
// stops it and the line that says it is not used: a warning about a guide
// nobody reads would bury the warnings that can be fixed (T13 R3).
func teamFindingsFor(row catalog.Listing, layer string, findings []check.Finding) []check.Finding {
	if layer == row.EffectiveLayer().Layer() {
		return findings
	}
	out := make([]check.Finding, 0, len(findings))
	for _, finding := range findings {
		if finding.Stops || finding.Kind == check.KindHidden {
			out = append(out, finding)
		}
	}
	return out
}

// effectiveTeamSize is one template's size line for the list at the end of
// validate: the effective place's file, once per name. A template whose check
// stops still has a size when its team.yaml reads (a missing profile does not
// hide it), and the hidden place of a name is not listed (T13 R1).
func effectiveTeamSize(cat *catalog.Catalog, env environment.Env, row catalog.Listing, layer, path string) (teamSize, bool) {
	if layer != row.EffectiveLayer().Layer() {
		return teamSize{}, false
	}
	def, err := cat.Template(row.Name, layer)
	if err != nil {
		return teamSize{}, false
	}
	return teamSize{name: env.Display(filepath.Dir(path)), chars: check.TemplateSizeChars(cat, def)}, true
}

// validateRoleFile checks one role document as its own unit and returns what
// stops it, its size line when it is the effective document of its name, and
// whether that line is the list's. A document of a name that the other place
// holds is still checked (the screen can open that place), but it is not in the
// size list: the list names the effective document once (T13 R1).
func validateRoleFile(stdout io.Writer, env environment.Env, cat *catalog.Catalog, layer, path string) (int, roleSize, bool) {
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	text, err := cat.Reader().Read(document.Doc{Path: path})
	if err != nil {
		reportFile(stdout, env, path, err)
		return 1, roleSize{}, false
	}
	doc := check.Role(check.RoleInput{Catalog: cat, Place: layer, Name: name, Text: text})
	effective, ok := cat.Role(name)
	if !ok || effective.Path != path {
		// A document of a name the project also holds is not used: only what
		// stops it and the line that says so, not warnings about a guide nobody
		// reads (T13 R4).
		problems := make([]settings.Problem, 0, len(doc.Problems)+1)
		for _, problem := range doc.Problems {
			if problem.Sev == settings.Error {
				problems = append(problems, problem)
			}
		}
		problems = append(problems, settings.Problem{
			Sev:  settings.Warning,
			Text: i18n.Tf("validate.role_hidden", name),
		})
		return printRoleFindings(stdout, env, path, problems), roleSize{}, false
	}
	return printRoleFindings(stdout, env, path, doc.Problems),
		roleSize{name: cat.Display(path), chars: doc.Markdown.Chars}, true
}

// runValidate reads every settings file the way up does, shows one line per
// file, and fails when any of them is broken. It never touches Agent. After the
// files, it counts what the rules carry: where they came from, why they are
// there, and whether anything shows they were kept. That count is not a break:
// it changes no exit code.
func runValidate(env environment.Env, stdout io.Writer) error {
	cat := env.Catalog(source.Disk{})
	checked, problems := 0, 0
	var teams []teamSize
	var roles []roleSize
	ledger := &ledgerCheck{env: env}
	report := func(path string, err error) {
		checked++
		reportFile(stdout, env, path, err)
		if err != nil {
			problems++
		}
	}

	if path := filepath.Join(env.GlobalDir, "config.yaml"); isFile(path) {
		report(path, config.Validate(path))
	}
	for _, dir := range []string{env.GlobalDir, env.LocalDir} {
		if path := filepath.Join(dir, "profiles.yaml"); isFile(path) {
			reportProfileFile(stdout, env, path, report)
		}
	}
	reportLegacyProse(env, cat, report)
	for _, doc := range cat.SharedAgreements() {
		report(doc.Path, sharedAgreementError(cat, []document.Doc{doc}))
	}
	for _, layer := range []string{source.LayerGlobal, source.LayerLocal} {
		reportOldCommon(stdout, env, cat.LayerDir(layer))
		for _, row := range cat.Templates() {
			path := listingPath(row, layer)
			if path == "" {
				continue
			}
			checked++
			// The team template's own check: its team.yaml, its rules and the
			// documents its members read together. A role document's own
			// problems are not here; they are the role template's (d-a575).
			findings := teamFindingsFor(row, layer, check.Template(check.Input{Catalog: cat, Name: row.Name, Layer: layer}))
			stops := printFindings(stdout, env, path, findings)
			// The size belongs to the template the screen's list shows: the
			// effective place, once per name, even when the check stops it
			// (T13 R1).
			if size, ok := effectiveTeamSize(cat, env, row, layer, path); ok {
				teams = append(teams, size)
			}
			if stops > 0 {
				problems += stops
				continue
			}
			// The template reads: the tally is counted from it.
			r, err := validateTeam(cat, env.ProjectRoot, row.Name, layer)
			if err != nil {
				continue
			}
			printLedger(stdout, r.Instance.Template, ledger)
		}
	}
	// Every role document is its own unit, checked once however many teams use
	// it (d-a575): the section keeps a role document's own warnings out of the
	// team templates' sections.
	for _, layer := range []string{source.LayerGlobal, source.LayerLocal} {
		dir := filepath.Join(cat.LayerDir(layer), "roles")
		matches, _ := filepath.Glob(filepath.Join(dir, "*.md"))
		slices.Sort(matches)
		for _, path := range matches {
			checked++
			stops, size, ok := validateRoleFile(stdout, env, cat, layer, path)
			if stops > 0 {
				problems += stops
			}
			if ok {
				roles = append(roles, size)
			}
		}
	}

	field(stdout, label("checked"), strconv.Itoa(checked))
	field(stdout, label("problems"), strconv.Itoa(problems))
	printSize(stdout, teams, roles)
	if problems > 0 {
		return reportedError{err: errors.New("validate found problems"), code: 1}
	}
	return nil
}

// reportFile writes one settings file's own line: where it is, as a person
// writes it, whether it reads, and why it does not. A team template's findings
// come from internal/check; this is the config.yaml and profiles.yaml line.
func reportFile(stdout io.Writer, env environment.Env, path string, err error) {
	field(stdout, label("file"), env.Display(path))
	if err == nil {
		indentField(stdout, 1, label("result"), i18n.T("value.ok"))
		return
	}
	indentField(stdout, 1, label("result"), i18n.T("value.broken"))
	indentField(stdout, 1, label("detail"), breakLine(env, path, err))
}

// printFindings writes one template's findings under its file line, the way
// hergy validate has always written them: the result, then the sentences that
// stop it, then the warnings. It returns how many stop the template, which is
// what the problems count adds.
func printFindings(stdout io.Writer, env environment.Env, path string, findings []check.Finding) int {
	field(stdout, label("file"), env.Display(path))
	printed := cliFindings(findings)
	stops := 0
	for _, finding := range printed {
		if finding.Stops {
			stops++
		}
	}
	if stops > 0 {
		indentField(stdout, 1, label("result"), i18n.T("value.broken"))
	} else {
		indentField(stdout, 1, label("result"), i18n.T("value.ok"))
	}
	for _, finding := range printed {
		if finding.Stops {
			indentField(stdout, 1, label("detail"), cliFindingText(finding))
			continue
		}
		indentField(stdout, 1, label("warning"), cliFindingText(finding))
	}
	return stops
}

// cliFindingText is one finding as the command line writes it. A finding that
// comes from a role document's rule names that document before the sentence
// ("writer.yaml の規則 WRITE-7 が…"), so a person reading validate knows which
// document to fix (T13 R2). A screen already stands the file name beside the
// rule, so its sentences are the check's own.
func cliFindingText(finding check.Finding) string {
	if finding.RoleDoc == "" {
		return finding.Text
	}
	return i18n.Tf("validate.rule_doc", filepath.Base(finding.RoleDoc), finding.Text)
}

// printRoleFindings writes one role document's own check under its file line, in
// the section for role templates: the result, then what stops it, then the
// warnings (d-a575). The sentences are the role check's own and name no team:
// a problem a team's turns cause belongs to that team template's section.
func printRoleFindings(stdout io.Writer, env environment.Env, path string, problems []settings.Problem) int {
	field(stdout, label("file"), env.Display(path))
	stops := 0
	for _, problem := range problems {
		if problem.Sev == settings.Error {
			stops++
		}
	}
	if stops > 0 {
		indentField(stdout, 1, label("result"), i18n.T("value.broken"))
	} else {
		indentField(stdout, 1, label("result"), i18n.T("value.ok"))
	}
	for _, problem := range problems {
		if problem.Sev == settings.Error {
			indentField(stdout, 1, label("detail"), problem.Text)
			continue
		}
		indentField(stdout, 1, label("warning"), problem.Text)
	}
	return stops
}

// cliFindings is what hergy validate prints of what a check found. It is
// everything, except that a prompt that cannot be built shows its first stop
// alone and the warnings about the files hergy no longer reads (N1): the command
// line's own output stays as it was, while a screen shows every finding a
// template that reads gets.
func cliFindings(findings []check.Finding) []check.Finding {
	var first *check.Finding
	for i := range findings {
		if findings[i].Kind == check.KindPrompt && findings[i].Stops {
			first = &findings[i]
			break
		}
	}
	if first == nil {
		return findings
	}
	printed := []check.Finding{*first}
	for _, finding := range findings {
		if finding.Kind == check.KindOldFile {
			printed = append(printed, finding)
		}
	}
	return printed
}

// reportOldCommon warns about the layer's common/ directory, where the rules
// every team shared used to stand as a folder of files. Those rules go into a
// team's own agreement or a role document now (段 4, spec/32 D1). It is asked
// once for the layer rather than once per team, because the directory is the
// layer's, and it moves no exit code.
func reportOldCommon(w io.Writer, env environment.Env, dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "common", "*.yaml"))
	if len(matches) == 0 {
		return
	}
	field(w, label("warning"), i18n.Tf("validate.old_common",
		env.Display(filepath.Join(dir, "common"))))
}

// reportProfileFile writes one profiles.yaml's line and its warnings, from the
// same reading the WebUI shows: ReadAll gathers every problem in one pass, and
// the command line keeps its own output — the first thing that stops the file
// under the result, and the name warnings under it.
func reportProfileFile(stdout io.Writer, env environment.Env, path string, report func(string, error)) {
	text, err := os.ReadFile(path)
	if err != nil {
		report(path, err)
		return
	}
	_, problems := profilecheck.ReadAll(string(text), env.Display(path), agentcli.ProfileRules{})
	var stop error
	for _, problem := range problems {
		if problem.Sev == settings.Error {
			stop = errors.New(problem.Text)
			break
		}
	}
	report(path, stop)
	if stop != nil {
		return
	}
	warnings := make([]string, 0, len(problems))
	for _, problem := range problems {
		if problem.Sev == settings.Warning {
			warnings = append(warnings, problem.Text)
		}
	}
	slices.Sort(warnings)
	for _, warning := range warnings {
		indentField(stdout, 1, label("warning"), warning)
	}
}

// teamSize is one team template's own size (d-00a9): the prompt part of its
// rules and the words of its templates. The per-member totals are gone (d-b87a);
// the unit a person fixes is the template.
type teamSize struct {
	name  string
	chars int
}

// roleSize is one role document's own size: the part of it that goes into the
// prompt.
type roleSize struct {
	name  string
	chars int
}

// printSize writes what each template holds, after the rules count: the size
// of the team template's rules and templates, and of each role document, with
// the provisional limit beside each (d-b87a). A number over its limit is already
// a warning under the template it belongs to, so this section does not say it
// twice. The numbers move no exit code: a large guide is one to look at, not a
// broken one.
func printSize(w io.Writer, teams []teamSize, roles []roleSize) {
	if len(teams) == 0 && len(roles) == 0 {
		return
	}
	line := func(text string) { fmt.Fprintf(w, "%s\n", text) }
	line(i18n.T("validate.size_heading"))
	for _, team := range teams {
		line(i18n.Tf("validate.size_team", team.name, i18n.Number(team.chars), i18n.Number(check.TeamCharLimit)))
	}
	for _, role := range roles {
		line(i18n.Tf("validate.size_role", role.name, i18n.Number(role.chars), i18n.Number(check.RoleCharLimit)))
	}
	line(i18n.T("validate.size_note"))
}

// validateTeam builds one team from one layer the way up does.
func validateTeam(cat *catalog.Catalog, base domainplace.Project, name, layer string) (*app.Resolved, error) {
	def, err := cat.Template(name, layer)
	if err != nil {
		return nil, err
	}
	return app.BuildResolved(cat, base, def, def.Name.String())
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// sharedAgreementError is the sentence for one or more leftover shared
// agreements: the paths, and the two places a rule goes now, in the layer the
// first file was found in.
func sharedAgreementError(cat *catalog.Catalog, docs []document.Doc) error {
	return errors.New(check.SharedAgreementText(cat, docs))
}

func runUp(ctx context.Context, env environment.Env, opts *options.Up, stdout, stderr io.Writer) error {
	plan, err := app.StartInstance(ctx, app.StartInput{Env: env, Request: opts.Request,
		Command: hergyCommand(opts.Argv), RemoteDir: opts.Dir, Lang: opts.Lang,
		ReportRexResume: true, Observe: cliEvents(stdout, stderr, env)})
	if opts.Dry && err == nil {
		return dryPlan(stdout, env, plan, opts.JSON, opts.Timeout)
	}
	if child, ok := errors.AsType[*app.StartExit](err); ok {
		fail(stderr, err)
		return reportedError{err: err, code: child.Code}
	}
	return operationError(err)
}

// runProjects lists one directory's project in config.yaml and prints the entry.
func runProjects(env environment.Env, opts *options.Projects, stdout io.Writer) error {
	added, err := environment.AddProject(env, opts.Path)
	if err != nil {
		return err
	}
	key := "projects.added"
	if added.Already {
		key = "projects.already"
	}
	fmt.Fprintln(stdout, i18n.Tf(key, added.Entry, added.Config))
	return nil
}

func cliEvents(stdout, stderr io.Writer, env environment.Env) func(app.Event) {
	return func(event app.Event) {
		if event.Plan != nil {
			printHeader(stdout, event.Plan.Resolved, env, true)
			printResumePlan(stdout, event.Plan.Resume)
			printRexResumeWarnings(stderr, event.Plan.RexResumeWarnings)
		}
		if event.Text != "" {
			fmt.Fprint(stdout, event.Text)
		}
		if event.Applied != nil {
			member := event.Applied.Member
			fmt.Fprintln(stdout, i18n.Tf("apply.applied", member.Start.Short.String(), applyHowWord(member.Plan.Action())))
		}
		if event.Warning != "" {
			fmt.Fprintln(stderr, event.Warning)
		}
		if event.Cancelled {
			fmt.Fprint(stderr, i18n.T("launcher.interrupted"))
		}
		if event.Failure != nil {
			fail(stderr, event.Failure)
		}
		if event.Diagnostics != "" {
			fmt.Fprint(stderr, event.Diagnostics)
		}
	}
}

func operationError(err error) error {
	if op, ok := errors.AsType[*app.OperationError](err); ok {
		code := 1
		if op.Cancelled {
			code = 130
		}
		return reportedError{err: op.Err, code: code}
	}
	return err
}

// runDown turns the CLI word into an operation input and displays its result.
func runDown(ctx context.Context, env environment.Env, opts *options.Down, timeout int, stdout, stderr io.Writer) error {
	target, err := app.ResolveDown(opts.Target)
	if err != nil {
		return err
	}
	in := app.DownInput{Env: env, Target: target, Timeout: timeout, SelfPane: app.CurrentPane(),
		RequirePane: true, Dry: opts.Dry, PlanOnly: opts.JSON}
	in.Observe = func(event app.DownEvent) {
		if event.Plan != nil {
			printStopPlan(stdout, *event.Plan, env)
		}
		if event.Text != "" {
			fmt.Fprint(stdout, event.Text)
		}
		if event.Warning != "" {
			fmt.Fprintln(stderr, event.Warning)
		}
		if event.Failure != nil {
			fail(stderr, event.Failure)
		}
	}
	var result app.DownResult
	if target.IsWorker() {
		result, err = app.DownWorker(ctx, in)
	} else {
		result, err = app.DownInstance(ctx, in)
	}
	plan := result.Plan
	if opts.JSON && err == nil {
		return writeDownPlan(stdout, downPlan{Instance: plan.Instance.Instance.String(), Members: plan.Members, Workers: plan.Workers, Leftovers: hqLeftoversOf(result.Leftovers)})
	}
	if result.HasLeftovers {
		printLeftovers(stdout, result.Leftovers, plan.Owner, opts.Dry)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprint(stderr, i18n.T("launcher.interrupted"))
			return reportedError{err: context.Canceled, code: 130}
		}
		if result.OperationErr != nil {
			if !errors.Is(err, result.OperationErr) {
				return err
			}
			return reportedError{err: err, code: 1}
		}
		return err
	}
	if opts.Dry && (plan.Worker != nil || result.Closed.Members+result.Closed.Workers+result.Closed.Watchers > 0) {
		name := plan.Instance.Instance.String()
		if plan.Worker != nil {
			name = plan.Worker.Agent.String()
		}
		printNext(stdout, "down "+name)
	}
	if len(result.Children) > 0 {
		fmt.Fprintln(stdout, i18n.Tf("down.children_remaining", strings.Join(result.Children, ", ")))
	}
	if result.Next != "" {
		printNext(stdout, result.Next)
	}
	return nil
}

func printStopPlan(stdout io.Writer, plan app.DownPlan, env environment.Env) {
	switch {
	case plan.Worker != nil:
		field(stdout, label("worker"), plan.Worker.Agent.String())
		indentField(stdout, 1, label("team"), plan.Worker.Instance.String())
	case plan.Stopped:
		field(stdout, label("team"), plan.Instance.Instance.String())
	case plan.Reason != nil:
		field(stdout, label("team"), startedFrom(plan.Instance.Instance.String(), plan.Instance.Template))
		detail := plan.Reason.Error()
		if i := strings.Index(detail, "\nnext:"); i >= 0 {
			detail = detail[:i]
		}
		indentField(stdout, 1, label("detail"), strings.Join(strings.Fields(detail), " "))
		indentField(stdout, 1, label("note"), i18n.T("down.closes_by_name"))
	default:
		printHeader(stdout, plan.Built, env, true)
	}
}

// runStatus reports each member's and worker's live state, one "name: state"
// line each, then the judgement: who is waiting on the human, or that nobody is
// working. It only reads Agent, so it runs outside a Rex-managed pane too.
// With no team name it lists every running team, one block each.
func runStatus(env environment.Env, opts *options.Status, stdout, stderr io.Writer) error {
	rows, err := app.Status(context.Background(), app.StatusInput{MemberInput: memberInput(env, app.MemberInput{Instance: opts.Instance}, stdout, stderr), Now: screenClock})
	if err != nil {
		return err
	}
	if opts.Instance.String() != "" {
		one := rows[0]
		r := one.Instance.Built
		if opts.JSON {
			return writeJSON(stdout, statusJSONOf(one))
		}
		printHeader(stdout, r, env, true)
		for _, row := range one.Rows {
			field(stdout, row.Name, row.Text())
		}
		for _, relation := range one.Relations {
			field(stdout, relation.Kind, relation.Run.Instance)
		}
		for _, row := range one.Turn {
			field(stdout, row.Label, row.Value)
		}
		fmt.Fprint(stdout, one.NoWatcher)
		printUndelivered(stdout, one.Undelivered, "")
		for _, retry := range one.PromptRetries {
			fmt.Fprintln(stdout, retry)
		}
		if one.MoveHint != "" {
			fmt.Fprintln(stdout, one.MoveHint)
		}
		printRexResumeWarnings(stdout, one.RexResumeWarnings)
		if one.Judgement != "" {
			fmt.Fprintln(stdout, one.Judgement)
		}
		return nil
	}
	return printStatusInstances(stdout, rows, opts.JSON)
}
func printStatusInstances(stdout io.Writer, rows []app.InstanceStatus, asJSON bool) error {
	if len(rows) == 0 {
		if asJSON {
			return printStatusJSONList(stdout, nil)
		}
		fmt.Fprintln(stdout, i18n.T("status.none"))
		return nil
	}
	var teams []statusJSONInstance
	for i, one := range rows {
		entry := one.Instance
		if asJSON {
			teams = append(teams, statusJSONOf(one))
			continue
		}
		if i > 0 {
			fmt.Fprintln(stdout)
		}
		field(stdout, label("team"), startedFrom(entry.Name.String(), entry.Template))
		for _, relation := range one.Relations {
			indentField(stdout, 1, relation.Kind, relation.Run.Instance)
		}
		printUndelivered(stdout, one.Undelivered, "  ")
		for _, retry := range one.PromptRetries {
			fmt.Fprintln(stdout, "  "+retry)
		}
		if entry.Built == nil {
			if entry.Elsewhere {
				fmt.Fprintf(stdout, "  %s\n", i18n.T("status.template_elsewhere"))
			} else {
				indentField(stdout, 1, label("detail"), entry.Broken)
			}
			continue
		}
		indentField(stdout, 1, label("members"), strconv.Itoa(one.Members))
		indentField(stdout, 1, label("workers"), strconv.Itoa(one.Workers))
		if one.MoveHint != "" {
			fmt.Fprintf(stdout, "  %s\n", one.MoveHint)
		}
		printRexResumeWarnings(stdout, one.RexResumeWarnings)
		if one.Judgement != "" {
			fmt.Fprintf(stdout, "  %s\n", one.Judgement)
		}
	}
	if asJSON {
		return printStatusJSONList(stdout, teams)
	}
	return nil
}

func printUndelivered(stdout io.Writer, rows []status.Undelivered, indent string) {
	now := screenClock()
	for _, row := range rows {
		fmt.Fprintln(stdout, indent+row.Text(now))
	}
}

func statusJSONOf(one app.InstanceStatus) statusJSONInstance {
	entry := statusJSONInstance{Instance: one.Instance.Name.String(), Template: one.Instance.Template,
		Error: one.Instance.Broken, Watching: one.Watching, Relations: statusJSONRelations(one.Relations),
		Undelivered: one.Undelivered}
	if one.Instance.Built != nil {
		entry.Members = statusJSONRows(one.Rows)
		entry.RexResumeWarnings = one.RexResumeWarnings
	}
	return entry
}

// statusRowJSON is one status row as JSON: the state hergy status prints, and
// how long a working member's screen has stood (absent when hergy has not seen
// it before, or it changed).
type statusRowJSON struct {
	Name             string                 `json:"name"`
	State            string                 `json:"state"`
	UnchangedMinutes *int                   `json:"unchanged_minutes,omitempty"`
	Live             bool                   `json:"live"`
	Worker           bool                   `json:"worker,omitempty"`
	Recovery         *status.MemberRecovery `json:"recovery,omitempty"`
	Session          *status.Session        `json:"session,omitempty"`
}

func statusJSONRows(rows []status.Row) []statusRowJSON {
	out := make([]statusRowJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, statusRowJSON{
			Recovery: row.Recovery, Session: row.Session,
			Name: row.Name, State: row.WireState, UnchangedMinutes: row.UnchangedMinutes,
			Live: row.Live, Worker: row.Worker,
		})
	}
	return out
}

type statusRelationJSON struct {
	Kind string `json:"kind"`
	Team string `json:"team"`
}

func statusJSONRelations(relations []staffing.Counterpart) []statusRelationJSON {
	var out []statusRelationJSON
	for _, relation := range relations {
		out = append(out, statusRelationJSON{Kind: relation.Kind, Team: relation.Run.Instance})
	}
	return out
}

// statusJSONInstance is one team's rows: the team name, the template it was
// booted from (empty when that cannot be read, with the reason in Error).
type statusJSONInstance struct {
	Instance          string                     `json:"team"`
	Template          string                     `json:"definition,omitempty"`
	Error             string                     `json:"error,omitempty"`
	Members           []statusRowJSON            `json:"members"`
	Watching          bool                       `json:"watching"`
	RexResumeWarnings []display.RexResumeWarning `json:"rex_resume_warnings,omitempty"`
	Relations         []statusRelationJSON       `json:"relations,omitempty"`
	Undelivered       []status.Undelivered       `json:"undelivered,omitempty"`
}

// statusJSONList is status --json with no team name: every running team.
type statusJSONList struct {
	Instances []statusJSONInstance `json:"teams"`
}

func printStatusJSONList(w io.Writer, teams []statusJSONInstance) error {
	if teams == nil {
		teams = []statusJSONInstance{}
	}
	return writeJSON(w, statusJSONList{Instances: teams})
}

func writeJSON(w io.Writer, value any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

var screenClock = time.Now

// runFocus moves the focus to one member's pane.
func runFocus(env environment.Env, opts *options.Focus, stdout io.Writer) error {
	return app.Focus(context.Background(), app.FocusInput{MemberInput: memberInput(env, app.MemberInput{Instance: opts.Instance, Member: opts.Member}, stdout, io.Discard), Policy: app.FocusConfigured})
}
func runNudge(env environment.Env, opts *options.Nudge, stdout io.Writer) error {
	return app.Nudge(context.Background(), memberInput(env, app.MemberInput{Instance: opts.Instance, Member: opts.Member, Dry: opts.Dry}, stdout, io.Discard), opts.Body)
}
func runStop(env environment.Env, opts *options.Stop, stdout io.Writer) error {
	out, err := app.StopMember(context.Background(), memberInput(env, app.MemberInput{Instance: opts.Instance, Member: opts.Member, Dry: opts.Dry}, stdout, io.Discard))
	if out.Next != "" {
		printNext(stdout, out.Next)
	}
	return err
}

func memberInput(env environment.Env, in app.MemberInput, stdout, stderr io.Writer) app.MemberInput {
	in.Env = env
	in.RequirePane = true
	in.Observe = cliEvents(stdout, stderr, env)
	in.Timeout = staffing.StartupTimeout(in.Timeout)
	return in
}
func displayMemberResult(out app.MemberResult, err error, env environment.Env, dry, json bool, timeout int, stdout io.Writer) error {
	if err == nil && dry && out.Plan != nil {
		return dryPlan(stdout, env, out.Plan, json, timeout)
	}
	if out.Next != "" {
		printNext(stdout, out.Next)
	}
	return operationError(err)
}
func runRefresh(ctx context.Context, env environment.Env, opts *options.Refresh, stdout, stderr io.Writer) error {
	out, err := app.Refresh(ctx, memberInput(env, app.MemberInput{Instance: opts.Instance, Member: opts.Member, All: opts.All, Dry: opts.Dry, Timeout: opts.Timeout}, stdout, stderr))
	return displayMemberResult(out, err, env, opts.Dry, opts.JSON, opts.Timeout, stdout)
}
func runReprompt(ctx context.Context, env environment.Env, opts *options.Reprompt, stdout, stderr io.Writer) error {
	out, err := app.Reprompt(ctx, memberInput(env, app.MemberInput{Instance: opts.Instance, Member: opts.Member, All: opts.All, Dry: opts.Dry}, stdout, stderr))
	return displayMemberResult(out, err, env, opts.Dry, opts.JSON, options.DefaultTimeoutMS, stdout)
}
func runHire(ctx context.Context, env environment.Env, opts *options.Hire, stdout, stderr io.Writer) error {
	out, err := app.Hire(ctx, app.HireInput{MemberInput: memberInput(env, app.MemberInput{Instance: opts.Instance, Dry: opts.Dry, Timeout: opts.Timeout}, stdout, stderr), Name: opts.Name, Purpose: opts.Purpose, Task: opts.Task, From: opts.From})
	return displayMemberResult(out, err, env, opts.Dry, opts.JSON, opts.Timeout, stdout)
}

// dryPlan is the --dry output: the same plan as JSON with --json, and a
// readable form (the prompt verbatim) by default. next, when not empty, is the
// command the plan moves on to, printed last and only in the readable form.
func dryPlan(stdout io.Writer, env environment.Env, plan *app.Plan, json bool, timeout int) error {
	if json {
		return printPlanJSON(stdout, plan, timeout)
	}
	field(stdout, label("mode"), plan.Mode)
	printHeader(stdout, plan.Resolved, env, true)
	field(stdout, label("timeout"), strconv.Itoa(timeout))
	printResumePlan(stdout, plan.Resume)
	printRexResumeWarnings(stdout, plan.RexResumeWarnings)
	for i := range plan.Members {
		printMember(stdout, plan.Resolved, &plan.Members[i], env)
	}
	if plan.Next != "" {
		printNext(stdout, plan.Next)
	}
	return nil
}

func printResumePlan(w io.Writer, members []display.MemberResume) {
	for _, member := range members {
		field(w, member.Name, member.Description())
		for _, command := range member.Alternatives {
			fmt.Fprintln(w, command)
		}
	}
}

func printRexResumeWarnings(w io.Writer, warnings []display.RexResumeWarning) {
	for _, warning := range warnings {
		fmt.Fprintln(w, warning.Text())
	}
}

// printHeader is the short provenance every team command shows: the team it
// runs as, its version, and the files the effective values came from. show
// prints the template alone; a team command prints the team name, and the
// template behind it only when the two differ (I2). The description is not
// here: a team command shows a running team, and the description is read where
// a person picks or reads a template (d-5f55).
func printHeader(w io.Writer, r *app.Resolved, env environment.Env, withTeam bool) {
	def := r.Instance.Template
	if withTeam {
		// A team is called by its name. The template it was booted from is
		// named only when the two differ (I2).
		field(w, label("team"), startedFrom(r.Instance.Name.String(), def.Name.String()))
	} else {
		field(w, label("template"), def.Name.String())
	}
	field(w, label("version"), strconv.Itoa(def.Version))
	field(w, label("team_file"), env.Display(def.TeamYAML.String()))
	switch {
	case r.ProfilesYAML == "":
		field(w, label("profiles"), i18n.T("value.none"))
	case r.UsesProfiles():
		field(w, label("profiles"), displayPaths(r.ProfilesYAML, env))
	default:
		field(w, label("profiles"), i18n.Tf("value.unused", displayPaths(r.ProfilesYAML, env)))
	}
	if len(def.Ledger) > 0 {
		field(w, label("ledger"), ledgerText(def.Ledger))
	}
}

// startedFrom is how a running team is shown: its name, and the template it
// was booted from, only when the two differ (I2).
func startedFrom(team, template string) string {
	if team == template {
		return team
	}
	return i18n.Tf("note.started_from", team, template)
}

// printMember is one member: what it runs, where it runs, and the files its
// prompt was built from. With prompt, the expanded prompt is printed verbatim
// after the fields, so up --dry shows exactly what the agent would receive.
func printMember(w io.Writer, r *app.Resolved, member *staffing.MemberStart, env environment.Env) {
	field(w, label("member"), member.Name.String())
	indentField(w, 1, label("role"), member.Role)
	indentField(w, 1, label("kind"), member.Kind.String())
	if member.Profile != "" {
		if value, ok := r.Profiles[member.Profile]; ok {
			indentField(w, 1, label("profile"),
				i18n.Tf("value.profile_with_path", member.Profile, env.Display(value.Path)))
		}
	}
	if len(member.Args) > 0 {
		indentField(w, 1, label("args"), strings.Join(member.Args, " "))
	}
	if len(member.Env) > 0 {
		indentField(w, 1, label("env"), envSummary(member.Env))
	}
	indentField(w, 1, label("cwd"), env.Display(member.Cwd))
	if len(member.Turns) > 0 {
		indentField(w, 1, label("turns"), strings.Join(member.Turns, i18n.T("list.separator")))
	}
	if len(member.Workers) > 0 {
		indentField(w, 1, label("workers"), workersText(member.Workers))
	}
	if member.HasRole {
		indentField(w, 1, label("role_file"), env.Display(member.RoleDoc.Path))
	} else {
		indentField(w, 1, label("role_file"), i18n.T("value.none"))
	}
	if len(member.Read) > 0 {
		for _, doc := range member.Read {
			indentField(w, 1, label("reads"), env.Display(doc.Path))
		}
	} else {
		indentField(w, 1, label("reads"), i18n.T("value.none"))
	}
	if member.Instructions != nil {
		printInstructionDelivery(w, 1, member.Instructions)
	} else {
		printPrompt(w, 1, label("bootstrap_prompt"), member.Prompt)
	}
}

func printInstructionDelivery(w io.Writer, depth int, delivery *instructions.Delivery) {
	method := i18n.T("instructions.method." + string(delivery.Method))
	if delivery.Via != "" {
		method += " (" + delivery.Via + ")"
	}
	indentField(w, depth, label("instruction_delivery"), method)
	if delivery.Reason != "" {
		indentField(w, depth, label("instruction_reason"), delivery.ReasonDetail)
	}
	indentField(w, depth, label("instruction_refresh"), i18n.T("instructions.refresh."+string(delivery.Refresh)))
	printPrompt(w, depth, label("prompt"), delivery.Body)

	chat := label("bootstrap_prompt")
	prefix, full := strings.CutSuffix(delivery.Startup, delivery.Body)
	switch {
	case delivery.Startup == "":
		indentField(w, depth, chat, i18n.T("instructions.no_message"))
	case full && prefix == "":
		indentField(w, depth, chat, i18n.T("instructions.full_body"))
	case full:
		printPrompt(w, depth, chat, prefix+i18n.T("instructions.full_body"))
	default:
		printPrompt(w, depth, chat, delivery.Startup)
	}
}

// printPrompt prints the expanded prompt unescaped, as a block under the
// prompt field, indented one level past the member.
func printPrompt(w io.Writer, depth int, label, prompt string) {
	indentField(w, depth, label, "|")
	for line := range strings.SplitSeq(strings.TrimRight(prompt, "\n"), "\n") {
		if line == "" {
			fmt.Fprint(w, "\n")
			continue
		}
		fmt.Fprintln(w, strings.Repeat("  ", depth+1)+line)
	}
}

// printPlanJSON is the --dry output with --json: the expanded members as JSON.
func printPlanJSON(w io.Writer, dry *app.Plan, timeout int) error {
	plans := make([]map[string]any, len(dry.Members))
	for i := range dry.Members {
		plans[i] = dry.Members[i].ToPlan()
	}
	for i, member := range dry.Resume {
		plans[i]["resume"] = member.Description()
		if len(member.Alternatives) > 0 {
			plans[i]["resume_alternatives"] = member.Alternatives
		}
	}
	plan := map[string]any{
		"mode":               dry.Mode,
		"team":               dry.Resolved.Instance.Name,
		"startup_timeout_ms": timeout,
		"members":            plans,
	}
	if len(dry.RexResumeWarnings) != 0 {
		plan["rex_resume_warnings"] = dry.RexResumeWarnings
	}
	if def := dry.Resolved.Instance.Template; def != nil && len(def.Graph.DefinedEdges) > 0 {
		turns := make([]string, len(def.Graph.DefinedEdges))
		for i, turn := range def.Graph.DefinedEdges {
			turns[i] = turn.String()
		}
		plan["turns"] = turns
	}
	return writeJSON(w, plan)
}

// printNext names the command that moves on from what was just shown. The
// wording is not translated: next: stays next: in every language.
func printNext(w io.Writer, command string) {
	fmt.Fprintln(w, i18n.Tf("next", command))
}

// hergyCommand is a command line as it was typed, program name first. A message
// that says to run the same command again names it as it was typed, so a person
// can copy it.
func hergyCommand(argv []string) string {
	return strings.Join(append([]string{"hergy"}, argv...), " ")
}

// field writes one "name: value" line. depth is how many two-space levels to
// indent by.
func field(w io.Writer, name, value string) { indentField(w, 0, name, value) }

func indentField(w io.Writer, depth int, name, value string) {
	fmt.Fprintf(w, "%s%s: %s\n", strings.Repeat("  ", depth), name, value)
}

// label is one output field name in the language in use.
func label(key string) string { return i18n.T("label." + key) }

// displayPaths shows a comma-joined list of paths, each in its short form.
func displayPaths(joined string, env environment.Env) string {
	paths := strings.Split(joined, ", ")
	for i := range paths {
		paths[i] = env.Display(paths[i])
	}
	return strings.Join(paths, ", ")
}

// workersText is what show and up --dry print for workers: the purpose and
// profile of each worker pair, in the written order.
func workersText(workers []settings.WorkerSlot) string {
	parts := make([]string, len(workers))
	for i, worker := range workers {
		parts[i] = fmt.Sprintf(i18n.T("workers.allowed_item"), worker.Purpose, worker.Profile)
	}
	return strings.Join(parts, i18n.T("list.separator"))
}

func envSummary(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	// deterministic order
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return strings.Join(keys, ", ")
}

func reportLegacyProse(env environment.Env, cat *catalog.Catalog, report func(string, error)) {
	for _, dir := range []string{env.GlobalDir, env.LocalDir} {
		for _, pattern := range []string{"roles/*.yaml", "teams/*/agreement.yaml"} {
			paths, _ := filepath.Glob(filepath.Join(dir, pattern))
			for _, path := range paths {
				report(path, i18n.Errorf("error.legacy_prose", cat.Display(path)))
			}
		}
	}
}
