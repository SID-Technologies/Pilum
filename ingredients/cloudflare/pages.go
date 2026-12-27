package cloudflare

import (
	"fmt"
	"regexp"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/shellutil"
)

// releaseTag matches a full release version: 1.4.0 or v1.4.0. Pre-releases
// (v1.4.0-rc.1) don't match.
var releaseTag = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

// deploysToProduction reports whether a deploy with tag replaces the live site.
// cloudflare.production decides when it is set. Otherwise the production
// branch, "latest" and release versions do, and any other tag is a preview.
func deploysToProduction(cfg Config, tag string) bool {
	if cfg.Production != nil {
		return *cfg.Production
	}
	return tag == cfg.ProductionBranch || tag == "latest" || releaseTag.MatchString(tag)
}

// GenerateInstallCommand creates the dependency install command.
// Uses npm ci, pnpm install or yarn install from the lockfile, based on the
// package_manager config.
func GenerateInstallCommand(svc serviceinfo.ServiceInfo) []string {
	cfg := ParseConfig(svc.Config)

	switch cfg.PackageManager {
	case "pnpm":
		return []string{"pnpm", "install", "--frozen-lockfile"}
	case "yarn":
		return []string{"yarn", "install", "--frozen-lockfile"}
	}
	return []string{"npm", "ci"}
}

// GenerateBuildCommand creates the build command for the static site.
// Returns nil if no build command is configured (runner treats nil as success-skip).
func GenerateBuildCommand(svc serviceinfo.ServiceInfo) []string {
	if svc.BuildConfig.Cmd == "" {
		return nil
	}
	return []string{"/bin/sh", "-c", svc.BuildConfig.Cmd}
}

// GenerateDeployCommand creates a shell script that deploys to Cloudflare Pages via wrangler.
// Pages decides between production and preview by branch name, so a production
// deploy passes production_branch and a preview passes the tag.
func GenerateDeployCommand(svc serviceinfo.ServiceInfo, tag string) string {
	cfg := ParseConfig(svc.Config)

	tokenEnv := cfg.TokenEnv
	outputDir := cfg.OutputDir
	productionBranch := cfg.ProductionBranch

	branchFlag := fmt.Sprintf("--branch=%s", shellutil.Quote(tag))
	if deploysToProduction(cfg, tag) {
		branchFlag = fmt.Sprintf("--branch=%s", shellutil.Quote(productionBranch))
	}

	// Account ID: read from an env var when account_id_env is set (keeps it out
	// of the config / a public repo), otherwise use the literal account_id.
	accountExport := fmt.Sprintf("export CLOUDFLARE_ACCOUNT_ID=%s", shellutil.Quote(cfg.AccountID))
	if cfg.AccountIDEnv != "" {
		accountExport = fmt.Sprintf(`if [ -z "$%s" ]; then
  echo "Error: %s environment variable is not set"
  exit 1
fi
export CLOUDFLARE_ACCOUNT_ID="$%s"`, cfg.AccountIDEnv, cfg.AccountIDEnv, cfg.AccountIDEnv)
	}

	return fmt.Sprintf(`if [ -z "$%s" ]; then
  echo "Error: %s environment variable is not set"
  exit 1
fi
export CLOUDFLARE_API_TOKEN="$%s"
%s
npx wrangler pages deploy %s --project-name=%s %s`,
		tokenEnv, tokenEnv,
		tokenEnv,
		accountExport,
		shellutil.Quote(outputDir), shellutil.Quote(svc.Name), branchFlag,
	)
}
