package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sid-technologies/pilum/lib/exitcodes"

	"github.com/stretchr/testify/require"
)

// --- runPipeline --only-changed (changes the working directory, not parallel) ---

func TestRunPipelineOnlyChangedWithNothingChanged(t *testing.T) {
	dir := t.TempDir()
	svc := "name: svc-a\nprovider: gcp\ntype: gcp-cloud-run\nproject: p\nregion: us-central1\n"
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "svc-a"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "svc-a", "pilum.yaml"), []byte(svc), 0o600))
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	t.Chdir(dir)

	opts := deploymentOptions{DryRun: true, OnlyChanged: true, Since: "HEAD"}
	// svc-a is named, and nothing changed since HEAD: that's nothing to do, not an error.
	require.NoError(t, runPipeline("dry-run", []string{"svc-a"}, opts, "no services"))
}

// --- tag filters that select no step (changes the working directory, not parallel) ---

// fromImageProject is a project with one service whose recipe only deploys:
// no build or push step.
func fromImageProject(t *testing.T) {
	t.Helper()

	dir := t.TempDir()
	svc := "name: web\nprovider: gcp\ntype: gcp-cloud-run-from-image\nproject: p\nregion: us-central1\n" +
		"image: us-docker.pkg.dev/p/r/web:v1\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pilum.yaml"), []byte(svc), 0o600))
	t.Chdir(dir)
}

func TestRunPipelineFailsWhenTypedTagsSelectNoStep(t *testing.T) {
	fromImageProject(t)

	opts := deploymentOptions{DryRun: true, OnlyTags: []string{"depoly"}}
	err := runPipeline("deploy", nil, opts, "no services")
	require.ErrorContains(t, err, "--only-tags depoly matches no step; the recipes' tags are deploy")
	require.Equal(t, exitcodes.InvalidArgs, exitcodes.CodeFrom(err))
}

func TestRunPipelineAllowsCommandTagsThatSelectNoStep(t *testing.T) {
	fromImageProject(t)

	// What `pilum build` sets: nothing to build here is not an error.
	opts := deploymentOptions{DryRun: true, OnlyTags: []string{"build"}, TagsImplied: true}
	require.NoError(t, runPipeline("build", nil, opts, "no services"))
}
