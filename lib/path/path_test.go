package path_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/sid-technologies/pilum/lib/path"

	"github.com/stretchr/testify/require"
)

// resolvePath resolves symlinks in a path for comparison on macOS
func resolvePath(t *testing.T, p string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return p
	}
	return resolved
}

func TestProjectConfigList(t *testing.T) {
	t.Parallel()

	// Verify the list of project config files
	require.Contains(t, path.ProjectConfig, "package.json")
	require.Contains(t, path.ProjectConfig, "go.mod")
	require.Contains(t, path.ProjectConfig, "Cargo.toml")
	require.Contains(t, path.ProjectConfig, ".gitignore")
	require.Contains(t, path.ProjectConfig, "tsconfig.json")
	require.Contains(t, path.ProjectConfig, "cdk.json")
}

func TestFindProjectRootWithGoMod(t *testing.T) {
	// Not parallel - changes working directory

	// Create a temp directory structure
	tmpDir := t.TempDir()

	// Create go.mod in root
	goModPath := filepath.Join(tmpDir, "go.mod")
	err := os.WriteFile(goModPath, []byte("module test"), 0644)
	require.NoError(t, err)

	// Create subdirectory
	subDir := filepath.Join(tmpDir, "cmd", "app")
	err = os.MkdirAll(subDir, 0755)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to subdirectory
	err = os.Chdir(subDir)
	require.NoError(t, err)

	// Find project root
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestFindProjectRootWithPackageJson(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create package.json in root
	packageJSONPath := filepath.Join(tmpDir, "package.json")
	err := os.WriteFile(packageJSONPath, []byte("{}"), 0644)
	require.NoError(t, err)

	// Create subdirectory
	subDir := filepath.Join(tmpDir, "src", "components")
	err = os.MkdirAll(subDir, 0755)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to subdirectory
	err = os.Chdir(subDir)
	require.NoError(t, err)

	// Find project root
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestFindProjectRootWithCargoToml(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create Cargo.toml in root
	cargoPath := filepath.Join(tmpDir, "Cargo.toml")
	err := os.WriteFile(cargoPath, []byte("[package]"), 0644)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to root
	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Find project root
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestFindProjectRootWithGitignore(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create .gitignore in root
	gitignorePath := filepath.Join(tmpDir, ".gitignore")
	err := os.WriteFile(gitignorePath, []byte("node_modules/"), 0644)
	require.NoError(t, err)

	// Create nested subdirectory
	subDir := filepath.Join(tmpDir, "a", "b", "c")
	err = os.MkdirAll(subDir, 0755)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to deep subdirectory
	err = os.Chdir(subDir)
	require.NoError(t, err)

	// Find project root
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestFindProjectRootNoConfigFound(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Don't create any config files

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to empty directory
	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Find project root should fail
	_, err = path.FindProjectRoot()

	require.ErrorIs(t, err, path.ErrNoProjectRoot)
}

func TestFindProjectRootIgnoresDirectories(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create a directory named "go.mod" (not a file)
	goModDir := filepath.Join(tmpDir, "go.mod")
	err := os.Mkdir(goModDir, 0755)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to directory
	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Find project root should fail (directory named go.mod doesn't count)
	_, err = path.FindProjectRoot()

	require.ErrorIs(t, err, path.ErrNoProjectRoot)
}

func TestFindProjectRootInCurrentDirectory(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create go.mod in current directory
	goModPath := filepath.Join(tmpDir, "go.mod")
	err := os.WriteFile(goModPath, []byte("module test"), 0644)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to directory with go.mod
	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Find project root should return current directory
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestFindProjectRootMultipleConfigs(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := t.TempDir()

	// Create multiple config files
	err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test"), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(tmpDir, "package.json"), []byte("{}"), 0644)
	require.NoError(t, err)

	// Create subdirectory
	subDir := filepath.Join(tmpDir, "sub")
	err = os.MkdirAll(subDir, 0755)
	require.NoError(t, err)

	// Save current directory
	originalDir, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalDir) }()

	// Change to subdirectory
	err = os.Chdir(subDir)
	require.NoError(t, err)

	// Find project root
	root, err := path.FindProjectRoot()

	require.NoError(t, err)
	require.Equal(t, resolvePath(t, tmpDir), root)
}

func TestRepoRoot(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(repo, ".git"), 0o755))
	deep := filepath.Join(repo, "services", "api")
	require.NoError(t, os.MkdirAll(deep, 0o755))
	require.Equal(t, repo, path.RepoRoot(deep))

	// Worktrees have a .git file, not a directory.
	worktree := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: x"), 0o600))
	require.Equal(t, worktree, path.RepoRoot(worktree))
}

// chdir changes into dir for the rest of the test.
func chdir(t *testing.T, dir string) {
	t.Helper()
	original, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(original) })
}

