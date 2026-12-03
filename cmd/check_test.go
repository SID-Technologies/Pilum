package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// --- check --recipe-path (changes the working directory, not parallel) ---

func TestCheckUsesRecipePath(t *testing.T) {
	dir := t.TempDir()
	recipeYAML := "name: custom\nprovider: custom\nsteps:\n  - name: deploy\n    command: echo deploy\n"
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "recipes"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "recipes", "custom-recipe.yaml"), []byte(recipeYAML), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "svc-a"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "svc-a", "pilum.yaml"), []byte("name: svc-a\nprovider: custom\n"), 0o600))
	t.Chdir(dir)

	// The embedded recipes have no "custom" provider.
	cmd := CheckCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs([]string{})
	require.Error(t, cmd.Execute())

	cmd = CheckCmd()
	cmd.SetArgs([]string{"--recipe-path", "recipes"})
	require.NoError(t, cmd.Execute())
}

func TestCheckRejectsAnUnknownVariable(t *testing.T) {
	dir := t.TempDir()
	recipeYAML := "name: fly\nprovider: fly\nsteps:\n  - name: deploy\n    command: flyctl deploy --app ${fly.app}\n"
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "recipes"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "recipes", "fly-recipe.yaml"), []byte(recipeYAML), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "web"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "web", "pilum.yaml"), []byte("name: web\nprovider: fly\n"), 0o600))
	t.Chdir(dir)

	cmd := CheckCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs([]string{"--recipe-path", "recipes"})
	err := cmd.Execute()
	require.ErrorContains(t, err, "unknown variable ${fly.app}")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "web", "pilum.yaml"), []byte("name: web\nprovider: fly\nfly:\n  app: acme-web\n"), 0o600))
	cmd = CheckCmd()
	cmd.SetArgs([]string{"--recipe-path", "recipes"})
	require.NoError(t, cmd.Execute())
}
