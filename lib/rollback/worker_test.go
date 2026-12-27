package rollback

import (
	"errors"
	"testing"

	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

// Trimmed from `wrangler deployments list --json` and `versions list --json`.
const workerHistory = `[
  {"created_on": "2026-12-01T10:00:00.000000Z", "versions": [{"version_id": "11111111-0000-4000-8000-000000000000", "percentage": 100}]},
  {"created_on": "2026-12-02T10:00:00.000000Z", "versions": [{"version_id": "22222222-0000-4000-8000-000000000000", "percentage": 100}]}
]
[
  {"id": "11111111-0000-4000-8000-000000000000", "metadata": {"created_on": "2026-12-01T10:00:00.000000Z"}, "annotations": {"workers/tag": "v1.0.0"}},
  {"id": "22222222-0000-4000-8000-000000000000", "metadata": {"created_on": "2026-12-02T10:00:00.000000Z"}, "annotations": {"workers/tag": "v1.1.0"}}
]`

func workerService() serviceinfo.ServiceInfo {
	return *serviceinfo.NewServiceInfo(map[string]any{
		"name": "edge", "type": "cloudflare-workers", "cloudflare": map[string]any{"account_id": "acc"},
	}, "edge")
}

func TestPlanWorker(t *testing.T) {
	t.Parallel()

	run := fakeRunner(map[string]string{"wrangler deployments list": workerHistory})

	plan, err := NewPlan(workerService(), "", run)
	require.NoError(t, err)
	require.Equal(t, KindWorker, plan.Kind)
	require.Equal(t, "22222222 (v1.1.0)", plan.From)
	require.Equal(t, "11111111 (v1.0.0)", plan.To)
	require.Contains(t, plan.Command[2], "npx wrangler rollback '11111111-0000-4000-8000-000000000000' --yes")
	require.Empty(t, plan.Wait)

	plan, err = NewPlan(workerService(), "v1.0.0", run)
	require.NoError(t, err)
	require.Equal(t, "11111111 (v1.0.0)", plan.To)

	_, err = NewPlan(workerService(), "v1.1.0", run)
	require.True(t, errors.Is(err, ErrNothingToDo))
	require.ErrorContains(t, err, "already live")

	_, err = NewPlan(workerService(), "v9", run)
	require.False(t, errors.Is(err, ErrNothingToDo))
	require.ErrorContains(t, err, `no recent version has the tag or ID "v9"`)
}
