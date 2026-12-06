package serviceinfo_test

import (
	"testing"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestServiceInfoValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		service     *serviceinfo.ServiceInfo
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid service",
			service: &serviceinfo.ServiceInfo{
				Name:     "myservice",
				Provider: "gcp",
			},
			expectError: false,
		},
		{
			name: "missing name",
			service: &serviceinfo.ServiceInfo{
				Name:     "",
				Provider: "gcp",
			},
			expectError: true,
			errorMsg:    "missing required field: name",
		},
		{
			name: "missing provider",
			service: &serviceinfo.ServiceInfo{
				Name:     "myservice",
				Provider: "",
			},
			expectError: true,
			errorMsg:    "missing required field: provider",
		},
		{
			name: "missing both",
			service: &serviceinfo.ServiceInfo{
				Name:     "",
				Provider: "",
			},
			expectError: true,
			errorMsg:    "missing required field: name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.service.Validate()

			if tt.expectError {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.errorMsg)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestNewServiceInfo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		config         map[string]any
		path           string
		expectedName   string
		expectedRegion string
	}{
		{
			name: "basic service config",
			config: map[string]any{
				"name":     "myservice",
				"provider": "gcp",
				"region":   "us-central1",
				"project":  "my-project",
			},
			path:           "/path/to/service",
			expectedName:   "myservice",
			expectedRegion: "us-central1",
		},
		{
			name: "service with template",
			config: map[string]any{
				"name":     "myservice",
				"type":     "gcp-cloud-run",
				"template": "golang-api.v1.dockerfile",
			},
			path:         "/path/to/service",
			expectedName: "myservice",
		},
		{
			name: "service with type only",
			config: map[string]any{
				"name": "myservice",
				"type": "aws-lambda",
			},
			path:         "/path/to/service",
			expectedName: "myservice",
		},
		{
			name:         "empty config",
			config:       map[string]any{},
			path:         "/path/to/service",
			expectedName: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := serviceinfo.NewServiceInfo(tt.config, tt.path)

			require.NotNil(t, svc)
			require.Equal(t, tt.expectedName, svc.Name)
			require.Equal(t, tt.path, svc.Path)
			if tt.expectedRegion != "" {
				require.Equal(t, tt.expectedRegion, svc.Region)
			}
		})
	}
}

func TestNewServiceInfoProviderDerivation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		serviceType      string
		expectedProvider string
	}{
		{
			name:             "gcp-cloud-run type",
			serviceType:      "gcp-cloud-run",
			expectedProvider: "gcp",
		},
		{
			name:             "gcp type",
			serviceType:      "gcp",
			expectedProvider: "gcp",
		},
		{
			name:             "aws-lambda type",
			serviceType:      "aws-lambda",
			expectedProvider: "aws",
		},
		{
			name:             "aws-ecs type",
			serviceType:      "aws-ecs",
			expectedProvider: "aws",
		},
		{
			name:             "aws type",
			serviceType:      "aws",
			expectedProvider: "aws",
		},
		{
			name:             "azure-container-apps type",
			serviceType:      "azure-container-apps",
			expectedProvider: "azure",
		},
		{
			name:             "azure type",
			serviceType:      "azure",
			expectedProvider: "azure",
		},
		{
			name:             "homebrew type",
			serviceType:      "homebrew",
			expectedProvider: "homebrew",
		},
		{
			name:             "unknown type",
			serviceType:      "unknown",
			expectedProvider: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := map[string]any{
				"name": "myservice",
				"type": tt.serviceType,
			}

			svc := serviceinfo.NewServiceInfo(config, "/path")

			require.Equal(t, tt.expectedProvider, svc.Provider)
		})
	}
}

func TestNewServiceInfoExplicitProviderOverridesDerivation(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"type":     "gcp-cloud-run",
		"provider": "custom",
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.Equal(t, "custom", svc.Provider)
}

