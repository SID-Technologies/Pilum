package query_test

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/query"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestLimitLogLines(t *testing.T) {
	t.Parallel()

	logs := "one\ntwo\nthree\n"
	lambda := serviceinfo.ServiceInfo{Name: "fn", Type: "aws-lambda", Provider: "aws"}
	ecs := serviceinfo.ServiceInfo{Name: "api", Type: "aws-ecs", Provider: "aws"}
	awsFallback := serviceinfo.ServiceInfo{Name: "x", Type: "custom", Provider: "aws"}
	cloudRun := serviceinfo.ServiceInfo{Name: "web", Type: "gcp-cloud-run", Provider: "gcp"}
	azure := serviceinfo.ServiceInfo{Name: "app", Type: "azure-container-apps", Provider: "azure"}

	tests := []struct {
		name  string
		svc   serviceinfo.ServiceInfo
		logs  string
		lines int
		want  string
	}{
		{"lambda keeps the last line", lambda, logs, 1, "three\n"},
		{"ecs keeps the last two", ecs, logs, 2, "two\nthree\n"},
		{"aws provider fallback", awsFallback, logs, 1, "three\n"},
		{"fewer lines than the limit", lambda, logs, 10, logs},
		{"no trailing newline", lambda, "one\ntwo", 1, "two\n"},
		{"zero means no limit", lambda, logs, 0, logs},
		{"empty output", lambda, "", 1, ""},
		// gcloud limits server-side (--limit), so its output is left alone.
		{"cloud run is untouched", cloudRun, logs, 1, logs},
		{"azure is untouched", azure, logs, 1, logs},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, query.LimitLogLines(tt.svc, tt.logs, tt.lines))
		})
	}
}

func TestGenerateLogsCommandLambdaSnapshotWindow(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "fn", Type: "aws-lambda", Provider: "aws", Region: "us-east-1"}

	cmd, err := query.GenerateLogsCommand(svc, 1, false)
	require.NoError(t, err)
	require.Contains(t, cmd, "--since")

	cmd, err = query.GenerateLogsCommand(svc, 1, true)
	require.NoError(t, err)
	require.NotContains(t, cmd, "--since")
}
