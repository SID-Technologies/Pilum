package query

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sid-technologies/pilum/ingredients/aws"
	"github.com/sid-technologies/pilum/ingredients/azure"
	"github.com/sid-technologies/pilum/ingredients/cloudflare"
	"github.com/sid-technologies/pilum/ingredients/gcp"
	"github.com/sid-technologies/pilum/lib/ecsdeploy"
	"github.com/sid-technologies/pilum/lib/errors"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/workerversions"
)

// GenerateStatusCommand returns the CLI command to query a service's status.
func GenerateStatusCommand(svc serviceinfo.ServiceInfo) ([]string, error) {
	switch svc.Type {
	case "gcp-cloud-run":
		return gcp.GenerateStatusCommand(svc), nil
	case "gcp-cloud-run-job":
		return gcp.GenerateJobStatusCommand(svc), nil
	case "gcp-mig-container":
		return gcp.GenerateMIGDescribeCommand(svc), nil
	case "azure-container-apps":
		return azure.GenerateStatusCommand(svc), nil
	case "aws-lambda", "aws-lambda-image":
		return aws.GenerateLambdaStatusCommand(svc), nil
	case "aws-lambda-sam":
		return aws.GenerateStatusCommand(svc), nil
	case "aws-ecs":
		return aws.GenerateECSStatusCommand(svc), nil
	case "cloudflare-pages":
		return cloudflare.GenerateStatusCommand(svc), nil
	case "cloudflare-workers":
		return cloudflare.GenerateWorkerStatusCommand(svc), nil
	default:
		// Fall back to provider for templates that match the provider name
		switch svc.Provider {
		case "gcp":
			return gcp.GenerateStatusCommand(svc), nil
		case "azure":
			return azure.GenerateStatusCommand(svc), nil
		case "aws":
			return aws.GenerateStatusCommand(svc), nil
		case "cloudflare":
			return cloudflare.GenerateStatusCommand(svc), nil
		}
		return nil, errors.New("unsupported template for status: %s", svc.Type)
	}
}

// GenerateLogsCommand returns the CLI command to query a service's logs.
func GenerateLogsCommand(svc serviceinfo.ServiceInfo, lines int, follow bool) ([]string, error) {
	switch svc.Type {
	case "gcp-cloud-run":
		return gcp.GenerateLogsCommand(svc, lines, follow), nil
	case "gcp-cloud-run-job":
		return gcp.GenerateJobLogsCommand(svc, lines, follow), nil
	case "gcp-mig-container":
		// Not the provider fallback: that reads Cloud Run logs for a service
		// with this name, which doesn't exist.
		return nil, errors.New("logs are not supported for gcp-mig-container yet; use Cloud Logging for the MIG's instances")
	case "azure-container-apps":
		return azure.GenerateLogsCommand(svc, follow), nil
	case "aws-lambda", "aws-lambda-image", "aws-lambda-sam":
		return aws.GenerateLogsCommand(svc, follow), nil
	case "aws-ecs":
		return aws.GenerateECSLogsCommand(svc, follow), nil
	case "cloudflare-pages":
		return cloudflare.GenerateLogsCommand(svc), nil
	case "cloudflare-workers":
		if !follow {
			return nil, errors.New("wrangler only streams a Worker's logs, it can't read past ones: " +
				"use --follow, or the Worker's Logs tab in the Cloudflare dashboard")
		}
		return cloudflare.GenerateWorkerTailCommand(svc), nil
	default:
		switch svc.Provider {
		case "gcp":
			return gcp.GenerateLogsCommand(svc, lines, follow), nil
		case "azure":
			return azure.GenerateLogsCommand(svc, follow), nil
		case "aws":
			return aws.GenerateLogsCommand(svc, follow), nil
		case "cloudflare":
			return cloudflare.GenerateLogsCommand(svc), nil
		}
		return nil, errors.New("unsupported template for logs: %s", svc.Type)
	}
}

// LimitLogLines keeps the last `lines` lines of a logs snapshot for services
// whose logs command can't limit itself. `aws logs tail` (Lambda, ECS) has no
// line limit, so -n was ignored there; gcloud and az limit server-side and are
// returned as they are. lines <= 0 means no limit.
func LimitLogLines(svc serviceinfo.ServiceInfo, logs string, lines int) string {
	if lines <= 0 || !tailsCloudWatch(svc) {
		return logs
	}

	trimmed := strings.TrimRight(logs, "\n")
	if trimmed == "" {
		return logs
	}

	all := strings.Split(trimmed, "\n")
	if len(all) <= lines {
		return logs
	}

	return strings.Join(all[len(all)-lines:], "\n") + "\n"
}