func TestNewServiceInfoWithBuildConfig(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"build": map[string]any{
			"language":    "go",
			"version":     "1.23",
			"cmd":         "go build -o ./dist/app",
			"version_var": "main.version",
			"env_vars": map[string]any{
				"CGO_ENABLED": "0",
				"GO111MODULE": "on",
			},
			"flags": map[string]any{
				"ldflags": []any{"-s", "-w"},
			},
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Equal(t, "go", svc.BuildConfig.Language)
	require.Equal(t, "1.23", svc.BuildConfig.Version)
	require.Equal(t, "go build -o ./dist/app", svc.BuildConfig.Cmd)
	require.Equal(t, "main.version", svc.BuildConfig.VersionVar)
	require.Len(t, svc.BuildConfig.EnvVars, 2)
	require.Len(t, svc.BuildConfig.Flags, 1)
}

func TestNewServiceInfoWithHomebrewConfig(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "homebrew",
		"homebrew": map[string]any{
			"tap_url":     "https://github.com/org/homebrew-tap",
			"project_url": "https://github.com/org/project",
			"token_env":   "GITHUB_TOKEN",
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	// Homebrew config is stored in the raw Config map, not parsed into a struct
	// The ingredients package is responsible for parsing it
	homebrewConfig, ok := svc.Config["homebrew"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "https://github.com/org/homebrew-tap", homebrewConfig["tap_url"])
	require.Equal(t, "https://github.com/org/project", homebrewConfig["project_url"])
	require.Equal(t, "GITHUB_TOKEN", homebrewConfig["token_env"])
}

func TestNewServiceInfoWithEnvVars(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"env_vars": map[string]any{
			"DATABASE_URL": "postgres://localhost/db",
			"API_KEY":      "secret",
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Len(t, svc.EnvVars, 2)
}

func TestNewServiceInfoWithSecrets(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"secrets": map[string]any{
			"DB_PASSWORD": "projects/123/secrets/db-pass",
			"API_SECRET":  "projects/123/secrets/api-secret",
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Len(t, svc.Secrets, 2)
}

func TestNewServiceInfoWithRuntime(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"runtime": map[string]any{
			"service": "my-cloud-run-service",
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Equal(t, "my-cloud-run-service", svc.Runtime.Service)
}

func TestNewServiceInfoPreservesRawConfig(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":         "myservice",
		"provider":     "gcp",
		"custom_field": "custom_value",
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.NotNil(t, svc.Config)
	require.Equal(t, "custom_value", svc.Config["custom_field"])
}

func TestNewServiceInfoWithNestedMap(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"build": map[string]any{
			"language": "go",
			"version":  "1.23",
			"cmd":      "go build",
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Equal(t, "go", svc.BuildConfig.Language)
}

func TestNewServiceInfoAllFields(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":          "full-service",
		"description":   "A complete service config",
		"type":          "gcp-cloud-run",
		"template":      "golang-api.v1.dockerfile",
		"provider":      "gcp",
		"region":        "us-central1",
		"project":       "my-project",
		"license":       "MIT",
		"registry_name": "my-registry",
	}

	svc := serviceinfo.NewServiceInfo(config, "/service/path")

	require.Equal(t, "full-service", svc.Name)
	require.Equal(t, "A complete service config", svc.Description)
	require.Equal(t, "gcp-cloud-run", svc.Type)
	require.Equal(t, "golang-api.v1.dockerfile", svc.Template)
	require.Equal(t, "gcp", svc.Provider)
	require.Equal(t, "us-central1", svc.Region)
	require.Equal(t, "my-project", svc.Project)
	require.Equal(t, "MIT", svc.License)
	require.Equal(t, "my-registry", svc.RegistryName)
	require.Equal(t, "/service/path", svc.Path)
}

func TestBuildFlagStruct(t *testing.T) {
	t.Parallel()

	flag := serviceinfo.BuildFlag{
		Name:   "ldflags",
		Values: []string{"-s", "-w", "-X main.version=1.0.0"},
	}

	require.Equal(t, "ldflags", flag.Name)
	require.Len(t, flag.Values, 3)
	require.Equal(t, "-s", flag.Values[0])
}

func TestEnvVarsStruct(t *testing.T) {
	t.Parallel()

	ev := serviceinfo.EnvVars{
		Name:  "DATABASE_URL",
		Value: "postgres://localhost/db",
	}

	require.Equal(t, "DATABASE_URL", ev.Name)
	require.Equal(t, "postgres://localhost/db", ev.Value)
}

func TestSecretsStruct(t *testing.T) {
	t.Parallel()

	secret := serviceinfo.Secrets{
		Name:  "API_KEY",
		Value: "projects/123/secrets/api-key",
	}

	require.Equal(t, "API_KEY", secret.Name)
	require.Equal(t, "projects/123/secrets/api-key", secret.Value)
}

func TestBuildConfigStruct(t *testing.T) {
	t.Parallel()

	bc := serviceinfo.BuildConfig{
		Language:   "go",
		Version:    "1.23",
		Cmd:        "go build -o app",
		VersionVar: "main.version",
		EnvVars: []serviceinfo.EnvVars{
			{Name: "CGO_ENABLED", Value: "0"},
		},
		Flags: []serviceinfo.BuildFlag{
			{Name: "ldflags", Values: []string{"-s", "-w"}},
		},
	}

	require.Equal(t, "go", bc.Language)
	require.Equal(t, "1.23", bc.Version)
	require.Equal(t, "go build -o app", bc.Cmd)
	require.Equal(t, "main.version", bc.VersionVar)
	require.Len(t, bc.EnvVars, 1)
	require.Len(t, bc.Flags, 1)
}

func TestRuntimeConfigStruct(t *testing.T) {
	t.Parallel()

	rc := serviceinfo.RuntimeConfig{
		Service: "my-service",
	}

	require.Equal(t, "my-service", rc.Service)
}

func TestDisplayName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		service  serviceinfo.ServiceInfo
		expected string
	}{
		{
			name: "single region service",
			service: serviceinfo.ServiceInfo{
				Name:          "api-gateway",
				Region:        "us-central1",
				IsMultiRegion: false,
			},
			expected: "api-gateway",
		},
		{
			name: "multi-region service",
			service: serviceinfo.ServiceInfo{
				Name:          "api-gateway",
				Region:        "us-central1",
				IsMultiRegion: true,
			},
			expected: "api-gateway (us-central1)",
		},
		{
			name: "multi-region without region set",
			service: serviceinfo.ServiceInfo{
				Name:          "api-gateway",
				Region:        "",
				IsMultiRegion: true,
			},
			expected: "api-gateway",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.expected, tt.service.DisplayName())
		})
	}
}

func TestExpandMultiRegion(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		service         serviceinfo.ServiceInfo
		expectedCount   int
		expectedRegions []string
	}{
		{
			name: "single region - no expansion",
			service: serviceinfo.ServiceInfo{
				Name:    "api",
				Region:  "us-central1",
				Regions: nil,
			},
			expectedCount:   1,
			expectedRegions: []string{"us-central1"},
		},
		{
			name: "multi-region - expands to 3",
			service: serviceinfo.ServiceInfo{
				Name:    "api",
				Regions: []string{"us-central1", "europe-west1", "asia-east1"},
			},
			expectedCount:   3,
			expectedRegions: []string{"us-central1", "europe-west1", "asia-east1"},
		},
		{
			name: "empty regions array - no expansion",
			service: serviceinfo.ServiceInfo{
				Name:    "api",
				Region:  "us-east1",
				Regions: []string{},
			},
			expectedCount:   1,
			expectedRegions: []string{"us-east1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := serviceinfo.ExpandMultiRegion(tt.service)

			require.Len(t, result, tt.expectedCount)

			for i, svc := range result {
				require.Equal(t, tt.service.Name, svc.Name)
				require.Equal(t, tt.expectedRegions[i], svc.Region)

				if tt.expectedCount > 1 {
					require.True(t, svc.IsMultiRegion)
					require.Nil(t, svc.Regions)
				}
			}
		})
	}
}

