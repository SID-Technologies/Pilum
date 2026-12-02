package docker

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/sid-technologies/pilum/lib/errors"
	service "github.com/sid-technologies/pilum/lib/service_info"
)

// LocalDockerfile is the file Pilum looks for next to a service's pilum.yaml.
const LocalDockerfile = "Dockerfile"

// DefaultTemplateDir holds shared Dockerfile templates, relative to the
// project root.
const DefaultTemplateDir = "./_templates"

// ResolveDockerfile picks the Dockerfile and build context for a service's
// docker build. Paths are relative to the project root, where Pilum runs.
//
//   - template: set and <templateDir>/<template> exists: that file, built from
//     the project root, so one template can serve many services.
//   - Otherwise a Dockerfile next to pilum.yaml, built from the service's own
//     directory, as `docker build .` there would.
//
// An explicit template wins, so adding a Dockerfile beside a service that
// already has one never changes how it builds.
func ResolveDockerfile(svc service.ServiceInfo, templateDir string) (dockerfile, buildContext string, err error) {
	var template string
	if svc.Template != "" {
		template = templateDir + "/" + svc.Template
		err = containedIn(template, templateDir)
		if err != nil {
			return "", "", err
		}
		if isFile(template) {
			return template, ".", nil
		}
	}

	dir := svc.Path
	if dir == "" {
		dir = "."
	}
	local := filepath.Join(dir, LocalDockerfile)
	if isFile(local) {
		return local, dir, nil
	}

	if template != "" {
		return "", "", errors.New("template %q not found at %s, and there is no Dockerfile next to pilum.yaml at %s",
			svc.Template, template, local)
	}
	return "", "", errors.New("no Dockerfile: add one next to pilum.yaml (%s), or set template: <name> and add %s/<name>",
		local, templateDir)
}

// containedIn rejects a template name that climbs out of the template
// directory, such as ../../etc/passwd.
func containedIn(path, dir string) error {
	cleaned := filepath.Clean(path)
	base := filepath.Clean(dir)
	if cleaned != base && !strings.HasPrefix(cleaned, base+string(filepath.Separator)) {
		return errors.New("template path %q escapes %q", path, dir)
	}
	return nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
