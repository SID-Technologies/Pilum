package orchestrator

import (
	"fmt"
	"sync"

	"github.com/sid-technologies/pilum/ingredients/aws"
	"github.com/sid-technologies/pilum/ingredients/build"
	"github.com/sid-technologies/pilum/ingredients/docker"
	"github.com/sid-technologies/pilum/ingredients/gcp"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/recipe"
	"github.com/sid-technologies/pilum/lib/recipevars"
	"github.com/sid-technologies/pilum/lib/registry"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/sysinfo"
	"github.com/sid-technologies/pilum/lib/types"
)

// Pipeline executes deployment pipelines for multiple services.
type Pipeline struct {
	services      []serviceinfo.ServiceInfo
	recipes       *recipe.Index
	imageNames    map[string]string // service DisplayName() -> image name (region-qualified, since multi-region instances share Name)
	options       types.PipelineOptions
	output        *output.PipelineOutput
	results       []types.TaskResult
	resultsMu     sync.Mutex
	registry      *registry.CommandRegistry
	dryRunResults []types.DryRunEntry

	// depErr is why depends_on couldn't be ordered (a cycle), or nil.
	depErr error

	// dockerResources is what the docker daemon reports (the VM on Docker
	// Desktop). Zero when no step needs docker or on dry runs.
	dockerResources sysinfo.DockerResources
}

// warnUnbuiltDependencies reports dependencies that nothing in this run
// provides.
//
// Selecting a subset is normal -- `pilum deploy <svc>` is a supported thing to
// do -- but it silently means the dependency is NOT built or updated. That is
// how a service kept redeploying from a stale pinned image for months while
// every run printed a green success summary. Deploying a subset should be a
// choice the operator sees, not an omission they infer.
func (p *Pipeline) recordUnbuiltDependencies(services []serviceinfo.ServiceInfo) {
	selected := make(map[string]bool, len(services))
	for _, svc := range services {
		selected[svc.Name] = true
	}

	for _, svc := range services {
		for _, dep := range svc.DependsOn {
			if selected[dep] {
				continue
			}

			p.output.NoteUnbuiltDependency(svc.Name, dep)
		}
	}
}

// NewPipeline creates a new deployment pipeline.
func NewPipeline(services []serviceinfo.ServiceInfo, recipes []recipe.Info, opts types.PipelineOptions) *Pipeline {
	// Initialize command registry with default handlers
	cmdRegistry := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(cmdRegistry)

	// Sort services by dependencies (topological order)
	// Only a cycle fails here; CheckDependencies reports it before anything
	// runs.
	sortedServices, depErr := serviceinfo.SortByDependencies(services)
	if depErr != nil {
		sortedServices = services
	} else if hasDependencies(services) {
		output.Debugf("Services sorted by dependencies")
	}

	p := &Pipeline{
		services:   sortedServices,
		recipes:    recipe.NewIndex(recipes),
		imageNames: make(map[string]string),
		options:    opts,
		output:     output.NewPipelineOutput(),
		registry:   cmdRegistry,
		depErr:     depErr,
	}

	p.recordUnbuiltDependencies(services)

	// Calculate max name length for output alignment (use DisplayName for multi-region)
	maxLen := 0
	for _, svc := range services {
		displayName := svc.DisplayName()
		if len(displayName) > maxLen {
			maxLen = len(displayName)
		}
	}
	p.output.SetMaxNameLength(maxLen + 2)

	return p
}

// Run executes the full deployment pipeline.
func (p *Pipeline) Run() error {
	if len(p.services) == 0 {
		fmt.Println("No services to deploy")
		return nil
	}

	// Validate all services before execution
	if err := p.ValidateServices(); err != nil {
		return err
	}
	if err := p.CheckDependencies(); err != nil {
		return err
	}

	// Find max steps
	maxSteps := p.findMaxSteps()
	if maxSteps == 0 {
		fmt.Println("No recipe steps found for services")
		return nil
	}

	nothingToRun, err := p.CheckTagFilters()
	if err != nil {
		return err
	}
	if nothingToRun {
		return nil
	}

	// Pre-calculate image names for all services. Keyed by DisplayName(), not
	// Name: multi-region instances of the same service share Name but must
	// resolve to different region-scoped image names (GCP embeds the region
	// in the registry host), so keying by Name alone would collide and leave
	// every region reading whichever instance's image name was computed last.
	for _, svc := range p.services {
		_, imageName := build.GenerateBuildCommand(svc, svc.RegistryName, p.options.Tag)
		p.imageNames[svc.DisplayName()] = imageName
	}

	// Runs after image names are known so generated docker commands are complete.
	if err := p.preflight(maxSteps); err != nil {
		return err
	}

	p.output.PrintHeader(fmt.Sprintf("Deploying %d service(s)", len(p.services)))

	// Fill shared build caches once, so parallel builds don't each compile
	// the same dependencies.
	p.warm(maxSteps)

	// Build, then deploy in dependency waves (see phases.go). A failure
	// stops that service and its dependents; the summary still prints, and
	// the run's error names what failed and what was skipped.
	runErr := p.runPhases()

	// Dry-run JSON: emit collected entries instead of the normal summary
	if p.options.DryRun && output.IsJSON() {
		output.JSON(struct {
			DryRun bool                `json:"dry_run"`
			Steps  []types.DryRunEntry `json:"steps"`
		}{true, p.dryRunResults})
		return nil
	}

	if p.options.DryRun {
		services, steps := p.dryRunCounts()
		p.output.PrintDryRunComplete(services, steps)
		return nil
	}

	p.output.PrintComplete(p.results)
	return runErr
}

