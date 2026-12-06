package compose

import (
	"testing"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestResolveImageNameUsesTheServicesImage(t *testing.T) {
	t.Parallel()

	opts := Options{Tag: "latest"}
	svc := serviceinfo.ServiceInfo{Name: "svc-a", Provider: "gcp", Region: "us-central1", Project: "p",
		Image: "us-docker.pkg.dev/p/apps/svc-a:v1"}
	require.Equal(t, "us-docker.pkg.dev/p/apps/svc-a:v1", resolveImageName(svc, opts))

	svc.Image = "localhost:5000/apps/svc-a"
	require.Equal(t, "localhost:5000/apps/svc-a:latest", resolveImageName(svc, opts))

	svc.Image = "ghcr.io/o/svc-a@sha256:abc"
	require.Equal(t, "ghcr.io/o/svc-a@sha256:abc", resolveImageName(svc, opts))

	// --registry still wins.
	require.Equal(t, "reg.example/svc-a:latest", resolveImageName(svc, Options{Tag: "latest", Registry: "reg.example"}))
}