// tailsCloudWatch reports whether GenerateLogsCommand reads the service's
// logs with `aws logs tail`.
func tailsCloudWatch(svc serviceinfo.ServiceInfo) bool {
	switch svc.Type {
	case "aws-lambda", "aws-lambda-image", "aws-lambda-sam", "aws-ecs":
		return true
	case "gcp-cloud-run", "gcp-cloud-run-job", "gcp-mig-container", "azure-container-apps", "cloudflare-pages", "cloudflare-workers":
		return false
	default:
		return svc.Provider == "aws"
	}
}

// ParseStatusResponse parses provider-specific JSON output into a ServiceStatus.
func ParseStatusResponse(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	switch svc.Type {
	case "gcp-cloud-run", "gcp-cloud-run-job":
		return parseGCPStatus(jsonOutput, svc)
	case "gcp-mig-container":
		return parseMIGStatus(jsonOutput, svc)
	case "azure-container-apps":
		return parseAzureStatus(jsonOutput, svc)
	case "aws-lambda", "aws-lambda-image":
		return parseLambdaStatus(jsonOutput, svc)
	case "aws-lambda-sam":
		return parseAWSStatus(jsonOutput, svc)
	case "aws-ecs":
		return parseECSStatus(jsonOutput, svc)
	case "cloudflare-workers":
		return parseWorkerStatus(jsonOutput, svc)
	default:
		switch svc.Provider {
		case "gcp":
			return parseGCPStatus(jsonOutput, svc)
		case "azure":
			return parseAzureStatus(jsonOutput, svc)
		case "aws":
			return parseAWSStatus(jsonOutput, svc)
		}
		return ServiceStatus{
			Name:     svc.DisplayName(),
			Provider: svc.Provider,
			Region:   svc.Region,
			Status:   "Unknown",
		}
	}
}

func parseGCPStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(jsonOutput), &data); err != nil {
		return status
	}

	// Extract status from conditions
	if conditions, ok := extractSlice(data, "status", "conditions"); ok {
		for _, c := range conditions {
			cond, ok := c.(map[string]any)
			if !ok {
				continue
			}
			if getStr(cond, "type") == "Ready" {
				if getStr(cond, "status") == "True" {
					status.Status = "Ready"
				} else {
					status.Status = "NotReady"
				}
			}
		}
	}

	// Extract URL
	if statusMap, ok := data["status"].(map[string]any); ok {
		if url, ok := statusMap["url"].(string); ok {
			status.URL = url
		}
	}

	// Extract image from template
	if tmpl, ok := extractMap(data, "spec", "template", "spec", "containers"); ok {
		if containers, ok := tmpl.([]any); ok && len(containers) > 0 {
			if container, ok := containers[0].(map[string]any); ok {
				if image, ok := container["image"].(string); ok {
					status.Image = image
				}
			}
		}
	}

	// Extract update time
	if meta, ok := data["metadata"].(map[string]any); ok {
		if annotations, ok := meta["annotations"].(map[string]any); ok {
			if ts, ok := annotations["run.googleapis.com/lastModifiedTimestamp"].(string); ok {
				status.Updated = ts
			}
		}
	}

	return status
}

// parseMIGStatus reads `gcloud compute instance-groups managed describe`.
// Ready means the group is stable and every instance runs the target
// template; anything else is a rollout (or autohealing) in progress.
func parseMIGStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	cfg := gcp.ParseMIGConfig(svc.Config)
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   cfg.Zone,
		Status:   "Unknown",
	}
	if status.Region == "" {
		status.Region = cfg.Region
	}

	var mig struct {
		InstanceTemplate string `json:"instanceTemplate"`
		TargetSize       int    `json:"targetSize"`
		CurrentActions   struct {
			None int `json:"none"`
		} `json:"currentActions"`
		Versions []struct {
			InstanceTemplate string `json:"instanceTemplate"`
		} `json:"versions"`
		Status struct {
			IsStable      bool `json:"isStable"`
			VersionTarget struct {
				IsReached bool `json:"isReached"`
			} `json:"versionTarget"`
		} `json:"status"`
	}
	err := json.Unmarshal([]byte(jsonOutput), &mig)
	if err != nil {
		return status
	}

	status.Status = "Updating"
	if mig.Status.IsStable && mig.Status.VersionTarget.IsReached {
		status.Status = "Ready"
	}

	template := mig.InstanceTemplate
	if len(mig.Versions) == 1 {
		template = mig.Versions[0].InstanceTemplate
	}
	status.Template = template[strings.LastIndex(template, "/")+1:]
	status.Replicas = fmt.Sprintf("%d/%d", mig.CurrentActions.None, mig.TargetSize)

	return status
}

func parseAzureStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(jsonOutput), &data); err != nil {
		return status
	}

	if props, ok := data["properties"].(map[string]any); ok {
		if state, ok := props["provisioningState"].(string); ok {
			status.Status = state
		}
		if cfg, ok := props["configuration"].(map[string]any); ok {
			if ingress, ok := cfg["ingress"].(map[string]any); ok {
				if fqdn, ok := ingress["fqdn"].(string); ok {
					status.URL = "https://" + fqdn
				}
			}
		}
		if tmpl, ok := props["template"].(map[string]any); ok {
			if containers, ok := tmpl["containers"].([]any); ok && len(containers) > 0 {
				if c, ok := containers[0].(map[string]any); ok {
					if image, ok := c["image"].(string); ok {
						status.Image = image
					}
				}
			}
		}
	}

	if loc, ok := data["location"].(string); ok && status.Region == "" {
		status.Region = loc
	}

	return status
}

func parseAWSStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(jsonOutput), &data); err != nil {
		return status
	}

	if config, ok := data["Configuration"].(map[string]any); ok {
		if state, ok := config["State"].(string); ok {
			status.Status = state
		}
		if lastMod, ok := config["LastModified"].(string); ok {
			status.Updated = lastMod
		}
	}

	return status
}

// parseLambdaStatus reads get-function-configuration for the alias: the
// version it serves and that version's state.
func parseLambdaStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	var fn struct {
		Version      string `json:"Version"`
		State        string `json:"State"`
		LastModified string `json:"LastModified"`
		ImageURI     string `json:"ImageUri"`
	}
	err := json.Unmarshal([]byte(jsonOutput), &fn)
	if err != nil || fn.State == "" {
		return status
	}
	cfg := aws.ParseLambdaConfig(svc)
	status.Status = fn.State
	status.Updated = fn.LastModified
	status.Image = fn.ImageURI
	status.Revision = fmt.Sprintf("%s → version %s", cfg.Alias, fn.Version)
	return status
}

func parseECSStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	ecsSvc, err := ecsdeploy.ParseService(jsonOutput, aws.ParseECSConfig(svc).Service)
	if err != nil {
		return status
	}
	status.Revision = ecsdeploy.Family(ecsSvc.TaskDefinition)
	status.Replicas = fmt.Sprintf("%d/%d", ecsSvc.RunningCount, ecsSvc.DesiredCount)

	primary, _ := ecsSvc.Primary()
	switch {
	case primary.RolloutState == "FAILED":
		status.Status = "Failed"
	case len(ecsSvc.Deployments) > 1 || primary.RolloutState == "IN_PROGRESS":
		status.Status = "Deploying"
	case ecsSvc.RunningCount < ecsSvc.DesiredCount:
		status.Status = "NotReady"
	default:
		status.Status = "Ready"
	}
	return status
}

// parseWorkerStatus reads what is live and the tags of the recent versions.
// A Worker mid gradual rollout serves several versions; each is shown with
// its share of traffic.
func parseWorkerStatus(jsonOutput string, svc serviceinfo.ServiceInfo) ServiceStatus {
	status := ServiceStatus{
		Name:     svc.DisplayName(),
		Provider: svc.Provider,
		Region:   svc.Region,
		Status:   "Unknown",
	}

	live, versions, err := workerversions.ParseStatus(jsonOutput)
	if err != nil || len(live.Versions) == 0 {
		return status
	}

	parts := make([]string, 0, len(live.Versions))
	for _, share := range live.Versions {
		label := workerversions.Label(versions, share.VersionID)
		if len(live.Versions) > 1 {
			label = fmt.Sprintf("%g%% %s", share.Percentage, label)
		}
		parts = append(parts, label)
	}
	status.Status = "Active"
	status.Revision = strings.Join(parts, ", ")
	status.Updated = live.CreatedOn
	return status
}

// getStr safely extracts a string from a map.
func getStr(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

// extractSlice navigates nested maps and returns a slice at the given path.
func extractSlice(data map[string]any, keys ...string) ([]any, bool) {
	current := any(data)
	for i, key := range keys {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		if i == len(keys)-1 {
			slice, ok := m[key].([]any)
			return slice, ok
		}
		current = m[key]
	}
	return nil, false
}

// extractMap navigates nested maps and returns the value at the given path.
func extractMap(data map[string]any, keys ...string) (any, bool) {
	current := any(data)
	for _, key := range keys {
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current = m[key]
	}
	return current, current != nil
}
