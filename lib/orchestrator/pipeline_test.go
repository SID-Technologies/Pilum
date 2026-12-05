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

func TestNewPipeline(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "service-a", Provider: "gcp"},
		{Name: "service-b", Provider: "gcp"},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp",
			Recipe: recipe.Recipe{
				Name:     "gcp-cloud-run",
				Provider: "gcp",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root"},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:        "v1.0.0",
		Debug:      true,
		Timeout:    60,
		MaxWorkers: 2,
	}

	pipeline := NewPipeline(services, recipes, opts)

	require.NotNil(t, pipeline)
	require.Len(t, pipeline.services, 2)
	require.NotNil(t, pipeline.recipes)
	require.NotNil(t, pipeline.output)
	require.NotNil(t, pipeline.registry)
	require.Equal(t, opts.Tag, pipeline.options.Tag)
	require.Equal(t, opts.Debug, pipeline.options.Debug)
}

func TestNewPipelineEmptyServices(t *testing.T) {
	t.Parallel()

	pipeline := NewPipeline(nil, nil, types.PipelineOptions{})

	require.NotNil(t, pipeline)
	require.Empty(t, pipeline.services)
	require.Zero(t, pipeline.recipes.Len())
}

func TestPipelineRunNoServices(t *testing.T) {
	t.Parallel()

	pipeline := NewPipeline(nil, nil, types.PipelineOptions{})
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineRunNoRecipeSteps(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc", Provider: "unknown"},
	}

	pipeline := NewPipeline(services, nil, types.PipelineOptions{})
	err := pipeline.Run()

	// Services without matching recipes now cause validation errors
	require.Error(t, err)
	require.Contains(t, err.Error(), "no recipe for")
}

func TestPipelineOptions(t *testing.T) {
	t.Parallel()

	opts := types.PipelineOptions{
		Tag:          "v1.0.0",
		Registry:     "gcr.io/myproject",
		TemplatePath: "./templates",
		Debug:        true,
		Timeout:      120,
		Retries:      3,
		DryRun:       true,
		MaxWorkers:   4,
		MaxSteps:     2,
		ExcludeTags:  []string{"deploy"},
		OnlyTags:     []string{"build"},
	}

	require.Equal(t, "v1.0.0", opts.Tag)
	require.Equal(t, "gcr.io/myproject", opts.Registry)
	require.Equal(t, "./templates", opts.TemplatePath)
	require.True(t, opts.Debug)
	require.Equal(t, 120, opts.Timeout)
	require.Equal(t, 3, opts.Retries)
	require.True(t, opts.DryRun)
	require.Equal(t, 4, opts.MaxWorkers)
	require.Equal(t, 2, opts.MaxSteps)
	require.Equal(t, []string{"deploy"}, opts.ExcludeTags)
	require.Equal(t, []string{"build"}, opts.OnlyTags)
}

func TestPipelineDryRun(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "gcp", Region: "us-central1"},
		{Name: "svc2", Provider: "gcp", Region: "us-east1"},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp",
			Recipe: recipe.Recipe{
				Name:     "gcp-cloud-run",
				Provider: "gcp",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "deploy", ExecutionMode: "root", Tags: []string{"deploy"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:    "v1.0.0",
		DryRun: true,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
	require.Empty(t, pipeline.Results(), "a dry run executes nothing")

	serviceCount, steps := pipeline.dryRunCounts()
	require.Equal(t, 2, serviceCount)
	require.Equal(t, 4, steps)
}

// TestPipelineMultiRegionImageNamesDoNotCollide guards against a regression
// where imageNames was keyed by service Name alone. Multi-region instances
// (as produced by serviceinfo.ExpandMultiRegion) share Name but must resolve
// to different region-scoped image names — GCP's image host embeds the
// region — so every region except whichever was computed last would silently
// deploy against the wrong region's registry host.
func TestPipelineMultiRegionImageNamesDoNotCollide(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{
			Name: "my-api", Provider: "gcp", Project: "my-project",
			Region: "us-central1", RegistryName: "my-repo", Template: "go",
			IsMultiRegion: true,
		},
		{
			Name: "my-api", Provider: "gcp", Project: "my-project",
			Region: "europe-west1", RegistryName: "my-repo", Template: "go",
			IsMultiRegion: true,
		},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp",
			Recipe: recipe.Recipe{
				Name:     "gcp-cloud-run",
				Provider: "gcp",
				Steps: []recipe.Step{
					{Name: "build docker image", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "deploy to cloud run", ExecutionMode: "root", Tags: []string{"deploy"}},
				},
			},
		},
	}

	templates := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(templates, "go"), []byte("FROM scratch\n"), 0o600))
	opts := types.PipelineOptions{Tag: "v1.0.0", DryRun: true, TemplatePath: templates}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()
	require.NoError(t, err)

	commands := make(map[string]string) // "service (region)" -> deploy command
	for _, entry := range pipeline.dryRunResults {
		if entry.Step == "deploy to cloud run" {
			commands[entry.Service] = entry.Command
		}
	}

	usCentral := commands["my-api (us-central1)"]
	euWest := commands["my-api (europe-west1)"]

	require.NotEmpty(t, usCentral)
	require.NotEmpty(t, euWest)
	require.Contains(t, usCentral, "us-central1-docker.pkg.dev")
	require.Contains(t, euWest, "europe-west1-docker.pkg.dev")
	require.NotContains(t, usCentral, "europe-west1-docker.pkg.dev")
	require.NotContains(t, euWest, "us-central1-docker.pkg.dev")
}