func TestNewServiceInfoWithRegions(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "global-api",
		"provider": "gcp",
		"project":  "my-project",
		"regions":  []any{"us-central1", "europe-west1", "asia-east1"},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.NotNil(t, svc)
	require.Equal(t, "global-api", svc.Name)
	require.Len(t, svc.Regions, 3)
	require.Contains(t, svc.Regions, "us-central1")
	require.Contains(t, svc.Regions, "europe-west1")
	require.Contains(t, svc.Regions, "asia-east1")
}

func TestParseBuildConfigWarm(t *testing.T) {
	t.Parallel()

	cmd := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{"warm": "go build ./..."}}, ".")
	require.Equal(t, "go build ./...", cmd.BuildConfig.Warm)
	require.False(t, cmd.BuildConfig.WarmDisabled)

	off := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{"warm": false}}, ".")
	require.True(t, off.BuildConfig.WarmDisabled)
	require.Empty(t, off.BuildConfig.Warm)

	auto := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{"warm": true}}, ".")
	require.False(t, auto.BuildConfig.WarmDisabled, "true means the automatic default")
}

func TestParseBuildConfigDockerCacheSet(t *testing.T) {
	t.Parallel()

	unset := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{}}, ".")
	require.False(t, unset.BuildConfig.DockerCacheSet)

	off := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{"docker_cache": false}}, ".")
	require.True(t, off.BuildConfig.DockerCacheSet, "an explicit false is set too")
	require.False(t, off.BuildConfig.DockerCache)
}