func TestFindProjectRootWithPilumYaml(t *testing.T) {
	// Not parallel - changes working directory

	// The website deploy guides' layout: pilum.yaml and dist/, nothing else.
	tmpDir := resolvePath(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "pilum.yaml"), []byte("name: site\n"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(tmpDir, "dist"), 0o755))
	chdir(t, filepath.Join(tmpDir, "dist"))

	root, err := path.FindProjectRoot()
	require.NoError(t, err)
	require.Equal(t, tmpDir, root)
}

func TestFindProjectRootPrefersMarkersOverServiceFile(t *testing.T) {
	// Not parallel - changes working directory

	// In a monorepo, a service's pilum.yaml doesn't move the root (and so the
	// deployment lock) away from the folder holding go.mod.
	tmpDir := resolvePath(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module x\n"), 0o600))
	svc := filepath.Join(tmpDir, "services", "api")
	require.NoError(t, os.MkdirAll(svc, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(svc, path.ServiceFile), []byte("name: api\n"), 0o600))
	chdir(t, svc)

	root, err := path.FindProjectRoot()
	require.NoError(t, err)
	require.Equal(t, tmpDir, root)
}

func TestFindProjectRootPrefersPilumConfig(t *testing.T) {
	// Not parallel - changes working directory

	// .pilum.yml at the top wins over a nearer go.mod in a service folder.
	tmpDir := resolvePath(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, path.ProjectFile), []byte("{}\n"), 0o600))
	svc := filepath.Join(tmpDir, "services", "api")
	require.NoError(t, os.MkdirAll(svc, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(svc, "go.mod"), []byte("module api\n"), 0o600))
	chdir(t, svc)

	root, err := path.FindProjectRoot()
	require.NoError(t, err)
	require.Equal(t, tmpDir, root)
}

func TestFindProjectRootStopsAtRepoRoot(t *testing.T) {
	// Not parallel - changes working directory

	// A marker above the repository must not become the project root.
	outer := resolvePath(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(outer, "package.json"), []byte("{}"), 0o600))
	repo := filepath.Join(outer, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	chdir(t, repo)

	_, err := path.FindProjectRoot()
	require.ErrorIs(t, err, path.ErrNoProjectRoot)

	root, err := path.ProjectRootOrCwd()
	require.NoError(t, err)
	require.Equal(t, repo, root)
}

func TestFindProjectRootPrintsNothing(t *testing.T) {
	// Not parallel - changes working directory and os.Stderr

	chdir(t, t.TempDir())

	r, w, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stderr
	os.Stderr = w
	t.Cleanup(func() { os.Stderr = original })

	_, findErr := path.FindProjectRoot()
	_, fallbackErr := path.ProjectRootOrCwd()

	os.Stderr = original
	require.NoError(t, w.Close())
	printed, err := io.ReadAll(r)
	require.NoError(t, err)

	require.ErrorIs(t, findErr, path.ErrNoProjectRoot)
	require.NoError(t, fallbackErr)
	require.Empty(t, string(printed), "an ignored lookup error must not reach the user")
}

func TestProjectRootOrCwdFallsBackToWorkingDirectory(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := resolvePath(t, t.TempDir())
	chdir(t, tmpDir)

	root, err := path.ProjectRootOrCwd()
	require.NoError(t, err)
	require.Equal(t, tmpDir, root)
}

func TestProjectRootOrCwdUsesProjectRoot(t *testing.T) {
	// Not parallel - changes working directory

	tmpDir := resolvePath(t, t.TempDir())
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module x\n"), 0o600))
	sub := filepath.Join(tmpDir, "cmd")
	require.NoError(t, os.Mkdir(sub, 0o755))
	chdir(t, sub)

	root, err := path.ProjectRootOrCwd()
	require.NoError(t, err)
	require.Equal(t, tmpDir, root)
}
