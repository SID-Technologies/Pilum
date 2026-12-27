package cloudflare_test

import (
	"os/exec"
	"testing"

	"github.com/sid-technologies/pilum/ingredients/cloudflare"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

func worker(cf map[string]any) serviceinfo.ServiceInfo {
	return serviceinfo.ServiceInfo{
		Name: "edge", Type: "cloudflare-workers", Provider: "cloudflare", Path: "apps/edge",
		Config: map[string]any{"cloudflare": cf},
	}
}

func TestGenerateWorkerDeployCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cf   map[string]any
		tag  string
		want string // the last line
	}{
		{"release", map[string]any{"account_id": "acc"}, "v1.4.0", "npx wrangler deploy --tag='v1.4.0'"},
		{"no tag", map[string]any{"account_id": "acc"}, "latest", "npx wrangler deploy"},
		{
			"wrangler settings",
			map[string]any{"account_id": "acc", "wrangler_env": "staging", "wrangler_config": "edge.toml"},
			"v1.4.0",
			"npx wrangler deploy --config='edge.toml' --env='staging' --tag='v1.4.0'",
		},
		{"quoted", map[string]any{"account_id": "acc"}, "$(id)", "npx wrangler deploy --tag='$(id)'"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, `if [ -z "$CLOUDFLARE_API_TOKEN" ]; then
  echo "Error: CLOUDFLARE_API_TOKEN environment variable is not set"
  exit 1
fi
export CLOUDFLARE_API_TOKEN="$CLOUDFLARE_API_TOKEN"
export CLOUDFLARE_ACCOUNT_ID='acc'
`+tt.want, cloudflare.GenerateWorkerDeployCommand(worker(tt.cf), tt.tag))
		})
	}
}

// Commands outside a recipe step run from the project root, so they move to
// the service directory, and use the configured token and account.
func TestWorkerQueryCommands(t *testing.T) {
	t.Parallel()

	svc := worker(map[string]any{"account_id_env": "CF_ACCOUNT", "token_env": "EDGE_TOKEN", "wrangler_env": "staging"})

	for name, tt := range map[string]struct {
		cmd  []string
		want []string
	}{
		"status": {cloudflare.GenerateWorkerStatusCommand(svc), []string{
			"npx wrangler deployments status --json --env='staging' &&", "npx wrangler versions list --json --env='staging'",
		}},
		"deployments": {cloudflare.GenerateWorkerDeploymentsCommand(svc), []string{
			"npx wrangler deployments list --json --env='staging' &&", "npx wrangler versions list --json --env='staging'",
		}},
		"rollback": {cloudflare.GenerateWorkerRollbackCommand(svc, "1234"), []string{
			"npx wrangler rollback '1234' --yes --message='pilum rollback' --env='staging'",
		}},
		"tail": {cloudflare.GenerateWorkerTailCommand(svc), []string{
			"exec npx wrangler tail --format=pretty --env='staging'",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, []string{"/bin/sh", "-c"}, tt.cmd[:2])
			script := tt.cmd[2]
			require.Contains(t, script, "cd './apps/edge' || exit 1\n")
			require.Contains(t, script, `export CLOUDFLARE_API_TOKEN="$EDGE_TOKEN"`)
			require.Contains(t, script, `export CLOUDFLARE_ACCOUNT_ID="$CF_ACCOUNT"`)
			for _, line := range tt.want {
				require.Contains(t, script, line)
			}
			//nolint:gosec // syntax check only (-n)
			require.NoError(t, exec.Command("/bin/sh", "-n", "-c", script).Run())
		})
	}
}
