package registry_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sid-technologies/pilum/lib/registry"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestRegisterDefaultHandlers(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	// Test that various handlers are registered with exact step names
	tests := []struct {
		stepName string
		provider string
		found    bool
	}{
		// GCP Cloud Run handlers (exact step names from recipe)
		{"build binary", "", true},
		{"build docker image", "", true},
		{"publish to registry", "", true},
		{"deploy to cloud run", "gcp", true},
		{"route traffic to latest", "gcp", true},

		// GCP Cloud Run Job handlers (exact step names from recipe)
		{"deploy job", "gcp", true},
		{"execute job", "gcp", true},

		// Homebrew handlers (exact step names from recipe)
		{"build binaries", "homebrew", true},
		{"create archives", "homebrew", true},
		{"generate checksums", "homebrew", true},
		{"update formula", "homebrew", true},
		{"push to tap", "homebrew", true},

		// npm handlers (exact step names from recipe)
		{"install dependencies", "npm", true},
		{"set version", "npm", true},
		{"build package", "npm", true},
		{"publish package", "npm", true},

		// Unknown
		{"unknown-step", "", false},
		{"build", "", false},  // old-style partial match should NOT work
		{"docker", "", false}, // old-style partial match should NOT work
	}

	for _, tt := range tests {
		t.Run(tt.stepName+"_"+tt.provider, func(t *testing.T) {
			t.Parallel()

			handler, found := reg.GetHandler(tt.stepName, tt.provider)
			require.Equal(t, tt.found, found, "step=%s provider=%s", tt.stepName, tt.provider)
			if tt.found {
				require.NotNil(t, handler)
			}
		})
	}
}

func TestBuildDockerImageHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	templates := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(templates, "golang-api.v1.dockerfile"), []byte("FROM scratch\n"), 0o600))

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:     "myservice",
			Type:     "gcp-cloud-run",
			Template: "golang-api.v1.dockerfile",
		},
		ImageName:    "gcr.io/project/myservice:latest",
		TemplatePath: templates,
	}

	handler, found := reg.GetHandler("build docker image", "")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	// Result should be []string
	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "docker", cmd[0])
	require.Equal(t, "build", cmd[1])
}

func TestPublishToRegistryHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		ImageName: "gcr.io/project/myservice:v1.0.0",
	}

	handler, found := reg.GetHandler("publish to registry", "")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, []string{"docker", "push", "gcr.io/project/myservice:v1.0.0"}, cmd)
}

func TestBuildBinaryHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name: "myservice",
			BuildConfig: serviceinfo.BuildConfig{
				Cmd: "go build -o ./dist/app",
			},
		},
		Tag: "v1.0.0",
	}

	handler, found := reg.GetHandler("build binary", "")
	require.True(t, found)

	result := handler(ctx)
	// Result can be nil if no build command configured, or []string
	if result != nil {
		cmd, ok := result.([]string)
		require.True(t, ok)
		require.Equal(t, "/bin/sh", cmd[0])
	}
}

func TestDeployToCloudRunHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:   "myservice",
			Region: "us-central1",
		},
		ImageName: "gcr.io/project/myservice:latest",
	}

	handler, found := reg.GetHandler("deploy to cloud run", "gcp")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, "run", cmd[1])
	require.Equal(t, "deploy", cmd[2])
}

// The from-image recipe must honor use_http2 and port, not just the build recipe.
func TestDeployFromImageHandler_UseHTTP2AndPort(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	handler, found := reg.GetHandler("deploy from image", "gcp")
	require.True(t, found)

	const image = "us-central1-docker.pkg.dev/p/r/app:v1"

	cmd, ok := handler(registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:   "app",
			Region: "us-central1",
			Image:  image,
			Config: map[string]any{"cloud_run": map[string]any{"port": 8080, "use_http2": true}},
		},
	}).([]string)
	require.True(t, ok)
	require.Contains(t, cmd, image)
	require.Contains(t, cmd, "--use-http2")
	require.Contains(t, cmd, "--port=8080")
}

