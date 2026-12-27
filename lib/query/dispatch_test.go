package query_test

import (
	"fmt"
	"testing"

	"github.com/sid-technologies/pilum/lib/query"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestGenerateStatusCommandGCP(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "api-gateway",
		Type:     "gcp-cloud-run",
		Provider: "gcp",
		Region:   "us-central1",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Equal(t, "gcloud", cmd[0])
	require.Contains(t, cmd, "services")
}

func TestGenerateStatusCommandGCPJob(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "data-processor",
		Type:     "gcp-cloud-run-job",
		Provider: "gcp",
		Region:   "us-central1",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Contains(t, cmd, "jobs")
}

func TestGenerateStatusCommandAzure(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-app",
		Type:     "azure-container-apps",
		Provider: "azure",
		Project:  "my-rg",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Equal(t, "az", cmd[0])
}

func TestGenerateStatusCommandAWS(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-function",
		Type:     "aws-lambda",
		Provider: "aws",
		Region:   "us-east-1",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Equal(t, "aws", cmd[0])
}

func TestGenerateStatusCommandCloudflare(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-site",
		Type:     "cloudflare-pages",
		Provider: "cloudflare",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Equal(t, "npx", cmd[0])
}

func TestGenerateStatusCommandUnsupported(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-formula",
		Type:     "homebrew",
		Provider: "homebrew",
	}

	_, err := query.GenerateStatusCommand(svc)

	require.Error(t, err)
}

func TestGenerateStatusCommandProviderFallback(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-service",
		Type:     "gcp",
		Provider: "gcp",
		Region:   "us-central1",
	}

	cmd, err := query.GenerateStatusCommand(svc)

	require.NoError(t, err)
	require.Equal(t, "gcloud", cmd[0])
}

func TestGenerateLogsCommandGCP(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "api-gateway",
		Type:     "gcp-cloud-run",
		Provider: "gcp",
		Region:   "us-central1",
	}

	cmd, err := query.GenerateLogsCommand(svc, 50, false)

	require.NoError(t, err)
	require.Equal(t, "gcloud", cmd[0])
	require.Equal(t, []string{"gcloud", "logging", "read"}, cmd[:3])
}

func TestGenerateLogsCommandUnsupported(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "my-formula",
		Type:     "homebrew",
		Provider: "homebrew",
	}

	_, err := query.GenerateLogsCommand(svc, 50, false)

	require.Error(t, err)
}

func TestParseGCPStatusResponse(t *testing.T) {
	t.Parallel()

	jsonOutput := `{
		"metadata": {
			"annotations": {
				"run.googleapis.com/lastModifiedTimestamp": "2025-01-15T10:30:00Z"
			}
		},
		"status": {
			"url": "https://api-gateway-abc123.run.app",
			"conditions": [
				{"type": "Ready", "status": "True"}
			]
		},
		"spec": {
			"template": {
				"spec": {
					"containers": [
						{"image": "gcr.io/my-project/api-gateway:v1.2.3"}
					]
				}
			}
		}
	}`

	svc := serviceinfo.ServiceInfo{
		Name:     "api-gateway",
		Type:     "gcp-cloud-run",
		Provider: "gcp",
		Region:   "us-central1",
	}

	status := query.ParseStatusResponse(jsonOutput, svc)

	require.Equal(t, "api-gateway", status.Name)
	require.Equal(t, "gcp", status.Provider)
	require.Equal(t, "us-central1", status.Region)
	require.Equal(t, "Ready", status.Status)
	require.Equal(t, "https://api-gateway-abc123.run.app", status.URL)
	require.Equal(t, "gcr.io/my-project/api-gateway:v1.2.3", status.Image)
	require.Equal(t, "2025-01-15T10:30:00Z", status.Updated)
}

func TestParseGCPStatusResponseNotReady(t *testing.T) {
	t.Parallel()

	jsonOutput := `{
		"status": {
			"conditions": [
				{"type": "Ready", "status": "False"}
			]
		}
	}`

	svc := serviceinfo.ServiceInfo{
		Name:     "api-gateway",
		Type:     "gcp-cloud-run",
		Provider: "gcp",
	}

	status := query.ParseStatusResponse(jsonOutput, svc)

	require.Equal(t, "NotReady", status.Status)
}