func TestPipelineDryRunWithExplicitCommands(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{
						Name:          "custom",
						Command:       "echo ${name}",
						ExecutionMode: "root",
						Tags:          []string{"build"},
					},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:    "v1.0.0",
		DryRun: true,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineWithOnlyTags(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "deploy", ExecutionMode: "root", Tags: []string{"deploy"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:      "v1.0.0",
		DryRun:   true,
		OnlyTags: []string{"build"},
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineWithExcludeTags(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "deploy", ExecutionMode: "root", Tags: []string{"deploy"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:         "v1.0.0",
		DryRun:      true,
		ExcludeTags: []string{"deploy"},
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineWithMaxSteps(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{Name: "step1", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "step2", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "step3", ExecutionMode: "root", Tags: []string{"build"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:      "v1.0.0",
		DryRun:   true,
		MaxSteps: 1,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineMultipleProviders(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "gcp-svc", Provider: "gcp"},
		{Name: "aws-svc", Provider: "aws"},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp",
			Recipe: recipe.Recipe{
				Name:     "gcp-recipe",
				Provider: "gcp",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
				},
			},
		},
		{
			Provider: "aws",
			Recipe: recipe.Recipe{
				Name:     "aws-recipe",
				Provider: "aws",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
					{Name: "deploy", ExecutionMode: "root", Tags: []string{"deploy"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:    "v1.0.0",
		DryRun: true,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineServiceWithoutRecipe(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc-with-recipe", Provider: "gcp"},
		{Name: "svc-without-recipe", Provider: "unknown"},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp",
			Recipe: recipe.Recipe{
				Name:     "gcp-recipe",
				Provider: "gcp",
				Steps: []recipe.Step{
					{Name: "build", ExecutionMode: "root", Tags: []string{"build"}},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:    "v1.0.0",
		DryRun: true,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	// Services without matching recipes now cause validation errors
	require.Error(t, err)
	require.Contains(t, err.Error(), "no recipe for")
}

func TestPipelineFullRunWithExecution(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{
						Name:          "step1",
						Command:       []string{"echo", "step1"},
						ExecutionMode: "root",
						Tags:          []string{"build"},
						Timeout:       5,
					},
					{
						Name:          "step2",
						Command:       []string{"echo", "step2"},
						ExecutionMode: "root",
						Tags:          []string{"build"},
						Timeout:       5,
					},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:        "v1.0.0",
		Timeout:    10,
		MaxWorkers: 1,
		DryRun:     false,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineFullRunMultipleServicesParallel(t *testing.T) {
	t.Parallel()

	services := []serviceinfo.ServiceInfo{
		{Name: "svc1", Provider: "test"},
		{Name: "svc2", Provider: "test"},
		{Name: "svc3", Provider: "test"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{
						Name:          "build",
						Command:       []string{"echo", "building ${name}"},
						ExecutionMode: "root",
						Tags:          []string{"build"},
						Timeout:       5,
					},
				},
			},
		},
	}

	opts := types.PipelineOptions{
		Tag:        "v1.0.0",
		Timeout:    10,
		MaxWorkers: 3, // Run all in parallel
		DryRun:     false,
	}

	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
}

func TestPipelineMultiConfig_SameNameDifferentProviders(t *testing.T) {
	t.Parallel()

	// Two services with the same name but different providers — both should execute independently
	services := []serviceinfo.ServiceInfo{
		{Name: "api", Provider: "gcp-test", Region: "us-central1"},
		{Name: "api", Provider: "aws-test", Region: "us-east-1"},
	}

	recipes := []recipe.Info{
		{
			Provider: "gcp-test",
			Recipe: recipe.Recipe{
				Name:     "gcp-test-recipe",
				Provider: "gcp-test",
				Steps: []recipe.Step{
					{
						Name:          "deploy",
						Command:       []string{"echo", "deploying ${name} to gcp"},
						ExecutionMode: "root",
						Tags:          []string{"deploy"},
						Timeout:       5,
					},
				},
			},
		},
		{
			Provider: "aws-test",
			Recipe: recipe.Recipe{
				Name:     "aws-test-recipe",
				Provider: "aws-test",
				Steps: []recipe.Step{
					{
						Name:          "deploy",
						Command:       []string{"echo", "deploying ${name} to aws"},
						ExecutionMode: "root",
						Tags:          []string{"deploy"},
						Timeout:       5,
					},
				},
			},
		},
	}

	opts := types.PipelineOptions{Tag: "v1.0.0", Timeout: 10, MaxWorkers: 2}
	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
	require.Len(t, pipeline.results, 2)
	for _, r := range pipeline.results {
		require.True(t, r.Success, "service %s should succeed", r.ServiceName)
	}
}

func TestPipelineMultiConfig_TwoServicesUnderSameParent(t *testing.T) {
	t.Parallel()

	// Simulates api-cloud-run/ and api-lambda/ under services/
	services := []serviceinfo.ServiceInfo{
		{Name: "api-cloud-run", Provider: "test", Path: "services/api-cloud-run"},
		{Name: "api-lambda", Provider: "test", Path: "services/api-lambda"},
	}

	recipes := []recipe.Info{
		{
			Provider: "test",
			Recipe: recipe.Recipe{
				Name:     "test-recipe",
				Provider: "test",
				Steps: []recipe.Step{
					{
						Name:          "build",
						Command:       []string{"echo", "building ${name}"},
						ExecutionMode: "root",
						Tags:          []string{"build"},
						Timeout:       5,
					},
					{
						Name:          "deploy",
						Command:       []string{"echo", "deploying ${name}"},
						ExecutionMode: "root",
						Tags:          []string{"deploy"},
						Timeout:       5,
					},
				},
			},
		},
	}

	opts := types.PipelineOptions{Tag: "v1.0.0", Timeout: 10, MaxWorkers: 2}
	pipeline := NewPipeline(services, recipes, opts)
	err := pipeline.Run()

	require.NoError(t, err)
	require.Len(t, pipeline.results, 4) // 2 services * 2 steps
	for _, r := range pipeline.results {
		require.True(t, r.Success, "service %s step %s should succeed", r.ServiceName, r.StepName)
	}
}

func TestValidateMIGTemplateName(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name: "statio-egress-proxy", Provider: "gcp", Type: "gcp-mig-container",
		Config: map[string]any{"mig": map[string]any{"template_base": "egress-proxy-tpl"}},
	}
	rec := recipe.Recipe{Steps: []recipe.Step{
		{Name: "build docker image", Tags: []string{"build"}},
		{Name: "create instance template", Tags: []string{"deploy"}},
	}}

	// "latest" can't name a release; fail before the build runs.
	p := NewPipeline(nil, nil, types.PipelineOptions{})
	require.ErrorContains(t, p.validateMIGTemplateName(svc, rec), "unique --tag")

	p = NewPipeline(nil, nil, types.PipelineOptions{Tag: "v1.2.0"})
	require.NoError(t, p.validateMIGTemplateName(svc, rec))

	// Building or publishing alone doesn't need a release tag.
	p = NewPipeline(nil, nil, types.PipelineOptions{OnlyTags: []string{"build"}})
	require.NoError(t, p.validateMIGTemplateName(svc, rec))

	// Other recipes are untouched.
	svc.Type = "gcp-cloud-run"
	p = NewPipeline(nil, nil, types.PipelineOptions{})
	require.NoError(t, p.validateMIGTemplateName(svc, rec))
}

func TestNeedsReleaseVersion(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "cli", Provider: "homebrew"}
	rec := recipe.Recipe{Provider: "homebrew", Steps: []recipe.Step{{Name: "build binaries", Tags: []string{"build"}}}}

	// No --tag and no version: archives and URLs would be named "latest".
	p := NewPipeline(nil, nil, types.PipelineOptions{})
	require.True(t, p.needsReleaseVersion(svc, rec))

	p = NewPipeline(nil, nil, types.PipelineOptions{Tag: "v1.0.0"})
	require.False(t, p.needsReleaseVersion(svc, rec))

	svc.Version = "1.0.0"
	p = NewPipeline(nil, nil, types.PipelineOptions{})
	require.False(t, p.needsReleaseVersion(svc, rec))

	// Every step filtered out: nothing runs, nothing needs a version.
	svc.Version = ""
	p = NewPipeline(nil, nil, types.PipelineOptions{OnlyTags: []string{"deploy"}})
	require.False(t, p.needsReleaseVersion(svc, rec))
}

// Handlers get the resolved tag, so a run without --tag deploys Cloudflare
// Pages to production instead of to a preview branch named ”.
func TestGenerateCommandResolvesEmptyTag(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name: "site", Provider: "cloudflare", Type: "cloudflare-pages",
		Config: map[string]any{"cloudflare": map[string]any{"project_name": "site", "account_id": "acc"}},
	}
	p := NewPipeline(nil, nil, types.PipelineOptions{})

	cmd, ok := p.generateCommand(svc, &recipe.Step{Name: "deploy to pages"}).(string)
	require.True(t, ok)
	require.Contains(t, cmd, "--branch='main'")
	require.NotContains(t, cmd, "--branch=''")

	substituted := p.generateCommand(svc, &recipe.Step{Name: "echo", Command: []string{"echo", "${tag}"}})
	require.Equal(t, []string{"echo", "latest"}, substituted)
}

func dockerRecipe() []recipe.Info {
	return []recipe.Info{{
		Provider: "gcp",
		Recipe: recipe.Recipe{
			Name:     "gcp-cloud-run",
			Provider: "gcp",
			Steps: []recipe.Step{
				{Name: "build docker image", ExecutionMode: "root", Tags: []string{"build"}},
				{Name: "deploy to cloud run", ExecutionMode: "root", Tags: []string{"deploy"}},
			},
		},
	}}
}

func TestPipelineRefusesAServiceWithNoDockerfile(t *testing.T) {
	t.Parallel()

	svcDir := t.TempDir()
	services := []serviceinfo.ServiceInfo{{
		Name: "api", Provider: "gcp", Project: "p", Region: "us-central1", RegistryName: "r", Path: svcDir,
	}}
	opts := types.PipelineOptions{Tag: "v1.0.0", DryRun: true, TemplatePath: filepath.Join(svcDir, "_templates")}

	err := NewPipeline(services, dockerRecipe(), opts).Run()
	require.ErrorContains(t, err, "service 'api'")
	require.ErrorContains(t, err, "no Dockerfile")
}

func TestPipelineSkipsTheDockerfileCheckWhenNoBuildRuns(t *testing.T) {
	t.Parallel()

	svcDir := t.TempDir()
	services := []serviceinfo.ServiceInfo{{
		Name: "api", Provider: "gcp", Project: "p", Region: "us-central1", RegistryName: "r", Path: svcDir,
	}}
	opts := types.PipelineOptions{
		Tag: "v1.0.0", DryRun: true, OnlyTags: []string{"deploy"}, TemplatePath: filepath.Join(svcDir, "_templates"),
	}

	require.NoError(t, NewPipeline(services, dockerRecipe(), opts).Run(), "--only-tags deploy builds nothing, so needs no Dockerfile")
}
