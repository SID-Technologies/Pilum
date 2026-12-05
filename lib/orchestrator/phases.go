package orchestrator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/types"
)

// deployPhaseTags start a recipe's deploy phase: from the first step with
// one of them, the rest of the recipe changes what's live.
var deployPhaseTags = []string{"deploy", "execute"}

// A run has two phases.
//
// The build phase is every step before a recipe's first deploy or execute
// step: building and pushing. It runs step by step across all services, so
// builds share workers and output. A build step still waits for the same
// step of what the service depends on, since a package can build against
// another's output (an api client, say).
//
// The deploy phase is the rest of each recipe. It runs in dependency waves:
// a wave starts once every service of the wave before it has finished its
// whole deploy phase, so a service goes live only after what it depends on
// is live, in every region.
//
// A failure stops only that service and what depends on it; unrelated
// services carry on, unless --fail-fast. always_run steps still run for a
// service that failed or was skipped.

// serviceSteps is a service's recipe steps, cut to --max-steps.
func (p *Pipeline) serviceSteps(svc serviceinfo.ServiceInfo) []recipe.Step {
	rec, ok := p.getRecipeForService(svc)
	if !ok {
		return nil
	}
	steps := rec.Steps
	if p.options.MaxSteps > 0 && p.options.MaxSteps < len(steps) {
		steps = steps[:p.options.MaxSteps]
	}
	return steps
}

// deployStart is the index of the first step of steps' deploy phase, or
// len(steps) when it has none.
func (p *Pipeline) deployStart(steps []recipe.Step) int {
	for i := range steps {
		if p.stepHasAnyTag(&steps[i], deployPhaseTags) {
			return i
		}
	}
	return len(steps)
}

func (p *Pipeline) buildPhase(svc serviceinfo.ServiceInfo) []recipe.Step {
	steps := p.serviceSteps(svc)
	return steps[:p.deployStart(steps)]
}

func (p *Pipeline) deployPhase(svc serviceinfo.ServiceInfo) []recipe.Step {
	steps := p.serviceSteps(svc)
	return steps[p.deployStart(steps):]
}

// deployWaves groups the services for the deploy phase: by dependency depth,
// or all together with --no-deps or when nothing depends on anything here.
func (p *Pipeline) deployWaves() ([][]serviceinfo.ServiceInfo, error) {
	if p.options.NoDeps {
		return [][]serviceinfo.ServiceInfo{p.services}, nil
	}
	waves, err := serviceinfo.CalculateWaves(p.services)
	if err != nil {
		return nil, err
	}
	if waves == nil {
		return [][]serviceinfo.ServiceInfo{p.services}, nil
	}
	return waves, nil
}

// runState is what has gone wrong so far, per service (by DisplayName).
type runState struct {
	failed  map[string]bool
	skipped map[string]string // Why
	stopped bool              // --fail-fast after a failure
}

func newRunState() *runState {
	return &runState{failed: map[string]bool{}, skipped: map[string]string{}}
}

// halted reports whether the service runs only always_run steps from now.
func (s *runState) halted(name string) bool {
	_, skipped := s.skipped[name]
	return s.stopped || s.failed[name] || skipped
}

// runPhases runs both phases and returns the run's error, if any.
func (p *Pipeline) runPhases() error {
	waves, err := p.deployWaves()
	if err != nil {
		return err
	}

	total := p.countRunnable(p.services, p.buildPhase)
	for _, wave := range waves {
		total += p.countRunnable(wave, p.deployPhase)
	}

	state := newRunState()
	display := 0
	p.runSteps(p.services, p.buildPhase, state, total, &display, 0, true)

	multi := len(waves) > 1
	for i, wave := range waves {
		waveNum := 0
		if multi {
			waveNum = i + 1
			if p.countRunnable(wave, p.deployPhase) > 0 {
				p.output.PrintPhaseHeader(fmt.Sprintf("Deploy wave %d/%d: %s", waveNum, len(waves), waveNames(wave)))
			}
		}
		p.skipDependents(wave, state)
		p.runSteps(wave, p.deployPhase, state, total, &display, waveNum, false)
	}

	return p.runError(state)
}

