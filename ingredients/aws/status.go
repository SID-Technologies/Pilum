// Package aws provides command generators for AWS services.
package aws

import (
	"fmt"
	"strings"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
)

// GenerateStatusCommand generates an AWS CLI command to describe a Lambda function.
func GenerateStatusCommand(svc serviceinfo.ServiceInfo) []string {
	cmd := []string{
		"aws", "lambda", "get-function",
		"--function-name", svc.Name,
		"--output", "json",
	}
	return withTarget(cmd, svc)
}

// GenerateLogsCommand generates an AWS CLI command to tail Lambda logs.
func GenerateLogsCommand(svc serviceinfo.ServiceInfo, follow bool) []string {
	function := ParseLambdaConfig(svc).Function
	// An ARN's function name is the segment after "function:".
	_, name, found := strings.Cut(function, ":function:")
	if found {
		function, _, _ = strings.Cut(name, ":")
	}
	logGroup := fmt.Sprintf("/aws/lambda/%s", function)
	cmd := []string{
		"aws", "logs", "tail", logGroup,
	}
	return withLogWindow(withTarget(cmd, svc), follow)
}

// SnapshotLogWindow is how far back a logs snapshot reads. `aws logs tail`
// defaults to the last 10 minutes, so a function that last ran an hour ago
// printed nothing, whatever -n asked for. It has no line limit either: the
// caller keeps the last N lines of what this window returns.
const SnapshotLogWindow = "1d"

// withLogWindow finishes an `aws logs tail` command: --follow streams from
// now, a snapshot reads SnapshotLogWindow back.
func withLogWindow(cmd []string, follow bool) []string {
	if follow {
		return append(cmd, "--follow")
	}

	return append(cmd, "--since", SnapshotLogWindow)
}
