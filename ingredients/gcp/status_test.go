package gcp_test

import (
	"testing"

	"github.com/sid-technologies/pilum/ingredients/gcp"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestGenerateStatusCommand(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "api-gateway",
		Region:  "us-central1",
		Project: "my-project",
	}

	cmd := gcp.GenerateStatusCommand(svc)

	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, "run", cmd[1])
	require.Equal(t, "services", cmd[2])
	require.Equal(t, "describe", cmd[3])
	require.Equal(t, "api-gateway", cmd[4])
	require.Contains(t, cmd, "--region")
	require.Contains(t, cmd, "us-central1")
	require.Contains(t, cmd, "--format")
	require.Contains(t, cmd, "json")
	require.Contains(t, cmd, "--project")
	require.Contains(t, cmd, "my-project")
}

func TestGenerateStatusCommandNoProject(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:   "api-gateway",
		Region: "us-central1",
	}

	cmd := gcp.GenerateStatusCommand(svc)

	require.NotContains(t, cmd, "--project")
}

func TestGenerateJobStatusCommand(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "data-processor",
		Region:  "europe-west1",
		Project: "my-project",
	}

	cmd := gcp.GenerateJobStatusCommand(svc)

	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, "run", cmd[1])
	require.Equal(t, "jobs", cmd[2])
	require.Equal(t, "describe", cmd[3])
	require.Equal(t, "data-processor", cmd[4])
	require.Contains(t, cmd, "--region")
	require.Contains(t, cmd, "europe-west1")
	require.Contains(t, cmd, "--project")
}

func TestGenerateLogsCommand(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "api-gateway",
		Region:  "us-central1",
		Project: "my-project",
	}

	cmd := gcp.GenerateLogsCommand(svc, 100, false)

	require.Equal(t, []string{
		"gcloud", "logging", "read",
		`resource.type="cloud_run_revision" AND resource.labels.service_name="api-gateway" AND resource.labels.location="us-central1"`,
		"--format=json", "--order=desc", "--limit=100", "--project", "my-project",
	}, cmd)
}

func TestGenerateLogsCommandNoRegion(t *testing.T) {
	t.Parallel()

	cmd := gcp.GenerateLogsCommand(serviceinfo.ServiceInfo{Name: "web"}, 10, false)

	require.Equal(t, `resource.type="cloud_run_revision" AND resource.labels.service_name="web"`, cmd[3])
	require.NotContains(t, cmd, "--project")
}

func TestGenerateLogsCommandNoLines(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:   "api-gateway",
		Region: "us-central1",
	}

	cmd := gcp.GenerateLogsCommand(svc, 0, false)

	for _, arg := range cmd {
		require.NotContains(t, arg, "--limit")
	}
}

func TestGenerateJobLogsCommand(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:    "data-processor",
		Region:  "us-central1",
		Project: "my-project",
	}

	cmd := gcp.GenerateJobLogsCommand(svc, 50, false)

	require.Equal(t, []string{
		"gcloud", "logging", "read",
		`resource.type="cloud_run_job" AND resource.labels.job_name="data-processor" AND resource.labels.location="us-central1"`,
		"--format=json", "--order=desc", "--limit=50", "--project", "my-project",
	}, cmd)
}

func TestGenerateLogsCommandFollowTails(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "api", Region: "us-central1", Project: "p"}

	require.Equal(t,
		[]string{"gcloud", "beta", "run", "services", "logs", "tail", "api", "--region", "us-central1", "--project", "p"},
		gcp.GenerateLogsCommand(svc, 50, true))
	require.Equal(t,
		[]string{"gcloud", "beta", "run", "jobs", "logs", "tail", "api", "--region", "us-central1", "--project", "p"},
		gcp.GenerateJobLogsCommand(svc, 50, true))
}
