package recipe_test

import (
	"os"
	"path/filepath"
	"testing"

	recipelib "github.com/sid-technologies/pilum/lib/recipe"

	"github.com/stretchr/testify/require"
)

func TestLoadRecipesFromDirectory(t *testing.T) {
	t.Parallel()

	// Create a temp directory with test recipes
	tmpDir := t.TempDir()

	// Write test recipe files
	recipe1 := `
name: alpha-recipe
provider: alpha
steps:
  - name: build
    tags:
      - build
`
	recipe2 := `
name: beta-recipe
provider: beta
steps:
  - name: deploy
    tags:
      - deploy
`
	err := os.WriteFile(filepath.Join(tmpDir, "01-alpha.yaml"), []byte(recipe1), 0644)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(tmpDir, "02-beta.yaml"), []byte(recipe2), 0644)
	require.NoError(t, err)

	// Load recipes
	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 2)

	// Should be sorted by filename
	require.Equal(t, "alpha", recipes[0].Provider)
	require.Equal(t, "beta", recipes[1].Provider)
}

func TestLoadRecipesFromDirectoryWithYmlExtension(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: yml-recipe
provider: yml
steps:
  - name: test
    tags:
      - build
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yml"), []byte(recipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)
	require.Equal(t, "yml", recipes[0].Provider)
}

func TestLoadRecipesFromDirectoryEmpty(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Empty(t, recipes)
}

func TestLoadRecipesFromDirectoryNonExistent(t *testing.T) {
	t.Parallel()

	_, err := recipelib.LoadRecipesFromDirectory("/nonexistent/path/xyz")

	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to read directory")
}

func TestLoadRecipesFromDirectoryInvalidYaml(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	invalidYaml := `
name: invalid
provider: test
steps:
  - name: step1
    tags: [build
`
	err := os.WriteFile(filepath.Join(tmpDir, "invalid.yaml"), []byte(invalidYaml), 0644)
	require.NoError(t, err)

	_, err = recipelib.LoadRecipesFromDirectory(tmpDir)

	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to parse YAML")
}

func TestLoadRecipesFromDirectoryIgnoresNonYaml(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: valid-recipe
provider: valid
steps:
  - name: test
    tags:
      - build
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	// Create non-YAML files that should be ignored
	err = os.WriteFile(filepath.Join(tmpDir, "readme.md"), []byte("# Readme"), 0644)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(tmpDir, "config.json"), []byte("{}"), 0644)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(tmpDir, "script.sh"), []byte("#!/bin/bash"), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)
	require.Equal(t, "valid", recipes[0].Provider)
}

func TestLoadRecipesFromDirectoryIgnoresSubdirectories(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: root-recipe
provider: root
steps:
  - name: test
    tags:
      - build
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	// Create a subdirectory with a YAML file that should be ignored
	subDir := filepath.Join(tmpDir, "subdir")
	err = os.Mkdir(subDir, 0755)
	require.NoError(t, err)

	subRecipe := `
name: sub-recipe
provider: sub
steps:
  - name: test
    tags:
      - build
`
	err = os.WriteFile(filepath.Join(subDir, "sub-recipe.yaml"), []byte(subRecipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)
	require.Equal(t, "root", recipes[0].Provider)
}

func TestLoadRecipesFromDirectoryPreservesStepOrder(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: ordered-recipe
provider: ordered
steps:
  - name: step-one
    tags:
      - build
  - name: step-two
    tags:
      - build
  - name: step-three
    tags:
      - deploy
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)
	require.Len(t, recipes[0].Recipe.Steps, 3)
	require.Equal(t, "step-one", recipes[0].Recipe.Steps[0].Name)
	require.Equal(t, "step-two", recipes[0].Recipe.Steps[1].Name)
	require.Equal(t, "step-three", recipes[0].Recipe.Steps[2].Name)
}

func TestLoadRecipesFromDirectoryWithRequiredFields(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: recipe-with-fields
provider: fields
required_fields:
  - name: project
    description: Project ID
    type: string
    default: my-project
  - name: region
    description: Region to deploy
    type: string
steps:
  - name: deploy
    tags:
      - deploy
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)
	require.Len(t, recipes[0].Recipe.RequiredFields, 2)
	require.Equal(t, "project", recipes[0].Recipe.RequiredFields[0].Name)
	require.Equal(t, "my-project", recipes[0].Recipe.RequiredFields[0].Default)
	require.Equal(t, "region", recipes[0].Recipe.RequiredFields[1].Name)
}

