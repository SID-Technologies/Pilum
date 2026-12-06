package orchestrator

import (
	"fmt"
	"strings"

	"github.com/sid-technologies/pilum/ingredients/build"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/recipe"
	"github.com/sid-technologies/pilum/lib/recipevars"
	"github.com/sid-technologies/pilum/lib/registry"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// shouldSkipStep checks if a step should be skipped based on tag filters.
func (p *Pipeline) shouldSkipStep(step *recipe.Step) bool {
	// If OnlyTags is set, step must have at least one matching tag
	if len(p.options.OnlyTags) > 0 {
		if !p.stepHasAnyTag(step, p.options.OnlyTags) {
			return true
		}
	}

	// If ExcludeTags is set, skip steps that have any excluded tag
	if len(p.options.ExcludeTags) > 0 {
		if p.stepHasAnyTag(step, p.options.ExcludeTags) {
			return true
		}
	}

	return false
}

// CheckTagFilters fails when --only-tags/--exclude-tags leave no step to run
// for any service. Those used to print "0/0 services completed successfully"
// and exit 0, so a typo in a tag made a CI deploy green while nothing shipped.
// Some services ending up with no steps is fine (--only-tags execute in a
// mixed monorepo); none at all is not.
//
// When the filters are the command's own defaults (TagsImplied: `pilum build`
// on services with nothing to build), that is not a mistake: it reports
// nothingToRun and no error.
func (p *Pipeline) CheckTagFilters() (nothingToRun bool, err error) {
	if len(p.options.OnlyTags) == 0 && len(p.options.ExcludeTags) == 0 {
		return false, nil
	}

	maxSteps := p.findMaxSteps()
	if maxSteps == 0 || p.countRunnable(p.services, p.serviceSteps) > 0 {
		return false, nil
	}

	msg := p.noStepsSelectedMessage(maxSteps)
	if p.options.TagsImplied {
		output.Info("Nothing to run: this command's default %s", msg)
		return true, nil
	}

	return false, errors.New("%s", msg)
}

// noStepsSelectedMessage explains why the tag filters selected no step: the
// filters as given, and the tags the selected services' recipes do have, so a
// typo is obvious.
func (p *Pipeline) noStepsSelectedMessage(maxSteps int) string {
	var filters []string
	if len(p.options.OnlyTags) > 0 {
		filters = append(filters, "--only-tags "+strings.Join(p.options.OnlyTags, ","))
	}
	if len(p.options.ExcludeTags) > 0 {
		filters = append(filters, "--exclude-tags "+strings.Join(p.options.ExcludeTags, ","))
	}

	verb := "matches no step"
	if len(filters) > 1 {
		verb = "leave no step to run"
	}

	tags := p.recipeTags(maxSteps)
	if len(tags) == 0 {
		return fmt.Sprintf("%s %s; the recipes' steps have no tags", strings.Join(filters, " "), verb)
	}

	return fmt.Sprintf("%s %s; the recipes' tags are %s", strings.Join(filters, " "), verb, strings.Join(tags, ", "))
}

// recipeTags lists the tags on the selected services' steps (up to maxSteps),
// lowercased, in the order they first appear.
func (p *Pipeline) recipeTags(maxSteps int) []string {
	seen := make(map[string]bool)
	var tags []string
	for _, svc := range p.services {
		rec, exists := p.getRecipeForService(svc)
		if !exists {
			continue
		}
		for i := 0; i < len(rec.Steps) && i < maxSteps; i++ {
			for _, tag := range rec.Steps[i].Tags {
				lower := strings.ToLower(tag)
				if seen[lower] {
					continue
				}
				seen[lower] = true
				tags = append(tags, lower)
			}
		}
	}

	return tags
}

// stepHasAnyTag checks if a step has any of the specified tags.
func (*Pipeline) stepHasAnyTag(step *recipe.Step, tags []string) bool {
	for _, stepTag := range step.Tags {
		stepTagLower := strings.ToLower(stepTag)
		for _, tag := range tags {
			if stepTagLower == strings.ToLower(tag) {
				return true
			}
		}
	}
	return false
}

// buildStepName creates display name from step names.
func (*Pipeline) buildStepName(names map[string]bool) string {
	if len(names) == 1 {
		for name := range names {
			return name
		}
	}
	var parts []string
	for name := range names {
		parts = append(parts, name)
	}
	return strings.Join(parts, " / ")
}

// generateCommand creates the command for a step based on step name and provider.
func (p *Pipeline) generateCommand(svc serviceinfo.ServiceInfo, step *recipe.Step) any {
	// If step has explicit command, use it (with variable substitution)
	if step.Command != nil {
		return p.substituteVars(step.Command, svc)
	}

	// Look up handler from registry
	handler, found := p.registry.GetHandler(step.Name, svc.Provider)
	if !found {
		// Unknown step - let it pass (might be handled elsewhere)
		return nil
	}

	ctx := registry.StepContext{
		Service:      svc,
		ImageName:    p.imageNames[svc.DisplayName()],
		Tag:          build.ResolveTag(svc, p.options.Tag),
		Registry:     svc.RegistryName,
		TemplatePath: p.templateDir(),
	}

	result := handler(ctx)

	// Guard against Go's nil interface trap: a typed nil (e.g., nil []string)
	// wrapped in an any interface is NOT == nil. Check concrete types explicitly.
	if result == nil {
		return nil
	}
	switch v := result.(type) {
	case []string:
		if v == nil {
			return nil
		}
	case []any:
		if v == nil {
			return nil
		}
	default:
		// Any other result is returned as is.
	}

	return result
}

// substituteVars fills in a step command's ${...} variables (see recipevars).
// ValidateServices has already checked every command, so an error here
// means the config changed mid-run; the step is then given no command and
// a warning, as a missing handler is.
func (p *Pipeline) substituteVars(cmd any, svc serviceinfo.ServiceInfo) any {
	result, err := p.variables(svc).Substitute(cmd)
	if err != nil {
		output.Warning("%s: %s", svc.DisplayName(), err)
		return nil
	}
	return result
}

// variables collects the values a service's step commands can use.
func (p *Pipeline) variables(svc serviceinfo.ServiceInfo) *recipevars.Values {
	var rec *recipe.Recipe
	found, ok := p.getRecipeForService(svc)
	if ok {
		rec = &found
	}
	image := build.ResolveImageName(svc, svc.RegistryName, p.options.Tag)
	return recipevars.New(svc, rec, image, build.ResolveTag(svc, p.options.Tag))
}

// getRecipeForService finds the recipe for a service (see recipe.Index.Lookup).
// ValidateServices has already rejected services without one.
func (p *Pipeline) getRecipeForService(svc serviceinfo.ServiceInfo) (recipe.Recipe, bool) {
	return p.recipes.Find(&svc)
}

// findMaxSteps returns the max number of steps across all recipes.
func (p *Pipeline) findMaxSteps() int {
	maxSteps := 0
	for _, svc := range p.services {
		recipe, exists := p.getRecipeForService(svc)
		if !exists {
			continue
		}
		if len(recipe.Steps) > maxSteps {
			maxSteps = len(recipe.Steps)
		}
	}
	// Limit to MaxSteps if set
	if p.options.MaxSteps > 0 && p.options.MaxSteps < maxSteps {
		maxSteps = p.options.MaxSteps
	}
	return maxSteps
}
