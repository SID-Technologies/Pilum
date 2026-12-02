package docker

import (
	"os"
	"path/filepath"
	"testing"

	service "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte("FROM scratch\n"), 0o600))
}

func TestResolveDockerfile(t *testing.T) {
	t.Parallel()

	t.Run("a template wins and builds from the project root", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		templates := filepath.Join(root, "_templates")
		svcDir := filepath.Join(root, "services", "api")
		writeFile(t, filepath.Join(templates, "go"))
		writeFile(t, filepath.Join(svcDir, LocalDockerfile)) // ignored: the template is explicit

		dockerfile, buildContext, err := ResolveDockerfile(service.ServiceInfo{Path: svcDir, Template: "go"}, templates)
		require.NoError(t, err)
		require.Equal(t, templates+"/go", dockerfile)
		require.Equal(t, ".", buildContext)
	})

	t.Run("a Dockerfile next to pilum.yaml builds from the service directory", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		svcDir := filepath.Join(root, "services", "api")
		writeFile(t, filepath.Join(svcDir, LocalDockerfile))

		dockerfile, buildContext, err := ResolveDockerfile(service.ServiceInfo{Path: svcDir}, filepath.Join(root, "_templates"))
		require.NoError(t, err)
		require.Equal(t, filepath.Join(svcDir, LocalDockerfile), dockerfile)
		require.Equal(t, svcDir, buildContext)
	})

	t.Run("a missing template falls back to the local Dockerfile", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		svcDir := filepath.Join(root, "svc")
		writeFile(t, filepath.Join(svcDir, LocalDockerfile))

		dockerfile, buildContext, err := ResolveDockerfile(service.ServiceInfo{Path: svcDir, Template: "go"}, filepath.Join(root, "_templates"))
		require.NoError(t, err)
		require.Equal(t, filepath.Join(svcDir, LocalDockerfile), dockerfile)
		require.Equal(t, svcDir, buildContext)
	})

	t.Run("neither names both options", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		svcDir := filepath.Join(root, "svc")
		require.NoError(t, os.MkdirAll(svcDir, 0o750))

		_, _, err := ResolveDockerfile(service.ServiceInfo{Path: svcDir}, filepath.Join(root, "_templates"))
		require.ErrorContains(t, err, "add one next to pilum.yaml")
		require.ErrorContains(t, err, "set template: <name>")

		_, _, err = ResolveDockerfile(service.ServiceInfo{Path: svcDir, Template: "go"}, filepath.Join(root, "_templates"))
		require.ErrorContains(t, err, `template "go" not found`)
		require.ErrorContains(t, err, "no Dockerfile next to pilum.yaml")
	})

	t.Run("a directory named Dockerfile doesn't count", func(t *testing.T) {
		t.Parallel()
		svcDir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(svcDir, LocalDockerfile), 0o750))

		_, _, err := ResolveDockerfile(service.ServiceInfo{Path: svcDir}, filepath.Join(svcDir, "_templates"))
		require.Error(t, err)
	})

	t.Run("a template that climbs out of the template directory is refused", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "secret"))

		_, _, err := ResolveDockerfile(service.ServiceInfo{Path: root, Template: "../secret"}, filepath.Join(root, "_templates"))
		require.ErrorContains(t, err, "escapes")
	})
}

func TestContainedIn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"template file", "./_templates/golang-api.v1.dockerfile", false},
		{"nested template", "./_templates/subdir/template.dockerfile", false},
		{"the directory itself", "./_templates", false},
		{"traversal to a parent", "./_templates/../../etc/passwd", true},
		{"traversal to a sibling", "./_templates/../sibling/template", true},
		{"absolute path", "/etc/passwd", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := containedIn(tt.path, "./_templates")
			if tt.wantErr {
				require.ErrorContains(t, err, "escapes")
				return
			}
			require.NoError(t, err)
		})
	}
}