func TestLoadRecipesFromDirectoryWithStepDetails(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: detailed-recipe
provider: detailed
steps:
  - name: build
    execution_mode: service_dir
    timeout: 300
    retries: 2
    tags:
      - build
    env_vars:
      GO111MODULE: "on"
      CGO_ENABLED: "0"
  - name: custom-command
    command: echo hello
    execution_mode: root
    retries: 0
    tags:
      - deploy
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)

	step1 := recipes[0].Recipe.Steps[0]
	require.Equal(t, "build", step1.Name)
	require.Equal(t, "service_dir", step1.ExecutionMode)
	require.Equal(t, 300, step1.Timeout)
	require.NotNil(t, step1.Retries)
	require.Equal(t, 2, *step1.Retries)
	require.Equal(t, "on", step1.EnvVars["GO111MODULE"])
	require.Equal(t, "0", step1.EnvVars["CGO_ENABLED"])

	step2 := recipes[0].Recipe.Steps[1]
	require.Equal(t, "custom-command", step2.Name)
	require.Equal(t, "echo hello", step2.Command)
	require.NotNil(t, step2.Retries, "retries: 0 must load as set, not as missing")
	require.Equal(t, 0, *step2.Retries)
}

func TestLoadRecipesFromDirectorySortedByFilename(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	// Create files with names that would sort differently alphabetically
	recipes := map[string]string{
		"c-recipe.yaml": `
name: charlie
provider: c
steps:
  - name: test
    tags:
      - build
`,
		"a-recipe.yaml": `
name: alpha
provider: a
steps:
  - name: test
    tags:
      - build
`,
		"b-recipe.yaml": `
name: bravo
provider: b
steps:
  - name: test
    tags:
      - build
`,
	}

	for filename, content := range recipes {
		err := os.WriteFile(filepath.Join(tmpDir, filename), []byte(content), 0644)
		require.NoError(t, err)
	}

	loaded, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, loaded, 3)

	// Should be sorted by filename
	require.Equal(t, "a", loaded[0].Provider)
	require.Equal(t, "b", loaded[1].Provider)
	require.Equal(t, "c", loaded[2].Provider)
}

func TestInfoFields(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()

	recipe := `
name: full-recipe
description: A complete test recipe
provider: full-provider
service: full-service
steps:
  - name: test
    tags:
      - build
`
	err := os.WriteFile(filepath.Join(tmpDir, "recipe.yaml"), []byte(recipe), 0644)
	require.NoError(t, err)

	recipes, err := recipelib.LoadRecipesFromDirectory(tmpDir)

	require.NoError(t, err)
	require.Len(t, recipes, 1)

	info := recipes[0]
	require.Equal(t, "full-provider", info.Provider)
	require.Equal(t, "full-service", info.Service)
	require.Equal(t, "full-recipe", info.Recipe.Name)
	require.Equal(t, "A complete test recipe", info.Recipe.Description)
}

func TestLoadEmbeddedRecipes(t *testing.T) {
	t.Parallel()

	recipes, err := recipelib.LoadEmbeddedRecipes()

	require.NoError(t, err)
	require.NotEmpty(t, recipes, "expected at least one embedded recipe")
}

// TestEmbeddedDockerBuildsGetFifteenMinutes guards the docker build timeout.
// A cold build on a CI runner can pass five minutes (one timed out at 300s on
// GitHub Actions), and a timed-out build fails the whole deploy.
// Waits and job runs must not repeat: a retry restarts a wait that already
// timed out, re-waits on a rollout that already failed, or runs a job (a
// migration, say) a second time. --retries must not reach them either.
func TestEmbeddedStepsThatMustNotRetry(t *testing.T) {
	t.Parallel()

	recipes, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)

	mustNotRetry := map[string]string{
		"aws-ecs":           "wait for ecs deployment",
		"gcp-cloud-run-job": "execute job",
		"gcp-mig-container": "wait for stable",
	}
	found := 0
	for _, info := range recipes {
		stepName, ok := mustNotRetry[info.Recipe.Name]
		if !ok {
			continue
		}
		for _, step := range info.Recipe.Steps {
			if step.Name != stepName {
				continue
			}
			found++
			require.NotNil(t, step.Retries, "recipe %s: %s must pin retries", info.Recipe.Name, stepName)
			require.Equal(t, 0, *step.Retries, "recipe %s: %s", info.Recipe.Name, stepName)
		}
	}
	require.Equal(t, len(mustNotRetry), found)
}