// A from-image service mounting secrets fails its first deploy unless it runs as an identity that can read them.
func TestDeployFromImageHandler_ServiceAccount(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	handler, found := reg.GetHandler("deploy from image", "gcp")
	require.True(t, found)

	const sa = "mcp-runtime@p.iam.gserviceaccount.com"

	for name, sidecars := range map[string][]serviceinfo.Sidecar{
		"single container": nil,
		"multi container":  {{Name: "proxy", Image: "sidecar:latest"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			cmd, ok := handler(registry.StepContext{
				Service: serviceinfo.ServiceInfo{
					Name:     "app",
					Region:   "us-central1",
					Image:    "us-central1-docker.pkg.dev/p/r/app:v1",
					Config:   map[string]any{"cloud_run": map[string]any{"service_account": sa, "port": 8080}},
					Sidecars: sidecars,
				},
			}).([]string)
			require.True(t, ok)

			at := slices.Index(cmd, "--service-account")
			require.NotEqual(t, -1, at, "no --service-account: %v", cmd)
			require.Less(t, at+1, len(cmd))
			require.Equal(t, sa, cmd[at+1])
			require.Less(t, at, slices.Index(cmd, "--image"), "--service-account must precede the container flags: %v", cmd)
		})
	}
}

func TestRouteTrafficToLatestHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	handler, found := reg.GetHandler("route traffic to latest", "gcp")
	require.True(t, found)

	cmd, ok := handler(registry.StepContext{
		Service: serviceinfo.ServiceInfo{Name: "api", Region: "us-central1", Project: "proj"},
	}).([]string)
	require.True(t, ok)
	require.Equal(t, []string{
		"gcloud", "run", "services", "update-traffic", "api",
		"--to-latest", "--region", "us-central1", "--project", "proj",
	}, cmd)
}

func TestHomebrewBuildBinariesHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name: "myapp",
		},
		Tag: "v1.0.0",
	}

	handler, found := reg.GetHandler("build binaries", "homebrew")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "mkdir -p 'dist'")
	require.Contains(t, cmd, "GOOS=darwin")
}

func TestHomebrewCreateArchivesHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name: "myapp",
		},
		Tag: "v1.0.0",
	}

	handler, found := reg.GetHandler("create archives", "homebrew")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "tar -czf")
}

func TestHomebrewGenerateChecksumsHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	handler, found := reg.GetHandler("generate checksums", "homebrew")
	require.True(t, found)

	result := handler(registry.StepContext{})
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "shasum -a 256")
}

func TestHomebrewUpdateFormulaHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:        "myapp",
			Description: "Test app",
			License:     "MIT",
			Config: map[string]any{
				"homebrew": map[string]any{
					"project_url": "https://github.com/org/myapp",
				},
			},
		},
		Tag: "v1.0.0",
	}

	handler, found := reg.GetHandler("update formula", "homebrew")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "class Myapp < Formula")
}

func TestHomebrewPushToTapHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name: "myapp",
			Config: map[string]any{
				"homebrew": map[string]any{
					"tap_url":   "https://github.com/org/tap",
					"token_env": "GITHUB_TOKEN",
				},
			},
		},
		Tag: "v1.0.0",
	}

	handler, found := reg.GetHandler("push to tap", "homebrew")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "git clone")
	require.Contains(t, cmd, "git push")
}

func TestDeployJobHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:   "migrations",
			Region: "us-central1",
			Config: map[string]any{},
		},
		ImageName: "us-docker.pkg.dev/project/repo/migrations:latest",
	}

	handler, found := reg.GetHandler("deploy job", "gcp")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, "run", cmd[1])
	require.Equal(t, "jobs", cmd[2])
	require.Equal(t, "deploy", cmd[3])
	require.Equal(t, "migrations", cmd[4])
}

func TestExecuteJobHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:   "migrations",
			Region: "us-central1",
			Config: map[string]any{
				"job": map[string]any{
					"execute_on_deploy": true,
				},
			},
		},
	}

	handler, found := reg.GetHandler("execute job", "gcp")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, "execute", cmd[3])
	require.Contains(t, cmd, "--wait")
}

func TestExecuteJobHandlerSkipsWhenDisabled(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:   "migrations",
			Region: "us-central1",
			Config: map[string]any{},
		},
	}

	handler, found := reg.GetHandler("execute job", "gcp")
	require.True(t, found)

	result := handler(ctx)
	require.Nil(t, result) // Should return nil when execute_on_deploy is false
}