func TestParseAzureStatusResponse(t *testing.T) {
	t.Parallel()

	jsonOutput := `{
		"location": "eastus",
		"properties": {
			"provisioningState": "Succeeded",
			"configuration": {
				"ingress": {
					"fqdn": "my-app.azurecontainerapps.io"
				}
			},
			"template": {
				"containers": [
					{"image": "myregistry.azurecr.io/my-app:v1.0"}
				]
			}
		}
	}`

	svc := serviceinfo.ServiceInfo{
		Name:     "my-app",
		Type:     "azure-container-apps",
		Provider: "azure",
	}

	status := query.ParseStatusResponse(jsonOutput, svc)

	require.Equal(t, "my-app", status.Name)
	require.Equal(t, "azure", status.Provider)
	require.Equal(t, "Succeeded", status.Status)
	require.Equal(t, "https://my-app.azurecontainerapps.io", status.URL)
	require.Equal(t, "myregistry.azurecr.io/my-app:v1.0", status.Image)
	require.Equal(t, "eastus", status.Region)
}

func TestParseAWSStatusResponse(t *testing.T) {
	t.Parallel()

	jsonOutput := `{
		"Configuration": {
			"State": "Active",
			"LastModified": "2025-01-15T10:30:00Z"
		}
	}`

	svc := serviceinfo.ServiceInfo{
		Name:     "my-function",
		Type:     "aws-lambda-sam",
		Provider: "aws",
		Region:   "us-east-1",
	}

	status := query.ParseStatusResponse(jsonOutput, svc)

	require.Equal(t, "my-function", status.Name)
	require.Equal(t, "aws", status.Provider)
	require.Equal(t, "Active", status.Status)
	require.Equal(t, "2025-01-15T10:30:00Z", status.Updated)
}

func TestParseStatusResponseInvalidJSON(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name:     "api-gateway",
		Type:     "gcp-cloud-run",
		Provider: "gcp",
		Region:   "us-central1",
	}

	status := query.ParseStatusResponse("not json", svc)

	require.Equal(t, "Unknown", status.Status)
}

func migService() serviceinfo.ServiceInfo {
	return serviceinfo.ServiceInfo{
		Name:     "statio-egress-proxy",
		Type:     "gcp-mig-container",
		Provider: "gcp",
		Project:  "statio-499700",
		Region:   "us-central1",
		Config: map[string]any{"mig": map[string]any{
			"name": "egress-proxy-mig", "zone": "us-central1-a", "template_base": "egress-proxy-tpl",
		}},
	}
}

func TestGenerateStatusCommandMIG(t *testing.T) {
	t.Parallel()

	cmd, err := query.GenerateStatusCommand(migService())
	require.NoError(t, err)
	require.Equal(t, []string{
		"gcloud", "compute", "instance-groups", "managed", "describe", "egress-proxy-mig",
		"--format", "json",
		"--zone", "us-central1-a",
		"--project", "statio-499700",
	}, cmd)
}

func TestGenerateLogsCommandMIGUnsupported(t *testing.T) {
	t.Parallel()

	_, err := query.GenerateLogsCommand(migService(), 50, false)
	require.ErrorContains(t, err, "not supported for gcp-mig-container")
}

func TestParseStatusResponseMIG(t *testing.T) {
	t.Parallel()

	const tpl = "https://www.googleapis.com/compute/v1/projects/statio-499700/global/instanceTemplates/"

	stable := `{
	  "instanceTemplate": "` + tpl + `egress-proxy-tpl-v2",
	  "targetSize": 3,
	  "currentActions": {"none": 3, "creating": 0},
	  "versions": [{"instanceTemplate": "` + tpl + `egress-proxy-tpl-v2"}],
	  "status": {"isStable": true, "versionTarget": {"isReached": true}}
	}`
	got := query.ParseStatusResponse(stable, migService())
	require.Equal(t, "Ready", got.Status)
	require.Equal(t, "egress-proxy-tpl-v2", got.Template)
	require.Equal(t, "3/3", got.Replicas)
	require.Equal(t, "us-central1-a", got.Region)
	require.Empty(t, got.Image)

	// Mid-rollout: one surge instance being created on the new template.
	rolling := `{
	  "targetSize": 3,
	  "currentActions": {"none": 2, "creating": 1},
	  "versions": [{"instanceTemplate": "` + tpl + `egress-proxy-tpl-v3"}],
	  "status": {"isStable": false, "versionTarget": {"isReached": false}}
	}`
	got = query.ParseStatusResponse(rolling, migService())
	require.Equal(t, "Updating", got.Status)
	require.Equal(t, "egress-proxy-tpl-v3", got.Template)
	require.Equal(t, "2/3", got.Replicas)

	require.Equal(t, "Unknown", query.ParseStatusResponse("not json", migService()).Status)
}

