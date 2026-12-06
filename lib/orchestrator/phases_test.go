package orchestrator

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/types"

	"github.com/stretchr/testify/require"
)

func shStep(name, script string, tags ...string) recipe.Step {
	return recipe.Step{Name: name, Command: []string{"sh", "-c", script}, ExecutionMode: "root", Tags: tags, Timeout: 10}
}

func recipeFor(provider string, steps ...recipe.Step) recipe.Info {
	return recipe.Info{Provider: provider, Recipe: recipe.Recipe{Name: provider, Provider: provider, Steps: steps}}
}

func runOpts() types.PipelineOptions {
	return types.PipelineOptions{Tag: "v1", Timeout: 15, MaxWorkers: 4, NoWarm: true}
}

// touched reports whether a marker file exists.
func touched(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return err == nil
}

// A failure in one service no longer stops an unrelated one halfway: c
// still routes traffic after a fails its deploy.
func TestUnrelatedServiceFinishesItsDeploy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{{Name: "a", Provider: "bad"}, {Name: "c", Provider: "good"}}
	recipes := []recipe.Info{
		recipeFor("bad", shStep("deploy", "false", "deploy"), shStep("traffic", "touch "+dir+"/a", "deploy")),
		recipeFor("good", shStep("deploy", "true", "deploy"), shStep("traffic", "touch "+dir+"/c", "deploy")),
	}

	p := NewPipeline(services, recipes, runOpts())
	err := p.Run()
	require.ErrorContains(t, err, "failed: a")
	require.True(t, touched(t, dir+"/c"), "c's traffic step should run")
	require.False(t, touched(t, dir+"/a"), "a stops after its failed step")
}

// --fail-fast keeps the old behavior: everything stops at the first failure,
// and the stopped services are reported as skipped.
func TestFailFastStopsEveryService(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{{Name: "a", Provider: "bad"}, {Name: "c", Provider: "good"}}
	recipes := []recipe.Info{
		recipeFor("bad", shStep("deploy", "false", "deploy"), shStep("traffic", "true", "deploy")),
		recipeFor("good", shStep("deploy", "true", "deploy"), shStep("traffic", "touch "+dir+"/c", "deploy")),
	}

	opts := runOpts()
	opts.FailFast = true
	p := NewPipeline(services, recipes, opts)
	err := p.Run()
	require.ErrorContains(t, err, "failed: a")
	require.ErrorContains(t, err, "skipped: c")
	require.False(t, touched(t, dir+"/c"))
}

// A dependent's deploy waits for its dependency's whole deploy phase, not
// only the same step: b's deploy runs after a's traffic step.
func TestDependentWaitsForTheWholeDeployPhase(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "a", Provider: "test"},
		{Name: "b", Provider: "test", DependsOn: []string{"a"}},
	}
	recipes := []recipe.Info{recipeFor("test",
		shStep("deploy", `if [ "${name}" = b ]; then test -f `+dir+`/a-traffic; fi`, "deploy"),
		shStep("traffic", `if [ "${name}" = a ]; then sleep 0.2; touch `+dir+`/a-traffic; fi`, "deploy"),
	)}

	p := NewPipeline(services, recipes, runOpts())
	require.NoError(t, p.Run())
}

// A dependency that fails a later deploy step (traffic) keeps its
// dependents from deploying at all.
func TestDependencyFailingLaterStepSkipsDependents(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "a", Provider: "test"},
		{Name: "b", Provider: "test", DependsOn: []string{"a"}},
		{Name: "d", Provider: "test", DependsOn: []string{"b"}},
	}
	recipes := []recipe.Info{recipeFor("test",
		shStep("deploy", "touch "+dir+"/${name}", "deploy"),
		shStep("traffic", `test "${name}" != a`, "deploy"),
	)}

	p := NewPipeline(services, recipes, runOpts())
	err := p.Run()
	require.ErrorContains(t, err, "failed: a")
	require.ErrorContains(t, err, "b: dependency a failed")
	require.ErrorContains(t, err, "d: dependency b was skipped")
	require.False(t, touched(t, dir+"/b"), "b must not deploy")
	require.False(t, touched(t, dir+"/d"))

	b := findResult(p.Results(), "b")
	require.NotNil(t, b)
	require.True(t, b.Skipped)
}

// Steps line up by phase, not by position: a one-step build recipe's deploy
// isn't run alongside (or held up by) a three-step recipe's push, and one
// service's failed build doesn't skip the other's deploy.
func TestPhasesAlignMixedRecipes(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{{Name: "fn", Provider: "zip"}, {Name: "api", Provider: "image"}}
	recipes := []recipe.Info{
		recipeFor("zip", shStep("build", "true", "build"), shStep("deploy", "touch "+dir+"/fn", "deploy")),
		recipeFor("image",
			shStep("build binary", "true", "build"),
			shStep("build image", "false", "build"),
			shStep("push", "true", "push"),
			shStep("deploy", "touch "+dir+"/api", "deploy"),
		),
	}

	p := NewPipeline(services, recipes, runOpts())
	err := p.Run()
	require.ErrorContains(t, err, "failed: api")
	require.True(t, touched(t, dir+"/fn"), "fn deploys although api's build failed")
	require.False(t, touched(t, dir+"/api"))
}

