package cloudflare

import (
	"fmt"
	"path/filepath"
	"strings"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/shellutil"
)

// GenerateWorkerDeployCommand creates a shell script that deploys a Worker
// with wrangler, run from the service directory. wrangler uploads a new
// version and sends it all traffic. The version is tagged with the release,
// so status can show it and rollback can find it. "latest" (a deploy without
// --tag) says nothing about a version, so it isn't recorded.
func GenerateWorkerDeployCommand(svc serviceinfo.ServiceInfo, tag string) string {
	cfg := ParseConfig(svc.Config)

	command := "npx wrangler deploy" + wranglerFlags(cfg)
	if tag != "" && tag != "latest" {
		command += " --tag=" + shellutil.Quote(tag)
	}

	return credentialsScript(cfg) + "\n" + command
}

// GenerateWorkerStatusCommand lists what is live and the recent versions, as
// two JSON documents: `deployments status` names versions only by ID, and
// their tags are in `versions list`.
func GenerateWorkerStatusCommand(svc serviceinfo.ServiceInfo) []string {
	flags := wranglerFlags(ParseConfig(svc.Config))
	return workerCommand(svc,
		"npx wrangler deployments status --json"+flags+" &&\nnpx wrangler versions list --json"+flags)
}

// GenerateWorkerDeploymentsCommand lists the 10 most recent deployments and
// the 10 most recent versions, as two JSON documents.
func GenerateWorkerDeploymentsCommand(svc serviceinfo.ServiceInfo) []string {
	flags := wranglerFlags(ParseConfig(svc.Config))
	return workerCommand(svc,
		"npx wrangler deployments list --json"+flags+" &&\nnpx wrangler versions list --json"+flags)
}

// GenerateWorkerRollbackCommand sends all traffic to an earlier version.
// --yes and --message answer wrangler's prompts.
func GenerateWorkerRollbackCommand(svc serviceinfo.ServiceInfo, versionID string) []string {
	return workerCommand(svc, fmt.Sprintf("npx wrangler rollback %s --yes --message=%s%s",
		shellutil.Quote(versionID), shellutil.Quote("pilum rollback"), wranglerFlags(ParseConfig(svc.Config))))
}

// GenerateWorkerTailCommand streams a Worker's logs until interrupted.
func GenerateWorkerTailCommand(svc serviceinfo.ServiceInfo) []string {
	return workerCommand(svc, "exec npx wrangler tail --format=pretty"+wranglerFlags(ParseConfig(svc.Config)))
}

// workerCommand wraps a wrangler command that runs outside a recipe step. It
// moves to the service directory first: that is where wrangler finds its
// config file, and npx the wrangler version the project pins.
func workerCommand(svc serviceinfo.ServiceInfo, command string) []string {
	dir := svc.Path
	if dir == "" {
		dir = "."
	}
	// "./" keeps a folder named like an option from being read as one.
	if !filepath.IsAbs(dir) {
		dir = "./" + dir
	}

	return []string{"/bin/sh", "-c", strings.Join([]string{
		"cd " + shellutil.Quote(dir) + " || exit 1",
		credentialsScript(ParseConfig(svc.Config)),
		command,
	}, "\n")}
}

// wranglerFlags are the flags every command on a Worker takes. There is no
// --name: the Worker's name comes from the wrangler config. Passing the pilum
// service name would create a second Worker when the two differ, and wrangler
// commands disagree on what --name means together with --env.
func wranglerFlags(cfg Config) string {
	var flags strings.Builder
	for _, flag := range []struct{ name, value string }{
		{"--config", cfg.WranglerConfig},
		{"--env", cfg.WranglerEnv},
	} {
		if flag.value != "" {
			flags.WriteString(" " + flag.name + "=" + shellutil.Quote(flag.value))
		}
	}
	return flags.String()
}

// credentialsScript exports the token and account ID under the names wrangler
// reads, and stops with a clear message when an env var they come from is
// unset.
func credentialsScript(cfg Config) string {
	// Account ID: read from an env var when account_id_env is set (keeps it out
	// of the config / a public repo), otherwise use the literal account_id.
	accountExport := "export CLOUDFLARE_ACCOUNT_ID=" + shellutil.Quote(cfg.AccountID)
	if cfg.AccountIDEnv != "" {
		accountExport = fmt.Sprintf(`if [ -z "$%[1]s" ]; then
  echo "Error: %[1]s environment variable is not set"
  exit 1
fi
export CLOUDFLARE_ACCOUNT_ID="$%[1]s"`, cfg.AccountIDEnv)
	}

	return fmt.Sprintf(`if [ -z "$%[1]s" ]; then
  echo "Error: %[1]s environment variable is not set"
  exit 1
fi
export CLOUDFLARE_API_TOKEN="$%[1]s"
%[2]s`, cfg.TokenEnv, accountExport)
}
