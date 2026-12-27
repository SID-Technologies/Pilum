package cloudflare

import (
	"github.com/sid-technologies/pilum/lib/configutil"
)

const (
	// DefaultTokenEnv is the default environment variable name for the Cloudflare API token.
	DefaultTokenEnv = "CLOUDFLARE_API_TOKEN" //nolint:gosec // env var name, not a credential
	// DefaultProductionBranch is the default branch for production deployments.
	DefaultProductionBranch = "main"
	// DefaultPackageManager is the default package manager.
	DefaultPackageManager = "npm"
	// DefaultOutputDir is the default build output directory.
	DefaultOutputDir = "dist"
)

// Config holds the `cloudflare:` block, for Pages and Workers.
type Config struct {
	AccountID        string // Cloudflare account ID (literal)
	AccountIDEnv     string // Env var name holding the account ID (alternative to AccountID; takes precedence)
	TokenEnv         string // Env var name for API token (default: CLOUDFLARE_API_TOKEN)
	ProductionBranch string // Branch for production deploys (default: main)
	Production       *bool  // Always (true) or never (false) deploy to production; nil lets the tag decide
	PackageManager   string // npm or pnpm (default: npm)
	OutputDir        string // Build output directory (default: dist)

	// Workers only. Unset, wrangler uses its own defaults.
	WranglerConfig string // Wrangler config file, relative to the service directory
	WranglerEnv    string // Environment in the wrangler config
}

// ParseConfig extracts Cloudflare configuration from the raw service config.
func ParseConfig(config map[string]any) Config {
	cfMap := configutil.MapFromAny(config["cloudflare"])
	buildMap := configutil.MapFromAny(config["build"])

	var production *bool
	if value, ok := cfMap["production"].(bool); ok {
		production = &value
	}

	return Config{
		AccountID:        configutil.GetString(cfMap, "account_id", ""),
		AccountIDEnv:     configutil.GetString(cfMap, "account_id_env", ""),
		TokenEnv:         configutil.GetString(cfMap, "token_env", DefaultTokenEnv),
		ProductionBranch: configutil.GetString(cfMap, "production_branch", DefaultProductionBranch),
		Production:       production,
		PackageManager:   configutil.GetString(cfMap, "package_manager", DefaultPackageManager),
		OutputDir:        configutil.GetString(buildMap, "output_dir", DefaultOutputDir),

		WranglerConfig: configutil.GetString(cfMap, "wrangler_config", ""),
		WranglerEnv:    configutil.GetString(cfMap, "wrangler_env", ""),
	}
}