// always_run steps still run for a service skipped because a dependency
// failed (npm restores the manifest its build phase changed).
func TestAlwaysRunStepsRunForSkippedServices(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "a", Provider: "test"},
		{Name: "b", Provider: "test", DependsOn: []string{"a"}},
	}
	restore := shStep("restore", "touch "+dir+"/${name}-restored", "build")
	restore.AlwaysRun = true
	recipes := []recipe.Info{recipeFor("test",
		shStep("set version", "true", "build"),
		shStep("publish", `test "${name}" != a`, "deploy"),
		restore,
	)}

	p := NewPipeline(services, recipes, runOpts())
	require.Error(t, p.Run())
	require.True(t, touched(t, dir+"/a-restored"))
	require.True(t, touched(t, dir+"/b-restored"))
}

// A dependent waits for every region of its dependency, and one region
// failing skips the dependent while the dependency's other region finishes.
func TestDependentWaitsForEveryRegion(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "a", Provider: "test", Region: "us", Regions: []string{"us", "eu"}, IsMultiRegion: true},
		{Name: "a", Provider: "test", Region: "eu", Regions: []string{"us", "eu"}, IsMultiRegion: true},
		{Name: "b", Provider: "test", DependsOn: []string{"a"}},
	}
	recipes := []recipe.Info{recipeFor("test",
		shStep("deploy", `test "${region}" != eu`, "deploy"),
		shStep("traffic", "touch "+dir+"/${name}-${region}", "deploy"),
	)}

	p := NewPipeline(services, recipes, runOpts())
	err := p.Run()
	require.Error(t, err)
	require.True(t, touched(t, filepath.Join(dir, "a-us")), "a's healthy region finishes")
	require.False(t, touched(t, filepath.Join(dir, "a-eu")))
	require.False(t, touched(t, filepath.Join(dir, "b-")), "b waits for every region of a")
	require.ErrorContains(t, err, "dependency a failed")
}

// Build steps still wait for what a service depends on: a package can build
// against another's output.
func TestBuildStepsKeepDependencyOrder(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "client", Provider: "test"},
		{Name: "app", Provider: "test", DependsOn: []string{"client"}},
	}
	recipes := []recipe.Info{recipeFor("test",
		shStep("build", `if [ "${name}" = client ]; then sleep 0.2; touch `+dir+`/client; else test -f `+dir+`/client; fi`, "build"),
	)}

	p := NewPipeline(services, recipes, runOpts())
	require.NoError(t, p.Run())
}

// A depends_on cycle fails before anything runs, dry runs included; --no-deps
// ignores depends_on and runs.
func TestDependencyCycleFailsUpFront(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	services := []serviceinfo.ServiceInfo{
		{Name: "a", Provider: "test", DependsOn: []string{"b"}},
		{Name: "b", Provider: "test", DependsOn: []string{"a"}},
	}
	recipes := []recipe.Info{recipeFor("test", shStep("deploy", "touch "+dir+"/${name}", "deploy"))}

	p := NewPipeline(services, recipes, runOpts())
	require.ErrorContains(t, p.CheckDependencies(), "break the cycle")
	require.ErrorContains(t, p.Run(), "circular dependency")
	require.False(t, touched(t, dir+"/a"))
	require.Empty(t, p.Results())

	dry := runOpts()
	dry.DryRun = true
	require.ErrorContains(t, NewPipeline(services, recipes, dry).Run(), "circular dependency")

	noDeps := runOpts()
	noDeps.NoDeps = true
	p = NewPipeline(services, recipes, noDeps)
	require.NoError(t, p.CheckDependencies())
	require.NoError(t, p.Run())
	require.True(t, touched(t, dir+"/a"))
}

// A required field left out fails before anything runs, as in pilum check.
// Before, the pipeline skipped the recipe's required fields, so a missing
// project was dropped from the command and gcloud deployed to its default.
func TestMissingRequiredFieldFailsUpFront(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	rec := recipeFor("test", shStep("deploy", "touch "+dir+"/${name}", "deploy"))
	rec.Recipe.RequiredFields = []recipe.Field{{Name: "project", Description: "Project ID"}}
	services := []serviceinfo.ServiceInfo{{Name: "a", Provider: "test"}}

	p := NewPipeline(services, []recipe.Info{rec}, runOpts())
	require.ErrorContains(t, p.ValidateServices(), "requires field 'project'")
	require.ErrorContains(t, p.Run(), "requires field 'project'")
	require.False(t, touched(t, dir+"/a"))

	services[0].Project = "p"
	require.NoError(t, NewPipeline(services, []recipe.Info{rec}, runOpts()).Run())
	require.True(t, touched(t, dir+"/a"))
}
