package orchestrator

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/types"

	"github.com/stretchr/testify/require"
)

// tagRecipes is a recipe with one step per tag. Each step would fail if it
// ran, so a test can tell that a run selected nothing.
func tagRecipes(provider string, tags ...string) []recipe.Info {
	steps := make([]recipe.Step, len(tags))
	for i, tag := range tags {
		steps[i] = recipe.Step{Name: "step " + tag, Command: "false", ExecutionMode: "root", Tags: []string{tag}}
	}

	return []recipe.Info{{Provider: provider, Recipe: recipe.Recipe{Name: provider, Provider: provider, Steps: steps}}}
}

func TestRunFailsWhenTagFiltersSelectNoStep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		opts types.PipelineOptions
		want string
	}{
		{
			name: "typo in only-tags",
			opts: types.PipelineOptions{OnlyTags: []string{"depoly"}},
			want: "--only-tags depoly matches no step; the recipes' tags are build, push, deploy",
		},
		{
			name: "only and exclude cancel out",
			opts: types.PipelineOptions{OnlyTags: []string{"deploy"}, ExcludeTags: []string{"deploy"}},
			want: "--only-tags deploy --exclude-tags deploy leave no step to run; the recipes' tags are build, push, deploy",
		},
		{
			name: "exclude everything",
			opts: types.PipelineOptions{ExcludeTags: []string{"build", "push", "deploy"}},
			want: "--exclude-tags build,push,deploy matches no step",
		},
		{
			name: "dry run fails the same way",
			opts: types.PipelineOptions{OnlyTags: []string{"depoly"}, DryRun: true},
			want: "--only-tags depoly matches no step",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			services := []serviceinfo.ServiceInfo{{Name: "web", Provider: "test"}}
			p := NewPipeline(services, tagRecipes("test", "build", "push", "deploy"), tt.opts)

			err := p.Run()
			require.ErrorContains(t, err, tt.want)
			require.Empty(t, p.Results())
			require.Empty(t, p.dryRunResults)
		})
	}
}

func TestRunAllowsImpliedTagFiltersThatSelectNoStep(t *testing.T) {
	t.Parallel()

	// `pilum build` on a service that only deploys a pre-built image: nothing
	// to build is not the user's mistake.
	services := []serviceinfo.ServiceInfo{{Name: "web", Provider: "test"}}
	p := NewPipeline(services, tagRecipes("test", "deploy"), types.PipelineOptions{
		OnlyTags:    []string{"build"},
		TagsImplied: true,
	})

	require.NoError(t, p.Run())
	require.Empty(t, p.Results())
}

func TestRunAllowsFiltersThatSelectStepsForSomeServices(t *testing.T) {
	t.Parallel()

	// --only-tags execute in a monorepo where only the job has an execute step.
	services := []serviceinfo.ServiceInfo{
		{Name: "web", Provider: "svc"},
		{Name: "migrate", Provider: "job"},
	}
	recipes := append(tagRecipes("svc", "build", "deploy"), tagRecipes("job", "build", "deploy", "execute")...)
	p := NewPipeline(services, recipes, types.PipelineOptions{OnlyTags: []string{"execute"}, DryRun: true})

	require.NoError(t, p.Run())
	require.Equal(t, []types.DryRunEntry{{Service: "migrate", Step: "step execute", Command: "false"}}, p.dryRunResults)
}

func TestCheckTagFiltersWithoutFilters(t *testing.T) {
	t.Parallel()

	// No filters: a service without a recipe is validation's error to report,
	// not a tag filter's.
	services := []serviceinfo.ServiceInfo{{Name: "web", Provider: "nope"}}
	p := NewPipeline(services, tagRecipes("test", "deploy"), types.PipelineOptions{})

	nothingToRun, err := p.CheckTagFilters()
	require.NoError(t, err)
	require.False(t, nothingToRun)
}

func TestNoStepsSelectedMessageWithUntaggedSteps(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{{Name: "web", Provider: "test"}}
	recipes := []recipe.Info{{Provider: "test", Recipe: recipe.Recipe{
		Name: "test", Provider: "test", Steps: []recipe.Step{{Name: "deploy", Command: "false"}},
	}}}
	p := NewPipeline(services, recipes, types.PipelineOptions{OnlyTags: []string{"deploy"}})

	require.Equal(t, "--only-tags deploy matches no step; the recipes' steps have no tags", p.noStepsSelectedMessage(1))
}
