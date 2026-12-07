// Package toolchain detects the build tool a service uses and plans the one
// command that warms its shared cache before parallel builds start.
//
// A toolchain warms a group automatically only when its command can be
// derived without guessing, and running it either leaves the project tree
// untouched or is an idempotent first step of what the build does anyway.
// Anything else stays opt-in through build.warm.
package toolchain

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/shellutil"
	"github.com/sid-technologies/pilum/lib/templates"
)

// Plan is a warm command for one group of services.
type Plan struct {
	// Cmd runs through sh -c, like build.cmd, so flag quoting matches the build.
	Cmd string
	// Dir is the absolute directory Cmd runs in.
	Dir string
	// Env is added to the services' shared build env.
	Env map[string]string
	// Isolate lists files, relative to Dir, that are copied into a temporary
	// directory for Cmd to run in instead, for tools whose only way to fill
	// their cache also writes into the project.
	Isolate []string
	// Tool names the group in output when it's more specific than the
	// toolchain, e.g. "pnpm" for node.
	Tool string
	// Check, when set, runs before Cmd in the same directory and env. Needed
	// reads its stdout and reports whether Cmd has work left, and why, so a
	// warm the cache doesn't need is skipped. A failed Check warms anyway.
	Check  string
	Needed func(stdout string) (bool, string)
}

// Group is the services that share a workspace and warm together.
type Group struct {
	Root string   // absolute workspace root
	Dirs []string // absolute service directories
	// Service represents the group: members share its build env and Variant.
	Service serviceinfo.ServiceInfo
}

// Toolchain is one build tool (go, pnpm, cargo, ...).
type Toolchain interface {
	Name() string
	// Languages are the canonical build.language values the tool serves.
	Languages() []string
	// Manifests identify the tool in a service directory that declares no
	// language, e.g. go.mod.
	Manifests() []string
	// Root returns the workspace root for a service directory, searching no
	// higher than bound.
	Root(svcDir, bound string) (string, bool)
	// Variant is the part of a service's build config, beyond its env, that
	// changes what lands in the cache; services warm together only when it
	// matches.
	Variant(svc serviceinfo.ServiceInfo) string
	// Plan returns the warm command for a group, or false when there is
	// nothing safe to run.
	Plan(g Group) (Plan, bool)
}

// registry is checked in order; a Gradle build that also has a pom.xml
// warms as Gradle.
var registry = []Toolchain{golang{}, node{}, python{}, rust{}, gradle{}, maven{}, dotnet{}, php{}, ruby{}}

// owner is implemented by toolchains whose manifest has no fixed name, such
// as .NET's *.csproj.
type owner interface {
	Owns(svcDir string) bool
}

// owns reports whether svcDir holds the toolchain's manifest.
func owns(tc Toolchain, svcDir string) bool {
	o, ok := tc.(owner)
	if ok {
		return o.Owns(svcDir)
	}
	_, found := nearest([]string{svcDir}, tc.Manifests()...)
	return found
}

// Detect returns the language of the first toolchain whose manifest is in
// svcDir itself (go for a go.mod, node for a package.json), or "" when there
// is none. A manifest in a parent directory doesn't count, for the same reason
// it doesn't in Resolve.
func Detect(svcDir string) string {
	for _, tc := range registry {
		if owns(tc, svcDir) {
			return tc.Languages()[0]
		}
	}
	return ""
}

// Canonical normalizes a build.language value, e.g. "nodejs" to "node".
func Canonical(language string) string {
	return templates.Canonical(language)
}

// Resolve finds the toolchain and workspace root for a service directory. A
// declared language picks the candidates. Without one, a tool counts only if
// its manifest is in the service directory itself: a Node app inside a Go
// monorepo has a go.mod above it, which says nothing about how it builds. An
// unknown language resolves to nothing, so nothing warms by guesswork.
func Resolve(svcDir, bound, language string) (Toolchain, string, bool) {
	lang := Canonical(language)
	for _, tc := range registry {
		if lang != "" && !slices.Contains(tc.Languages(), lang) {
			continue
		}
		if lang == "" && !owns(tc, svcDir) {
			continue
		}
		root, ok := tc.Root(svcDir, bound)
		if ok {
			return tc, root, true
		}
	}
	return nil, "", false
}

// ancestors lists dir and its parents up to and including bound. When dir is
// outside bound, the walk ends at the filesystem root.
func ancestors(dir, bound string) []string {
	var dirs []string
	for {
		dirs = append(dirs, dir)
		parent := filepath.Dir(dir)
		if dir == bound || parent == dir {
			return dirs
		}
		dir = parent
	}
}

// nearest returns the first of dirs that contains any of names.
func nearest(dirs []string, names ...string) (string, bool) {
	for _, dir := range dirs {
		for _, name := range names {
			info, err := os.Stat(filepath.Join(dir, name))
			if err == nil && !info.IsDir() {
				return dir, true
			}
		}
	}
	return "", false
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_./=:@%+-]+$`)

// shellArg quotes s for sh only when it needs it, so commands stay readable
// in dry runs.
func shellArg(s string) string {
	if plainArg.MatchString(s) {
		return s
	}
	return shellutil.Quote(s)
}

// findFiles walks root and returns the files, relative to root, that match
// reports true for. Directories named in skip aren't entered.
func findFiles(root string, skip []string, match func(rel, name string) bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && slices.Contains(skip, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if match(rel, d.Name()) {
			files = append(files, rel)
		}
		return nil
	})
	return files, err
}
