package build_test

import (
	"testing"

	"github.com/sid-technologies/pilum/ingredients/build"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestGenerateBuildCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		service          serviceinfo.ServiceInfo
		registry         string
		tag              string
		expectedCmd      []string
		expectedImage    string
		expectedEmptyCmd bool
	}{
		{
			name: "basic build command",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			registry:      "",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "myservice:v1.0.0",
		},
		{
			name: "build command with flags",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
					Flags: []serviceinfo.BuildFlag{
						{Name: "ldflags", Values: []string{"-s", "-w"}},
					},
				},
			},
			registry:      "",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -ldflags='-s -w' -o ./dist/myservice"},
			expectedImage: "myservice:v1.0.0",
		},
		{
			name: "build command with multiple flags",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
					Flags: []serviceinfo.BuildFlag{
						{Name: "ldflags", Values: []string{"-s", "-w"}},
						{Name: "gcflags", Values: []string{"-N", "-l"}},
					},
				},
			},
			registry:      "",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -ldflags='-s -w' -gcflags='-N -l' -o ./dist/myservice"},
			expectedImage: "myservice:v1.0.0",
		},
		{
			name: "build command with empty flag values",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
					Flags: []serviceinfo.BuildFlag{
						{Name: "ldflags", Values: []string{}},
					},
				},
			},
			registry:      "",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "myservice:v1.0.0",
		},
		{
			name: "empty build command returns nil cmd but populated image name",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "",
				},
			},
			registry:         "",
			tag:              "v1.0.0",
			expectedEmptyCmd: true,
			expectedImage:    "myservice:v1.0.0",
		},
		{
			name: "with explicit registry",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			registry:      "gcr.io/myproject",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "gcr.io/myproject/myservice:v1.0.0",
		},
		{
			name: "GCP provider without registry",
			service: serviceinfo.ServiceInfo{
				Name:     "myservice",
				Provider: "gcp",
				Region:   "us-central1",
				Project:  "my-project",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			registry:      "",
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "us-central1-docker.pkg.dev/my-project/my-project/myservice:v1.0.0",
		},
		{
			name: "GCP provider with registry_name uses full path",
			service: serviceinfo.ServiceInfo{
				Name:         "myservice",
				Provider:     "gcp",
				Region:       "us-central1",
				Project:      "my-project",
				RegistryName: "my-repo",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			registry:      "my-repo", // Same as service.RegistryName - should NOT override
			tag:           "v1.0.0",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "us-central1-docker.pkg.dev/my-project/my-repo/myservice:v1.0.0",
		},
		{
			name: "empty tag defaults to latest",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			registry:      "",
			tag:           "",
			expectedCmd:   []string{"/bin/sh", "-c", "go build -o ./dist/myservice"},
			expectedImage: "myservice:latest",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd, imageName := build.GenerateBuildCommand(tt.service, tt.registry, tt.tag)

			if tt.expectedEmptyCmd {
				require.Nil(t, cmd)
			} else {
				require.Equal(t, tt.expectedCmd, cmd)
			}

			require.Equal(t, tt.expectedImage, imageName)
		})
	}
}

func TestGenerateBuildCommandString(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		service  serviceinfo.ServiceInfo
		expected string
	}{
		{
			name: "basic build command string",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
				},
			},
			expected: "go build -o ./dist/myservice",
		},
		{
			name: "build command string with flags",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build -o ./dist/myservice",
					Flags: []serviceinfo.BuildFlag{
						{Name: "ldflags", Values: []string{"-s", "-w"}},
					},
				},
			},
			expected: "go build -ldflags='-s -w' -o ./dist/myservice",
		},
		{
			name: "empty build command returns empty string",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "",
				},
			},
			expected: "",
		},
		{
			name: "flags with empty values are skipped",
			service: serviceinfo.ServiceInfo{
				Name: "myservice",
				BuildConfig: serviceinfo.BuildConfig{
					Cmd: "go build",
					Flags: []serviceinfo.BuildFlag{
						{Name: "ldflags", Values: []string{}},
						{Name: "gcflags", Values: []string{"-N"}},
					},
				},
			},
			expected: "go build -gcflags='-N'",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := build.GenerateBuildCommandString(tt.service)
			require.Equal(t, tt.expected, result)
		})
	}
}

