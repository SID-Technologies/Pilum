package path

import (
	stderrors "errors"
	"os"
	"path/filepath"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
)

// ProjectFile is Pilum's project config. A directory holding it is the project
// root even when a nearer directory holds one of the ProjectConfig markers.
const ProjectFile = ".pilum.yml"

// ServiceFile is a service's config. It marks the project root only when no
// ProjectFile or ProjectConfig marker is found, so a project that is just a
// pilum.yaml (the deploy guides' layout) has a root, while in a monorepo the
// root stays where it was rather than moving into each service's folder.
const ServiceFile = "pilum.yaml"

// ProjectConfig lists the files that mark a project root, after ProjectFile.
var ProjectConfig = []string{
	"package.json",
	"cdk.json",
	"tsconfig.json",
	".gitignore",
	"go.mod",
	"Cargo.toml",
}

// ErrNoProjectRoot reports that no directory in the searched hierarchy holds a
// project marker.
var ErrNoProjectRoot = stderrors.New("no project configuration found")

// FindProjectRoot returns the project root for the working directory: the
// nearest directory holding .pilum.yml, otherwise the nearest one holding a
// ProjectConfig marker, otherwise the nearest one holding pilum.yaml. Inside a git repository the search stops at the
// repository root; outside one it never reaches the home directory (unless it
// starts there), so a stray package.json in $HOME doesn't become the root of
// every project beneath it. It returns an error wrapping ErrNoProjectRoot when
// nothing matches. The error is never printed here: callers decide.
func FindProjectRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", errors.Wrap(err, "getting current working directory")
	}
	return findProjectRoot(cwd, searchBound(cwd))
}

// ProjectRootOrCwd returns FindProjectRoot's answer, or the working directory
// when no project root is found, so the deployment lock and history still work
// in a folder with no marker at all. The fallback is a debug line, never silent.
func ProjectRootOrCwd() (string, error) {
	root, err := FindProjectRoot()
	if err == nil {
		return root, nil
	}
	if !errors.Is(err, ErrNoProjectRoot) {
		return "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", errors.Wrap(err, "getting current working directory")
	}
	output.Debugf("no project root found; using the working directory %s", cwd)
	return cwd, nil
}

// findProjectRoot searches from start up to and including bound. An empty
// bound means the filesystem root.
func findProjectRoot(start, bound string) (string, error) {
	dir, found := searchUp(start, bound, []string{ProjectFile})
	if found {
		return dir, nil
	}
	dir, found = searchUp(start, bound, ProjectConfig)
	if found {
		return dir, nil
	}
	dir, found = searchUp(start, bound, []string{ServiceFile})
	if found {
		return dir, nil
	}
	return "", errors.Wrap(ErrNoProjectRoot, "searching up from %s", start)
}

// searchUp returns the nearest directory from start up to bound holding any of
// names as a regular file.
func searchUp(start, bound string, names []string) (string, bool) {
	for dir := start; ; {
		for _, name := range names {
			info, err := os.Stat(filepath.Join(dir, name))
			if err == nil && !info.IsDir() {
				return dir, true
			}
		}
		parent := filepath.Dir(dir)
		if dir == bound || parent == dir {
			return "", false
		}
		dir = parent
	}
}

// searchBound returns the highest directory the project root search may reach
// from cwd: the repository root inside a git repository; outside one, the
// directory just below the home directory when cwd is beneath it; otherwise no
// bound ("").
func searchBound(cwd string) string {
	repo := RepoRoot(cwd)
	_, err := os.Stat(filepath.Join(repo, ".git"))
	if err == nil {
		return repo
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	home = filepath.Clean(home)
	if cwd == home {
		return home
	}
	return belowDir(cwd, home)
}

// belowDir returns the child of ancestor on the way to dir, or "" when dir is
// not strictly beneath ancestor.
func belowDir(dir, ancestor string) string {
	for current := dir; ; {
		parent := filepath.Dir(current)
		if parent == ancestor {
			return current
		}
		if parent == current {
			return ""
		}
		current = parent
	}
}

// RepoRoot returns the nearest directory at or above dir that holds .git (a
// directory, or a file in worktrees), or dir itself outside a repository.
// Searches for workspace files stop here, so a lockfile in some unrelated
// parent directory is never picked up.
func RepoRoot(dir string) string {
	for current := dir; ; {
		_, err := os.Stat(filepath.Join(current, ".git"))
		if err == nil {
			return current
		}
		parent := filepath.Dir(current)
		if parent == current {
			return dir
		}
		current = parent
	}
}
