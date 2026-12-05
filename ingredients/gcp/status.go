package gcp

import (
	"fmt"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// GenerateStatusCommand generates a gcloud command to describe a Cloud Run service.
func GenerateStatusCommand(svc serviceinfo.ServiceInfo) []string {
	cmd := []string{
		"gcloud", "run", "services", "describe", svc.Name,
		"--region", svc.Region,
		"--format", "json",
	}
	if svc.Project != "" {
		cmd = append(cmd, "--project", svc.Project)
	}
	return cmd
}

// GenerateJobStatusCommand generates a gcloud command to describe a Cloud Run Job.
func GenerateJobStatusCommand(svc serviceinfo.ServiceInfo) []string {
	cmd := []string{
		"gcloud", "run", "jobs", "describe", svc.Name,
		"--region", svc.Region,
		"--format", "json",
	}
	if svc.Project != "" {
		cmd = append(cmd, "--project", svc.Project)
	}
	return cmd
}

// GenerateLogsCommand generates a gcloud command to read the newest log
// entries of a Cloud Run service as JSON, or to stream them when follow is
// set. The snapshot reads Cloud Logging directly rather than through
// `gcloud run services logs read`, whose formatter prints only textPayload
// and so turns every structured (jsonPayload) line into a bare timestamp.
// The caller renders the JSON entries (query.RenderLogs).
func GenerateLogsCommand(svc serviceinfo.ServiceInfo, lines int, follow bool) []string {
	if follow {
		return tailLogsCommand("services", svc)
	}
	return readLogsCommand(svc, "cloud_run_revision", "service_name", lines)
}

// GenerateJobLogsCommand generates a gcloud command to read the newest log
// entries of a Cloud Run Job's executions as JSON, or to stream them when
// follow is set.
func GenerateJobLogsCommand(svc serviceinfo.ServiceInfo, lines int, follow bool) []string {
	if follow {
		return tailLogsCommand("jobs", svc)
	}
	return readLogsCommand(svc, "cloud_run_job", "job_name", lines)
}

// readLogsCommand reads a Cloud Run resource's log entries with `gcloud
// logging read`, newest first so --limit keeps the newest entries. gcloud's
// default freshness of one day applies, as it did for `run services logs read`.
func readLogsCommand(svc serviceinfo.ServiceInfo, resourceType, nameLabel string, lines int) []string {
	filter := fmt.Sprintf("resource.type=%q AND resource.labels.%s=%q", resourceType, nameLabel, svc.Name)
	if svc.Region != "" {
		filter += fmt.Sprintf(" AND resource.labels.location=%q", svc.Region)
	}

	cmd := []string{
		"gcloud", "logging", "read", filter,
		"--format=json",
		"--order=desc",
	}
	if lines > 0 {
		cmd = append(cmd, fmt.Sprintf("--limit=%d", lines))
	}
	if svc.Project != "" {
		cmd = append(cmd, "--project", svc.Project)
	}
	return cmd
}

// tailLogsCommand streams logs with `gcloud beta run {services|jobs} logs
// tail`, which needs gcloud's log-streaming component.
func tailLogsCommand(kind string, svc serviceinfo.ServiceInfo) []string {
	cmd := []string{
		"gcloud", "beta", "run", kind, "logs", "tail", svc.Name,
		"--region", svc.Region,
	}
	if svc.Project != "" {
		cmd = append(cmd, "--project", svc.Project)
	}
	return cmd
}