func TestECSStatus(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{
		Name: "api", Provider: "aws", Type: "aws-ecs", Region: "us-east-1",
		Config: map[string]any{"ecs": map[string]any{"cluster": "prod"}},
	}

	cmd, err := query.GenerateStatusCommand(svc)
	require.NoError(t, err)
	require.Equal(t, "describe-services", cmd[2])

	cmd, err = query.GenerateLogsCommand(svc, 50, false)
	require.NoError(t, err)
	require.Equal(t, "/ecs/api", cmd[3])

	described := func(running int, deployments string) string {
		return `{"services": [{"serviceName": "api", "status": "ACTIVE", "desiredCount": 2, "runningCount": ` +
			fmt.Sprint(running) + `, "taskDefinition": "arn:aws:ecs:us-east-1:123456789012:task-definition/api:42",
			"deployments": [` + deployments + `]}], "failures": []}`
	}
	const done = `{"status": "PRIMARY", "rolloutState": "COMPLETED"}`

	status := query.ParseStatusResponse(described(2, done), svc)
	require.Equal(t, "Ready", status.Status)
	require.Equal(t, "api:42", status.Revision)
	require.Equal(t, "2/2", status.Replicas)

	require.Equal(t, "Deploying", query.ParseStatusResponse(described(2, `{"status": "PRIMARY", "rolloutState": "IN_PROGRESS"}, {"status": "ACTIVE"}`), svc).Status)
	require.Equal(t, "Failed", query.ParseStatusResponse(described(0, `{"status": "PRIMARY", "rolloutState": "FAILED"}`), svc).Status)
	require.Equal(t, "NotReady", query.ParseStatusResponse(described(1, done), svc).Status)
	require.Equal(t, "Unknown", query.ParseStatusResponse(`{"services": [], "failures": [{"reason": "MISSING"}]}`, svc).Status)
}

func TestLambdaStatus(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "fn", Provider: "aws", Type: "aws-lambda-image", Region: "us-east-1"}

	cmd, err := query.GenerateStatusCommand(svc)
	require.NoError(t, err)
	require.Equal(t, []string{"aws", "lambda", "get-function-configuration", "--function-name", "fn", "--output", "json",
		"--qualifier", "live", "--region", "us-east-1"}, cmd)

	status := query.ParseStatusResponse(`{"Version": "12", "State": "Active", "LastModified": "2026-10-19T10:00:00.000+0000",
	  "ImageUri": "123456789012.dkr.ecr.us-east-1.amazonaws.com/fn:v3"}`, svc)
	require.Equal(t, "Active", status.Status)
	require.Equal(t, "live → version 12", status.Revision)
	require.Equal(t, "123456789012.dkr.ecr.us-east-1.amazonaws.com/fn:v3", status.Image)

	require.Equal(t, "Unknown", query.ParseStatusResponse(`{}`, svc).Status)
}

func workerService() serviceinfo.ServiceInfo {
	return serviceinfo.ServiceInfo{
		Name: "edge", Type: "cloudflare-workers", Provider: "cloudflare", Path: "edge",
		Config: map[string]any{"cloudflare": map[string]any{"account_id": "acc"}},
	}
}

func TestWorkerCommands(t *testing.T) {
	t.Parallel()

	cmd, err := query.GenerateStatusCommand(workerService())
	require.NoError(t, err)
	require.Contains(t, cmd[2], "wrangler deployments status --json")

	cmd, err = query.GenerateLogsCommand(workerService(), 50, true)
	require.NoError(t, err)
	require.Contains(t, cmd[2], "wrangler tail")

	// wrangler has no way to read past logs.
	_, err = query.GenerateLogsCommand(workerService(), 50, false)
	require.ErrorContains(t, err, "use --follow")
}

func TestParseStatusResponseWorker(t *testing.T) {
	t.Parallel()

	const versions = `[
	  {"id": "11111111-0000-4000-8000-000000000000", "annotations": {"workers/tag": "v1.0.0"}},
	  {"id": "22222222-0000-4000-8000-000000000000", "annotations": {}}
	]`
	tests := []struct {
		name, output, status, revision string
	}{
		{
			"one version",
			`{"created_on": "2026-12-02T10:00:00Z", "versions": [{"version_id": "11111111-0000-4000-8000-000000000000", "percentage": 100}]}` + versions,
			"Active", "11111111 (v1.0.0)",
		},
		{
			"gradual rollout",
			`{"created_on": "2026-12-02T10:00:00Z", "versions": [{"version_id": "22222222-0000-4000-8000-000000000000", "percentage": 12.5},
			  {"version_id": "11111111-0000-4000-8000-000000000000", "percentage": 87.5}]}` + versions,
			"Active", "12.5% 22222222, 87.5% 11111111 (v1.0.0)",
		},
		{"not JSON", "oops", "Unknown", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			status := query.ParseStatusResponse(tt.output, workerService())
			require.Equal(t, tt.status, status.Status)
			require.Equal(t, tt.revision, status.Revision)
		})
	}
}