// TestResolveImageNameGCP locks in the documented registry_name convention
// (bare Artifact Registry repository name, e.g. "my-repo") and guards against
// regressing into double-wrapping a pasted full host (docker.pkg.dev or the
// legacy gcr.io), which previously produced a broken image reference like
// "us-central1-docker.pkg.dev/my-project/us-docker.pkg.dev/my-project/repo/my-api".
func TestResolveImageNameGCP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		service  serviceinfo.ServiceInfo
		expected string
	}{
		{
			name: "bare registry name (documented convention)",
			service: serviceinfo.ServiceInfo{
				Name:         "my-api",
				Provider:     "gcp",
				Project:      "my-project",
				Region:       "us-central1",
				RegistryName: "my-repo",
			},
			expected: "us-central1-docker.pkg.dev/my-project/my-repo/my-api:v1.0.0",
		},
		{
			name: "no registry name falls back to project",
			service: serviceinfo.ServiceInfo{
				Name:     "my-api",
				Provider: "gcp",
				Project:  "my-project",
				Region:   "us-central1",
			},
			expected: "us-central1-docker.pkg.dev/my-project/my-project/my-api:v1.0.0",
		},
		{
			name: "pasted full Artifact Registry host is not double-wrapped",
			service: serviceinfo.ServiceInfo{
				Name:         "my-api",
				Provider:     "gcp",
				Project:      "my-project",
				Region:       "us-central1",
				RegistryName: "us-docker.pkg.dev/my-project/repo",
			},
			expected: "us-docker.pkg.dev/my-project/repo/my-api:v1.0.0",
		},
		{
			name: "pasted legacy gcr.io host is not double-wrapped",
			service: serviceinfo.ServiceInfo{
				Name:         "my-api",
				Provider:     "gcp",
				Project:      "my-project",
				Region:       "us-central1",
				RegistryName: "gcr.io/my-project",
			},
			expected: "gcr.io/my-project/my-api:v1.0.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := build.ResolveImageName(tt.service, "", "v1.0.0")
			require.Equal(t, tt.expected, result)
		})
	}
}

func TestResolveImageNameAWS(t *testing.T) {
	t.Parallel()

	svc := *serviceinfo.NewServiceInfo(map[string]any{
		"name": "api", "provider": "aws", "region": "us-east-1",
		"aws": map[string]any{"account_id": "012345678901"},
	}, "services/api")
	require.Equal(t, "012345678901.dkr.ecr.us-east-1.amazonaws.com/api:v1", build.ResolveImageName(svc, svc.RegistryName, "v1"))

	svc.RegistryName = "123456789012"
	svc.Config = nil
	require.Equal(t, "123456789012.dkr.ecr.us-east-1.amazonaws.com/api:v1", build.ResolveImageName(svc, svc.RegistryName, "v1"))
}

// The go tool reads anything after its packages as another package, so
// build.flags go right after `go build`. This is the build block from
// examples/GCP-Cloud-Run/go.yaml.
func TestBuildFlagsGoBeforeGoPackages(t *testing.T) {
	t.Parallel()

	flags := []serviceinfo.BuildFlag{{Name: "ldflags", Values: []string{"-s", "-w"}}}
	cases := []struct {
		name, lang, cmd, want string
	}{
		{"package path", "go", "go build -o ./dist/server ./cmd/server", "go build -ldflags='-s -w' -o ./dist/server ./cmd/server"},
		{"no package", "go", "go build -o ./dist", "go build -ldflags='-s -w' -o ./dist"},
		{"after cd", "go", "cd api && go build ./cmd/api", "cd api && go build -ldflags='-s -w' ./cmd/api"},
		{"two builds", "go", "go build ./a; go install ./b", "go build -ldflags='-s -w' ./a; go install -ldflags='-s -w' ./b"},
		{"not go", "node", "npm run build", "npm run build -ldflags='-s -w'"},
		{"cargo", "rust", "cargo build --release", "cargo build --release --ldflags='-s -w'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			svc := serviceinfo.ServiceInfo{Name: "web", BuildConfig: serviceinfo.BuildConfig{Language: c.lang, Cmd: c.cmd, Flags: flags}}
			require.Equal(t, c.want, build.GenerateBuildCommandString(svc))
			cmd, _ := build.GenerateBuildCommand(svc, "", "")
			require.Equal(t, []string{"/bin/sh", "-c", c.want}, cmd)
		})
	}
}

// A $ in a flag value (a shell variable) is kept, not read as a regexp group.
func TestBuildFlagsKeepDollarSigns(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "web", BuildConfig: serviceinfo.BuildConfig{
		Language: "go",
		Cmd:      "go build ./cmd/server",
		Flags:    []serviceinfo.BuildFlag{{Name: "ldflags", Values: []string{"-X main.version=$VERSION"}}},
	}}
	require.Equal(t, "go build -ldflags='-X main.version=$VERSION' ./cmd/server", build.GenerateBuildCommandString(svc))
}
