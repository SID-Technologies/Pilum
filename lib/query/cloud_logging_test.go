package query_test

import (
	"strings"
	"testing"

	"github.com/sid-technologies/pilum/lib/query"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func TestRenderCloudLoggingEntries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "text payload with severity",
			raw:  `[{"timestamp": "2026-12-04T10:31:02.123456Z", "severity": "ERROR", "textPayload": "order 42 failed: timeout\n"}]`,
			want: "2026-12-04 10:31:02 ERROR order 42 failed: timeout\n",
		},
		{
			name: "text payload without severity reads as before",
			raw:  `[{"timestamp": "2026-12-04T10:31:02Z", "textPayload": "Listening on port 8080"}]`,
			want: "2026-12-04 10:31:02 Listening on port 8080\n",
		},
		{
			name: "DEFAULT severity is not shown",
			raw:  `[{"timestamp": "2026-12-04T10:31:02Z", "severity": "DEFAULT", "textPayload": "hi"}]`,
			want: "2026-12-04 10:31:02 hi\n",
		},
		{
			name: "slog JSON uses msg and level, other fields as key=value",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload":
				{"time": "2026-12-04T10:31:02Z", "level": "ERROR", "msg": "payment declined", "order": 42, "user": "a b"}}]`,
			want: "2026-12-04 10:31:02 ERROR payment declined order=42 user=\"a b\"\n",
		},
		{
			name: "Cloud Logging severity wins over the payload level",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "severity": "WARNING",
				"jsonPayload": {"message": "order 42 placed", "level": "info"}}]`,
			want: "2026-12-04 10:31:02 WARNING order 42 placed\n",
		},
		{
			name: "pino numeric level, pid and hostname dropped",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload":
				{"level": 50, "time": 1764844262000, "pid": 7, "hostname": "box", "msg": "db down", "retry": true}}]`,
			want: "2026-12-04 10:31:02 ERROR db down retry=true\n",
		},
		{
			name: "structlog event",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload":
				{"event": "user logged in", "level": "info", "user_id": "u_1"}}]`,
			want: "2026-12-04 10:31:02 INFO user logged in user_id=u_1\n",
		},
		{
			name: "no message key shows the fields",
			raw:  `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload": {"count": 3, "tags": ["a", "b"]}}]`,
			want: "2026-12-04 10:31:02 count=3 tags=[\"a\",\"b\"]\n",
		},
		{
			name: "long field values are cut",
			raw:  `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload": {"msg": "x", "blob": "` + strings.Repeat("y", 100) + `"}}]`,
			want: "2026-12-04 10:31:02 x blob=" + strings.Repeat("y", 80) + "...\n",
		},
		{
			name: "cloud logging metadata keys dropped",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload":
				{"message": "hi", "logging.googleapis.com/trace": "projects/p/traces/1"}}]`,
			want: "2026-12-04 10:31:02 hi\n",
		},
		{
			name: "http request",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "severity": "INFO", "httpRequest":
				{"requestMethod": "GET", "status": 200, "requestUrl": "https://web-abc.a.run.app/health", "latency": "0.002s"}}]`,
			want: "2026-12-04 10:31:02 INFO GET 200 https://web-abc.a.run.app/health 0.002s\n",
		},
		{
			name: "audit entry",
			raw: `[{"timestamp": "2026-12-04T10:31:02Z", "severity": "NOTICE", "protoPayload":
				{"methodName": "google.cloud.run.v1.Services.ReplaceService", "resourceName": "namespaces/p/services/web"}}]`,
			want: "2026-12-04 10:31:02 NOTICE google.cloud.run.v1.Services.ReplaceService namespaces/p/services/web\n",
		},
		{
			name: "missing fields leave a bare timestamp",
			raw:  `[{"timestamp": "2026-12-04T10:31:02Z"}]`,
			want: "2026-12-04 10:31:02\n",
		},
		{
			name: "unparsable timestamp is shown as given",
			raw:  `[{"timestamp": "yesterday", "textPayload": "hi"}]`,
			want: "yesterday hi\n",
		},
		{
			name: "newest-first input prints oldest first",
			raw: `[
				{"timestamp": "2026-12-04T10:33:00Z", "textPayload": "third"},
				{"timestamp": "2026-12-04T10:32:00Z", "jsonPayload": {"msg": "second"}},
				{"timestamp": "2026-12-04T10:31:00Z", "textPayload": "first"}]`,
			want: "2026-12-04 10:31:00 first\n2026-12-04 10:32:00 second\n2026-12-04 10:33:00 third\n",
		},
		{
			name: "no entries",
			raw:  "[]\n",
			want: "",
		},
		{
			name: "empty output",
			raw:  "",
			want: "",
		},
		{
			name: "output that isn't entries is passed through",
			raw:  "ERROR: (gcloud.logging.read) something\n",
			want: "ERROR: (gcloud.logging.read) something\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, query.RenderCloudLoggingEntries(tt.raw))
		})
	}
}

func TestRenderLogs(t *testing.T) {
	t.Parallel()

	const raw = `[{"timestamp": "2026-12-04T10:31:02Z", "jsonPayload": {"msg": "hi"}}]`
	const rendered = "2026-12-04 10:31:02 hi\n"

	tests := []struct {
		name string
		svc  serviceinfo.ServiceInfo
		want string
	}{
		{"cloud run service", serviceinfo.ServiceInfo{Type: "gcp-cloud-run", Provider: "gcp"}, rendered},
		{"cloud run job", serviceinfo.ServiceInfo{Type: "gcp-cloud-run-job", Provider: "gcp"}, rendered},
		{"gcp provider fallback", serviceinfo.ServiceInfo{Provider: "gcp"}, rendered},
		{"lambda passes through", serviceinfo.ServiceInfo{Type: "aws-lambda", Provider: "aws"}, raw},
		{"azure passes through", serviceinfo.ServiceInfo{Type: "azure-container-apps", Provider: "azure"}, raw},
		{"mig passes through", serviceinfo.ServiceInfo{Type: "gcp-mig-container", Provider: "gcp"}, raw},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, query.RenderLogs(tt.svc, raw))
		})
	}
}

// TestGenerateLogsCommandLimitIsServerSide checks that -n reaches gcloud as
// --limit on a newest-first read, so the rendered snapshot is the newest N.
func TestGenerateLogsCommandLimitIsServerSide(t *testing.T) {
	t.Parallel()

	svc := serviceinfo.ServiceInfo{Name: "web", Type: "gcp-cloud-run", Provider: "gcp", Region: "us-central1"}

	cmd, err := query.GenerateLogsCommand(svc, 2, false)

	require.NoError(t, err)
	require.Contains(t, cmd, "--limit=2")
	require.Contains(t, cmd, "--order=desc")
}