// waveNames lists a wave's services by name, each once.
func waveNames(wave []serviceinfo.ServiceInfo) string {
	var names []string
	for _, svc := range wave {
		if !slices.Contains(names, svc.Name) {
			names = append(names, svc.Name)
		}
	}
	return strings.Join(names, ", ")
}

// countRunnable counts the step indices of a phase at which some service has
// a step the tag filters keep.
func (p *Pipeline) countRunnable(services []serviceinfo.ServiceInfo, phase func(serviceinfo.ServiceInfo) []recipe.Step) int {
	count := 0
	for i := 0; ; i++ {
		seen, runnable := false, false
		for _, svc := range services {
			steps := phase(svc)
			if i >= len(steps) {
				continue
			}
			seen = true
			if !p.shouldSkipStep(&steps[i]) {
				runnable = true
			}
		}
		if !seen {
			return count
		}
		if runnable {
			count++
		}
	}
}

// skipDependents marks the services of a wave whose dependencies (any
// region of them) failed or were skipped.
func (p *Pipeline) skipDependents(wave []serviceinfo.ServiceInfo, state *runState) {
	if p.options.NoDeps {
		return
	}
	for _, svc := range wave {
		if state.halted(svc.DisplayName()) {
			continue
		}
		dep, why := p.brokenDependency(svc, state)
		if dep == "" {
			continue
		}
		state.skipped[svc.DisplayName()] = "dependency " + dep + " " + why
		p.output.PrintSkippedDependency(svc.DisplayName(), dep, why)
		p.recordSkipped(svc, "dependency "+dep+" "+why)
	}
}

// brokenDependency returns the first of svc's dependencies with an instance
// that failed or was skipped, and which of the two, or "".
func (p *Pipeline) brokenDependency(svc serviceinfo.ServiceInfo, state *runState) (dep, why string) {
	for _, name := range svc.DependsOn {
		for _, other := range p.services {
			if other.Name != name {
				continue
			}
			if state.failed[other.DisplayName()] {
				return name, "failed"
			}
			if _, skipped := state.skipped[other.DisplayName()]; skipped {
				return name, "was skipped"
			}
		}
	}
	return "", ""
}

// recordSkipped records a service that won't run the rest of its steps.
func (p *Pipeline) recordSkipped(svc serviceinfo.ServiceInfo, why string) {
	stepName := ""
	steps := p.deployPhase(svc)
	if len(steps) > 0 {
		stepName = steps[0].Name
	}
	p.resultsMu.Lock()
	p.results = append(p.results, types.TaskResult{
		ServiceName: svc.DisplayName(),
		StepName:    stepName,
		Skipped:     true,
		Error:       errors.New("skipped: %s", why),
	})
	p.resultsMu.Unlock()
}

// runSteps runs a phase's steps for services, step by step: step i of every
// service, then step i+1. A halted service runs only its always_run steps.
// wave is the deploy wave's number for dry-run output, or 0. gateBuilds
// runs a build-tagged step in dependency order.
func (p *Pipeline) runSteps(services []serviceinfo.ServiceInfo, phase func(serviceinfo.ServiceInfo) []recipe.Step,
	state *runState, total int, display *int, wave int, gateBuilds bool,
) {
	for i := 0; ; i++ {
		var tasks []stepTask
		names := make(map[string]bool)
		seen := false
		for _, svc := range services {
			steps := phase(svc)
			if i >= len(steps) {
				continue
			}
			seen = true
			step := &steps[i]
			if p.shouldSkipStep(step) {
				continue
			}
			if state.halted(svc.DisplayName()) && !step.AlwaysRun {
				p.noteStopped(svc, state)
				continue
			}
			names[step.Name] = true
			tasks = append(tasks, stepTask{service: svc, step: step})
		}
		if !seen {
			return
		}
		if len(tasks) == 0 {
			continue
		}

		*display++
		p.output.PrintStepHeader(*display, total, p.buildStepName(names))

		if gateBuilds && p.buildNeedsOrder(tasks) {
			p.runInDependencyOrder(tasks, state, wave)
			continue
		}
		p.runTasks(tasks, state, wave)
	}
}