func TestProviderSpecificOverridesGeneric(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name: "myapp",
		},
		Tag: "v1.0.0",
	}

	// Generic build binary
	genericHandler, found := reg.GetHandler("build binary", "")
	require.True(t, found)

	// Homebrew-specific build binaries
	homebrewHandler, found := reg.GetHandler("build binaries", "homebrew")
	require.True(t, found)

	// They should be different handlers
	genericResult := genericHandler(ctx)
	homebrewResult := homebrewHandler(ctx)

	// Homebrew returns string, generic returns []string
	_, isString := homebrewResult.(string)
	require.True(t, isString, "homebrew build should return string")

	if genericResult != nil {
		_, isSlice := genericResult.([]string)
		require.True(t, isSlice, "generic build should return []string")
	}
}

func TestNpmInstallDependenciesHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	handler, found := reg.GetHandler("install dependencies", "npm")
	require.True(t, found)

	result := handler(registry.StepContext{})
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, []string{"npm", "ci"}, cmd)
}

func TestNpmSetVersionHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Tag: "v2.1.0",
	}

	handler, found := reg.GetHandler("set version", "npm")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "npm", cmd[0])
	require.Equal(t, "version", cmd[1])
	require.Equal(t, "2.1.0", cmd[2]) // v prefix stripped
}

func TestNpmBuildPackageHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			BuildConfig: serviceinfo.BuildConfig{
				Cmd: "npm run build",
			},
		},
	}

	handler, found := reg.GetHandler("build package", "npm")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.([]string)
	require.True(t, ok)
	require.Equal(t, "/bin/sh", cmd[0])
	require.Equal(t, "-c", cmd[1])
	require.Equal(t, "npm run build", cmd[2])
}

func TestNpmBuildPackageHandlerSkipsWhenNoBuildCmd(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{},
	}

	handler, found := reg.GetHandler("build package", "npm")
	require.True(t, found)

	result := handler(ctx)
	require.Nil(t, result) // No build cmd → nil
}

func TestNpmPublishPackageHandlerExecution(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	ctx := registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Config: map[string]any{
				"npm": map[string]any{
					"scope":     "@sid-technologies",
					"token_env": "NODE_AUTH_TOKEN",
				},
			},
		},
	}

	handler, found := reg.GetHandler("publish package", "npm")
	require.True(t, found)

	result := handler(ctx)
	require.NotNil(t, result)

	cmd, ok := result.(string)
	require.True(t, ok)
	require.Contains(t, cmd, "npm publish")
	require.Contains(t, cmd, "NODE_AUTH_TOKEN")
	require.Contains(t, cmd, "@sid-technologies")
}

func migStepContext(tag string) registry.StepContext {
	return registry.StepContext{
		Service: serviceinfo.ServiceInfo{
			Name:     "statio-egress-proxy",
			Type:     "gcp-mig-container",
			Provider: "gcp",
			Project:  "statio-499700",
			Region:   "us-central1",
			Image:    "us-central1-docker.pkg.dev/statio-499700/statio/statio-egress-proxy",
			Config: map[string]any{"mig": map[string]any{
				"name":          "egress-proxy-mig",
				"zone":          "us-central1-a",
				"template_base": "egress-proxy-tpl",
			}},
		},
		ImageName: "us-central1-docker.pkg.dev/statio-499700/statio/statio-egress-proxy:" + tag,
		Tag:       tag,
	}
}