// dryRunCounts returns how many services have a step in the dry run, and how
// many steps would run. The shared cache warm-up is not a service's step, so
// it counts toward neither.
func (p *Pipeline) dryRunCounts() (services, steps int) {
	seen := make(map[string]bool)
	for _, entry := range p.dryRunResults {
		if entry.Step == warmStepName {
			continue
		}
		seen[entry.Service] = true
		steps++
	}

	return len(seen), steps
}

// ValidateServices checks every service the way `pilum check` does: base
// fields, a matching recipe, the recipe's required fields, variables and the
// Dockerfile. Run it before the lock, so an invalid config exits 2 and never
// reaches a cloud CLI. A required field left out (a missing project) would
// otherwise be dropped from the command, and gcloud would use its default.
func (p *Pipeline) ValidateServices() error {
	for _, svc := range p.services {
		// Base validation (name, provider required)
		if err := svc.Validate(); err != nil {
			return errors.Wrap(err, "service '%s' validation failed", svc.Name)
		}

		rec, err := p.recipes.Lookup(&svc)
		if err != nil {
			return errors.Wrap(err, "service '%s'", svc.Name)
		}

		err = rec.ValidateService(&svc)
		if err != nil {
			return errors.Wrap(err, "service '%s'", svc.Name)
		}

		err = p.validateMIGTemplateName(svc, rec)
		if err != nil {
			return errors.Wrap(err, "service '%s' validation failed", svc.Name)
		}

		err = aws.ValidateLambda(svc)
		if err != nil {
			return errors.Wrap(err, "service '%s' validation failed", svc.Name)
		}

		err = recipevars.Check(&rec, p.variables(svc), nil)
		if err != nil {
			return errors.Wrap(err, "service '%s'", svc.Name)
		}

		err = p.validateDockerfile(svc, rec)
		if err != nil {
			return errors.Wrap(err, "service '%s'", svc.Name)
		}

		if rec.Provider == "azure" && len(svc.Secrets) > 0 {
			return errors.New("service '%s': secrets are not supported for Azure Container Apps yet; remove them and manage them with 'az containerapp secret set'", svc.Name)
		}

		if p.needsReleaseVersion(svc, rec) {
			return errors.New("service '%s': a homebrew release needs a version; pass --tag or set version: in pilum.yaml", svc.Name)
		}
	}
	return nil
}

// validateDockerfile finds the service's Dockerfile before anything runs,
// when its recipe builds an image in this run. Without it the build step's
// handler returns no command, which the pipeline treats as success.
func (p *Pipeline) validateDockerfile(svc serviceinfo.ServiceInfo, rec recipe.Recipe) error {
	for i := range rec.Steps {
		if rec.Steps[i].Name != "build docker image" || p.shouldSkipStep(&rec.Steps[i]) {
			continue
		}
		_, _, err := docker.ResolveDockerfile(svc, p.templateDir())
		return err
	}
	return nil
}

// templateDir is where Dockerfile templates live, relative to the project root.
func (p *Pipeline) templateDir() string {
	if p.options.TemplatePath != "" {
		return p.options.TemplatePath
	}
	return docker.DefaultTemplateDir
}

// validateMIGTemplateName rejects a tag that can't name a release template
// (such as "latest") before anything is built. Its handlers would otherwise
// return no command, which the pipeline treats as a step that succeeded.
func (p *Pipeline) validateMIGTemplateName(svc serviceinfo.ServiceInfo, rec recipe.Recipe) error {
	if svc.RecipeKey() != "gcp-mig-container" {
		return nil
	}
	for i := range rec.Steps {
		if rec.Steps[i].Name != "create instance template" || p.shouldSkipStep(&rec.Steps[i]) {
			continue
		}
		base := gcp.ParseMIGConfig(svc.Config).TemplateBase
		_, err := gcp.MIGTemplateName(base, build.ResolveTag(svc, p.options.Tag))
		return err
	}
	return nil
}

// needsReleaseVersion reports a homebrew service that would run with no
// version: its archives, release URLs and formula are all named after the
// tag, and "latest" names no GitHub release.
func (p *Pipeline) needsReleaseVersion(svc serviceinfo.ServiceInfo, rec recipe.Recipe) bool {
	if rec.Provider != "homebrew" || build.ResolveTag(svc, p.options.Tag) != "latest" {
		return false
	}
	for i := range rec.Steps {
		if !p.shouldSkipStep(&rec.Steps[i]) {
			return true
		}
	}
	return false
}

// CheckDependencies fails when depends_on can't be ordered (a cycle), unless
// --no-deps ignores it. Nothing should run then, a dry run included: the
// deploy waves can't be built.
func (p *Pipeline) CheckDependencies() error {
	if p.depErr == nil || p.options.NoDeps {
		return nil
	}
	return errors.Wrap(p.depErr, "depends_on can't be ordered; break the cycle, or pass --no-deps to ignore depends_on")
}

// Results returns the collected task results after a run.
func (p *Pipeline) Results() []types.TaskResult {
	return p.results
}

// hasDependencies returns true if any service has dependencies.
func hasDependencies(services []serviceinfo.ServiceInfo) bool {
	for _, svc := range services {
		if len(svc.DependsOn) > 0 {
			return true
		}
	}
	return false
}
