package homebrew

import (
	"fmt"
	"strings"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/shellutil"
)

// GenerateTapPushCommand creates a command to clone the tap repo, copy the formula, and push.
// It expects the formula to already exist at the formulaPath.
// Uses the tap_url and token_env from the service's homebrew config.
func GenerateTapPushCommand(svc serviceinfo.ServiceInfo, tag string, formulaPath string) string {
	cfg := ParseConfig(svc.Config)

	name := svc.Name
	tapURL := cfg.TapURL
	tokenEnvVar := cfg.TokenEnv

	// Parse tap URL to construct authenticated clone URL
	// e.g., "https://github.com/org/tap" -> insert token before host
	cloneURL := buildAuthenticatedURL(tapURL, tokenEnvVar)

	// The script:
	// 1. Validates token is set
	// 2. Creates a temp directory for the tap clone
	// 3. Clones the tap repo using token for auth
	// 4. Copies the formula file
	// 5. Commits and pushes, unless the tap already has this formula
	// set -e makes any of them failing, such as a clone with an expired token,
	// fail the step.
	quotedFormulaPath := shellutil.Quote(formulaPath)
	quotedName := shellutil.Quote(name)
	quotedTag := shellutil.Quote(tag)

	script := fmt.Sprintf(`
if [ -z "$%s" ]; then
  echo "Error: %s environment variable is not set"
  exit 1
fi

set -e
TAP_DIR=$(mktemp -d)
trap 'rm -rf "$TAP_DIR"' EXIT
echo "Cloning tap repository..."
git clone "%s" "$TAP_DIR" --depth 1
mkdir -p "$TAP_DIR/Formula"
cp %s "$TAP_DIR/Formula/%s.rb"
cd "$TAP_DIR"
git config user.name "pilum[bot]"
git config user.email "pilum[bot]@noreply.local"
git add Formula/%s.rb
if git diff --cached --quiet; then
  echo "The tap already has this formula"
  exit 0
fi
git commit -m "Update %s to %s"
git push
echo "Successfully pushed formula to tap"
`,
		tokenEnvVar, tokenEnvVar,
		cloneURL,
		quotedFormulaPath, name,
		name,
		quotedName, quotedTag,
	)

	return script
}

// buildAuthenticatedURL inserts the token env var into the URL for git clone.
// e.g., "https://github.com/org/tap" -> "https://$TOKEN@github.com/org/tap"
// The URL is sanitized for use inside double-quoted shell strings.
func buildAuthenticatedURL(rawURL string, tokenEnvVar string) string {
	safeURL := shellutil.SanitizeHeredocValue(rawURL)
	if strings.HasPrefix(safeURL, "https://") {
		return strings.Replace(safeURL, "https://", fmt.Sprintf("https://$%s@", tokenEnvVar), 1)
	}
	return safeURL
}