func TestParseBuildConfigFlagsSorted(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.NewServiceInfo(map[string]any{"name": "a", "build": map[string]any{"flags": map[string]any{
		"tags": "netgo", "ldflags": []any{"-s", "-w"}, "gcflags": "all=-N",
	}}}, ".")
	var args []string
	for _, f := range svc.BuildConfig.Flags {
		args = append(args, f.Arg())
	}
	require.Equal(t, []string{"-gcflags='all=-N'", "-ldflags='-s -w'", "-tags='netgo'"}, args)
}

func TestFlagArgsUseCargoStyleForRust(t *testing.T) {
	t.Parallel()

	flags := []serviceinfo.BuildFlag{{Name: "target", Values: []string{"x86_64-unknown-linux-musl"}}}
	rust := serviceinfo.BuildConfig{Language: "rust", Flags: flags}
	require.Equal(t, []string{"--target='x86_64-unknown-linux-musl'"}, rust.FlagArgs())

	goFlags := serviceinfo.BuildConfig{Language: "go", Flags: []serviceinfo.BuildFlag{{Name: "ldflags", Values: []string{"-s", "-w"}}}}
	require.Equal(t, []string{"-ldflags='-s -w'"}, goFlags.FlagArgs())
}

func TestNewServiceInfoBuildEnvVarsAndFlags(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"build": map[string]any{
			// Numbers and booleans are read as text, like env_vars elsewhere.
			"env_vars": map[string]any{"GOAMD64": "v3", "CGO_ENABLED": 0, "DEBUG": false},
			"flags":    map[string]any{"ldflags": []any{"-s", "-w"}},
		},
	}

	svc := serviceinfo.NewServiceInfo(config, "/path")

	require.Equal(t, []serviceinfo.EnvVars{
		{Name: "CGO_ENABLED", Value: "0"},
		{Name: "DEBUG", Value: "false"},
		{Name: "GOAMD64", Value: "v3"},
	}, svc.BuildConfig.EnvVars)
	require.NoError(t, svc.Validate())
}

func TestNewServiceInfoUnreadableBuildConfigFailsValidation(t *testing.T) {
	t.Parallel()

	config := map[string]any{
		"name":     "myservice",
		"provider": "gcp",
		"build": map[string]any{
			"env_vars": map[string]any{"LIST": []any{"a"}},
			"flags":    map[string]any{"ldflags": []any{"-X", 1}, "tags": 5},
		},
	}

	err := serviceinfo.NewServiceInfo(config, "/path").Validate()

	require.Error(t, err)
	require.Contains(t, err.Error(), "build.env_vars: LIST must be a string, number or boolean")
	require.Contains(t, err.Error(), "build.flags.ldflags: values must be strings; quote 1")
	require.Contains(t, err.Error(), "build.flags.tags must be a string or a list of strings")
}

func TestNewServiceInfoAWSAccountID(t *testing.T) {
	t.Parallel()

	parse := func(doc string) error {
		var config map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(doc), &config))
		return serviceinfo.NewServiceInfo(config, "/path").Validate()
	}

	require.NoError(t, parse("name: api\nprovider: aws\naws:\n  account_id: \"012345678901\"\n"))
	require.NoError(t, parse("name: api\nprovider: aws\naws:\n  account_id: 123456789012\n"))

	// Unquoted, the leading zero is gone.
	err := parse("name: api\nprovider: aws\naws:\n  account_id: 012345678901\n")
	require.ErrorContains(t, err, "aws.account_id")
	require.ErrorContains(t, err, "not a 12-digit AWS account ID")

	require.ErrorContains(t, parse("name: api\nprovider: aws\nregistry_name: my-registry\n"), "registry_name")

	// Other providers use registry_name for other things.
	require.NoError(t, parse("name: api\nprovider: gcp\nregistry_name: my-registry\n"))
}

// A type the provider can't be inferred from is left to the recipe lookup,
// which suggests the right type; only a service with neither is missing one.
func TestValidateLeavesUnknownTypeToRecipeLookup(t *testing.T) {
	t.Parallel()

	typo := serviceinfo.NewServiceInfo(map[string]any{"name": "svc", "type": "gcp-cloud-run-from-imag"}, ".")
	require.Empty(t, typo.Provider)
	require.NoError(t, typo.Validate())

	bare := serviceinfo.NewServiceInfo(map[string]any{"name": "svc"}, ".")
	require.ErrorContains(t, bare.Validate(), "missing required field: provider")
}
