package build_test

import (
	"strings"
	"testing"

	"github.com/sid-technologies/pilum/ingredients/build"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func extractImageName(_ *testing.T, cmdImage string) (base, tag string) {
	parts := strings.SplitN(cmdImage, ":", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}

	return cmdImage, ""
}

func TestGenerateBuildCommand_ImageNameOverridesServiceName(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:         "sid-otel-collector",
		ImageName:    "otel-collector",
		Provider:     "gcp",
		Region:       "us",
		Project:      "sid-platform",
		RegistryName: "observability",
		BuildConfig: serviceinfo.BuildConfig{
			Cmd: "echo build",
		},
	}

	_, fullImage := build.GenerateBuildCommand(svc, "", "")

	base, _ := extractImageName(t, fullImage)
	require.Equal(t, "us-docker.pkg.dev/sid-platform/observability/otel-collector", base)
}

func TestGenerateBuildCommand_VersionFromPilumYaml(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "otel-collector",
		Version: "v0.1.0",
		BuildConfig: serviceinfo.BuildConfig{
			Cmd: "echo build",
		},
	}

	_, fullImage := build.GenerateBuildCommand(svc, "", "")

	_, tag := extractImageName(t, fullImage)
	require.Equal(t, "v0.1.0", tag)
}

func TestGenerateBuildCommand_CLITagOverridesYAMLVersion(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "otel-collector",
		Version: "v0.1.0",
		BuildConfig: serviceinfo.BuildConfig{
			Cmd: "echo build",
		},
	}

	_, fullImage := build.GenerateBuildCommand(svc, "", "abc1234")

	_, tag := extractImageName(t, fullImage)
	require.Equal(t, "abc1234", tag)
}

func TestGenerateBuildCommand_DefaultsToLatest(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name: "api",
		BuildConfig: serviceinfo.BuildConfig{
			Cmd: "echo build",
		},
	}

	_, fullImage := build.GenerateBuildCommand(svc, "", "")

	_, tag := extractImageName(t, fullImage)
	require.Equal(t, "latest", tag)
}

func TestResolveImageName_MIGContainerUsesImageRepository(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "statio-egress-proxy",
		Type:     "gcp-mig-container",
		Provider: "gcp",
		Region:   "us-central1",
		Project:  "statio-499700",
		Image:    "us-central1-docker.pkg.dev/statio-499700/statio/statio-egress-proxy",
	}

	require.Equal(t, "us-central1-docker.pkg.dev/statio-499700/statio/statio-egress-proxy:v2",
		build.ResolveImageName(svc, svc.RegistryName, "v2"))

	// Other types keep treating `image:` as something they don't build.
	svc.Type = "gcp-cloud-run"
	require.Equal(t, "us-central1-docker.pkg.dev/statio-499700/statio-499700/statio-egress-proxy:v2",
		build.ResolveImageName(svc, svc.RegistryName, "v2"))
}

func TestResolveImageName_UnknownProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		svc  serviceinfo.ServiceInfo
		tag  string
		want string
	}{
		{
			name: "registry_name prefixes the image",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", RegistryName: "registry.fly.io/acme"},
			tag:  "v1",
			want: "registry.fly.io/acme/web:v1",
		},
		{
			name: "trailing slash on registry_name",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", RegistryName: "registry.fly.io/acme/"},
			tag:  "v1",
			want: "registry.fly.io/acme/web:v1",
		},
		{
			name: "image_name replaces the service name",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", RegistryName: "ghcr.io/acme", ImageName: "site"},
			tag:  "v1",
			want: "ghcr.io/acme/site:v1",
		},
		{
			name: "no registry_name keeps the bare name",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly"},
			tag:  "v1",
			want: "web:v1",
		},
		{
			name: "image wins over registry_name",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", RegistryName: "ignored", Image: "registry.fly.io/acme-web"},
			tag:  "v1",
			want: "registry.fly.io/acme-web:v1",
		},
		{
			name: "image with a tag is used as written",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", Image: "localhost:5000/web:pinned"},
			tag:  "v1",
			want: "localhost:5000/web:pinned",
		},
		{
			name: "registry port is not a tag",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", Image: "localhost:5000/web"},
			tag:  "v1",
			want: "localhost:5000/web:v1",
		},
		{
			name: "image with a digest is used as written",
			svc:  serviceinfo.ServiceInfo{Name: "web", Provider: "fly", Image: "ghcr.io/acme/web@sha256:abc"},
			tag:  "v1",
			want: "ghcr.io/acme/web@sha256:abc",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, build.ResolveImageName(tt.svc, tt.svc.RegistryName, tt.tag))
		})
	}
}

func TestResolveImageName_KnownProviderIgnoresImage(t *testing.T) {
	t.Parallel()

	// For a built-in provider, image: means a pre-built image the service
	// deploys (from-image types), not the name of the one Pilum builds.
	svc := serviceinfo.ServiceInfo{Name: "web", Provider: "azure", RegistryName: "acme", Image: "elsewhere/web"}
	require.Equal(t, "acme.azurecr.io/web:v1", build.ResolveImageName(svc, svc.RegistryName, "v1"))
}