func TestMIGContainerHandlers(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)
	ctx := migStepContext("v1.2.0")

	handler, found := reg.GetHandler("create instance template", "gcp")
	require.True(t, found)
	cmd, ok := handler(ctx).([]string)
	require.True(t, ok)
	require.NotEmpty(t, cmd[0], "runs the current pilum binary")
	require.Equal(t, []string{
		"mig-template",
		"--project", "statio-499700",
		"--mig", "egress-proxy-mig",
		"--name", "egress-proxy-tpl-v1-2-0",
		"--image", "us-central1-docker.pkg.dev/statio-499700/statio/statio-egress-proxy:v1.2.0",
		"--image-key", "container-image",
		"--zone", "us-central1-a",
	}, cmd[1:])

	handler, found = reg.GetHandler("start rolling update", "gcp")
	require.True(t, found)
	require.Equal(t, []string{
		"gcloud", "compute", "instance-groups", "managed", "rolling-action", "start-update", "egress-proxy-mig",
		"--version", "template=egress-proxy-tpl-v1-2-0",
		"--max-surge", "1",
		"--max-unavailable", "0",
		"--zone", "us-central1-a",
		"--project", "statio-499700",
	}, handler(ctx))

	handler, found = reg.GetHandler("wait for stable", "gcp")
	require.True(t, found)
	require.Equal(t, []string{
		"gcloud", "compute", "instance-groups", "managed", "wait-until", "egress-proxy-mig",
		"--stable",
		"--timeout", "600",
		"--zone", "us-central1-a",
		"--project", "statio-499700",
	}, handler(ctx))
}

func TestMIGContainerHandlersRegionalTemplate(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)
	ctx := migStepContext("v2")
	ctx.Service.Config["mig"] = map[string]any{
		"name":            "egress-proxy-mig",
		"region":          "us-central1",
		"template_base":   "egress-proxy-tpl",
		"template_region": "us-central1",
	}

	handler, _ := reg.GetHandler("create instance template", "gcp")
	cmd, ok := handler(ctx).([]string)
	require.True(t, ok)
	require.Equal(t, []string{"--region", "us-central1", "--template-region", "us-central1"}, cmd[len(cmd)-4:])
}

func TestMIGContainerHandlersRejectLatestTag(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)
	ctx := migStepContext("latest")

	// No command means the step fails rather than reusing <base>-latest.
	for _, step := range []string{"create instance template", "start rolling update"} {
		handler, found := reg.GetHandler(step, "gcp")
		require.True(t, found)
		require.Nil(t, handler(ctx), step)
	}
}

func TestAWSRegistryHandlers(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	run := func(step string, svc serviceinfo.ServiceInfo, image string) any {
		handler, found := reg.GetHandler(step, "aws")
		require.True(t, found, step)
		return handler(registry.StepContext{Service: svc, ImageName: image})
	}

	const image = "123456789012.dkr.ecr.us-east-1.amazonaws.com/api:v1"
	svc := *serviceinfo.NewServiceInfo(map[string]any{"name": "api", "provider": "aws", "region": "us-east-1"}, "api")

	login, ok := run("login to registry", svc, image).(string)
	require.True(t, ok)
	require.Contains(t, login, "docker login --username AWS --password-stdin")

	// Not in ECR: nothing to log in to.
	require.Nil(t, run("login to registry", svc, "ghcr.io/org/api:v1"))

	// The cache login only runs when the build uses the registry cache.
	require.Nil(t, run("login for build cache", svc, image))
	cached := svc
	cached.BuildConfig.DockerCache = true
	require.Equal(t, login, run("login for build cache", cached, image))

	// Repositories are created only when asked.
	require.Nil(t, run("create registry repository", svc, image))
	svc.Config["aws"] = map[string]any{"create_repository": true}
	require.NotNil(t, run("create registry repository", svc, image))
}

func TestECSRegistryHandlers(t *testing.T) {
	t.Parallel()

	reg := registry.NewCommandRegistry()
	registry.RegisterDefaultHandlers(reg)

	svc := *serviceinfo.NewServiceInfo(map[string]any{
		"name": "api", "provider": "aws", "type": "aws-ecs", "region": "us-east-1",
		"ecs": map[string]any{"cluster": "prod"},
	}, "api")
	ctx := registry.StepContext{Service: svc, ImageName: "123456789012.dkr.ecr.us-east-1.amazonaws.com/api:v1"}

	for step, sub := range map[string]string{"deploy to ecs": "ecs-deploy", "wait for ecs deployment": "ecs-wait"} {
		handler, found := reg.GetHandler(step, "aws")
		require.True(t, found, step)
		cmd, ok := handler(ctx).([]string)
		require.True(t, ok, step)
		require.Equal(t, sub, cmd[1], step)
		require.Contains(t, cmd, ctx.ImageName, step)
	}
}