// runTasks runs (or, on a dry run, prints) tasks in parallel and records
// which services failed.
func (p *Pipeline) runTasks(tasks []stepTask, state *runState, wave int) {
	if p.options.DryRun {
		p.dryRunTasks(tasks, wave)
		return
	}
	for _, r := range p.executeTasksParallel(tasks) {
		state.failed[r.ServiceName] = true
	}
	if p.options.FailFast && len(state.failed) > 0 {
		state.stopped = true
	}
}

// buildNeedsOrder reports a build-tagged step where one of the services
// depends on another, unless --no-deps.
func (p *Pipeline) buildNeedsOrder(tasks []stepTask) bool {
	if p.options.NoDeps {
		return false
	}
	build, deps := false, false
	for _, t := range tasks {
		build = build || p.stepHasAnyTag(t.step, []string{"build"})
		deps = deps || len(t.service.DependsOn) > 0
	}
	return build && deps
}

// runInDependencyOrder runs a step's tasks in dependency waves, skipping a
// service whose dependency failed or was skipped.
func (p *Pipeline) runInDependencyOrder(tasks []stepTask, state *runState, wave int) {
	services := make([]serviceinfo.ServiceInfo, len(tasks))
	byName := make(map[string]stepTask, len(tasks))
	for i, t := range tasks {
		services[i] = t.service
		byName[t.service.DisplayName()] = t
	}
	waves, err := serviceinfo.CalculateWaves(services)
	if err != nil || waves == nil {
		p.runTasks(tasks, state, wave)
		return
	}

	for i, group := range waves {
		p.output.PrintWaveHeader(i+1, len(waves))
		p.skipDependents(group, state)
		var run []stepTask
		for _, svc := range group {
			t := byName[svc.DisplayName()]
			if state.halted(svc.DisplayName()) && !t.step.AlwaysRun {
				continue
			}
			run = append(run, t)
		}
		if len(run) > 0 {
			p.runTasks(run, state, wave)
		}
	}
}

// noteStopped records, once, a service that --fail-fast kept from running
// its next step. Failed and skipped services are already recorded.
func (p *Pipeline) noteStopped(svc serviceinfo.ServiceInfo, state *runState) {
	name := svc.DisplayName()
	if !state.stopped || state.failed[name] {
		return
	}
	if _, skipped := state.skipped[name]; skipped {
		return
	}
	state.skipped[name] = "stopped after another service failed (--fail-fast)"
	p.output.PrintSkipped(name, "stopped: --fail-fast")
	p.recordSkipped(svc, state.skipped[name])
}

func (p *Pipeline) dryRunTasks(tasks []stepTask, wave int) {
	for _, t := range tasks {
		cmd := p.generateCommand(t.service, t.step)
		p.output.PrintDryRun(t.service.DisplayName(), t.step.Name, cmd)
		p.dryRunResults = append(p.dryRunResults, types.DryRunEntry{
			Service: t.service.DisplayName(),
			Step:    t.step.Name,
			Command: output.FormatCommand(cmd),
			Wave:    wave,
		})
	}
}

// runError is the run's error: each failed service with its cause, then
// the skipped ones with why. nil when everything ran.
func (p *Pipeline) runError(state *runState) error {
	if len(state.failed) == 0 && len(state.skipped) == 0 {
		return nil
	}

	// A service's first failure is its cause; an always_run step failing
	// after it shows in that step's output.
	var failed []types.TaskResult
	listed := make(map[string]bool)
	p.resultsMu.Lock()
	for _, r := range p.results {
		if !r.Success && !r.Skipped && !listed[r.ServiceName] {
			listed[r.ServiceName] = true
			failed = append(failed, r)
		}
	}
	p.resultsMu.Unlock()

	var msg strings.Builder
	err := failedError(failed)
	if err != nil {
		msg.WriteString(err.Error())
	}

	skipped := make([]string, 0, len(state.skipped))
	for name := range state.skipped {
		skipped = append(skipped, name)
	}
	slices.Sort(skipped)
	if len(skipped) > 0 {
		if msg.Len() > 0 {
			msg.WriteString("\n")
		}
		msg.WriteString("skipped: ")
		msg.WriteString(strings.Join(skipped, ", "))
		for _, name := range skipped {
			msg.WriteString("\n  ")
			msg.WriteString(name)
			msg.WriteString(": ")
			msg.WriteString(state.skipped[name])
		}
	}
	return errors.New("%s", msg.String())
}