func TestEmbeddedDockerBuildsGetFifteenMinutes(t *testing.T) {
	t.Parallel()

	recipes, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)

	found := 0
	for _, info := range recipes {
		for _, step := range info.Recipe.Steps {
			if step.Name != "build docker image" {
				continue
			}
			found++
			require.GreaterOrEqual(t, step.Timeout, 900, "recipe %s: build docker image timeout", info.Recipe.Name)
		}
	}
	require.NotZero(t, found, "expected embedded recipes with a build docker image step")
}

func TestEmbeddedRecipesHaveRequiredFields(t *testing.T) {
	t.Parallel()

	recipes, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)
	require.NotEmpty(t, recipes, "expected at least one embedded recipe")

	for _, info := range recipes {
		t.Run(info.Recipe.Name, func(t *testing.T) {
			t.Parallel()

			// Every recipe must have these fields
			require.NotEmpty(t, info.Recipe.Name, "recipe must have a name")
			require.NotEmpty(t, info.Recipe.Description, "recipe %s must have a description", info.Recipe.Name)
			require.NotEmpty(t, info.Provider, "recipe %s must have a provider", info.Recipe.Name)
			require.NotEmpty(t, info.Service, "recipe %s must have a service", info.Recipe.Name)

			// Provider should match recipe's provider field
			require.Equal(t, info.Recipe.Provider, info.Provider, "Info.Provider should match Recipe.Provider")

			// Service should match recipe's service field
			require.Equal(t, info.Recipe.Service, info.Service, "Info.Service should match Recipe.Service")
		})
	}
}

func writeRecipe(t *testing.T, dir, file, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(body), 0o644))
}

func TestLoadAddsProjectRecipesToTheBuiltinOnes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeRecipe(t, dir, "fly.yaml", "name: fly\nprovider: fly\nsteps:\n  - name: deploy\n    command: echo hi\n")

	builtins, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)
	got, err := recipelib.Load([]string{dir})
	require.NoError(t, err)

	require.Len(t, got, len(builtins)+1)
	last := got[len(got)-1]
	require.Equal(t, "fly", last.Recipe.Name)
	require.Equal(t, filepath.Join(dir, "fly.yaml"), last.Source)
	require.False(t, last.IsBuiltin())
	require.True(t, got[0].IsBuiltin())
}

func TestLoadWithNoDirsIsTheBuiltinRecipes(t *testing.T) {
	t.Parallel()
	builtins, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)
	got, err := recipelib.Load(nil)
	require.NoError(t, err)
	require.Equal(t, builtins, got)
}

func TestLoadLetsAProjectRecipeReplaceABuiltinOne(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeRecipe(t, dir, "run.yaml",
		"name: my-cloud-run\nprovider: gcp\nservice: cloud-run\nsteps:\n  - name: deploy\n    command: echo mine\n")

	builtins, err := recipelib.LoadEmbeddedRecipes()
	require.NoError(t, err)
	got, err := recipelib.Load([]string{dir})
	require.NoError(t, err)

	require.Len(t, got, len(builtins), "the override takes the built-in recipe's place instead of adding one")
	var matches []recipelib.Info
	for _, info := range got {
		if info.RecipeKey() == "gcp-cloud-run" {
			matches = append(matches, info)
		}
	}
	require.Len(t, matches, 1)
	require.Equal(t, "my-cloud-run", matches[0].Recipe.Name)
	require.False(t, matches[0].IsBuiltin())
}

func TestLoadRefusesTheSameProjectRecipeTwice(t *testing.T) {
	t.Parallel()
	a, b := t.TempDir(), t.TempDir()
	body := "name: fly\nprovider: fly\nsteps:\n  - name: deploy\n    command: echo hi\n"
	writeRecipe(t, a, "fly.yaml", body)
	writeRecipe(t, b, "fly.yaml", body)

	_, err := recipelib.Load([]string{a, b})
	require.ErrorContains(t, err, `recipe "fly" is defined twice`)
	require.ErrorContains(t, err, a)
	require.ErrorContains(t, err, b)
}

func TestLoadRefusesAMissingFolder(t *testing.T) {
	t.Parallel()
	_, err := recipelib.Load([]string{filepath.Join(t.TempDir(), "nope")})
	require.Error(t, err, "a folder named in .pilum.yml or --recipe-path that isn't there is a mistake, not an empty set")
}
