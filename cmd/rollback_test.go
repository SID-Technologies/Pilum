package cmd

import (
	"strings"
	"testing"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/rollback"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/stretchr/testify/require"
)

// Each region's Cloud Run answers, keyed by region: the serving revision,
// and the revisions it lists (oldest first).
type fakeRegion struct {
	serving   string
	revisions []string
	broken    bool // every query fails
}

func (f fakeRegion) describe() string {
	return `{"status": {"traffic": [{"revisionName": "` + f.serving + `", "percent": 100}]}}`
}

func (f fakeRegion) list() string {
	items := make([]string, len(f.revisions))
	for i, name := range f.revisions {
		items[i] = `{"metadata": {"name": "` + name + `", "creationTimestamp": "2026-09-0` + string(rune('1'+i)) + `T10:00:00Z"},` +
			` "spec": {"containers": [{"image": "img:` + name + `"}]},` +
			` "status": {"conditions": [{"type": "Ready", "status": "True"}]}}`
	}
	return "[" + strings.Join(items, ",") + "]"
}

func fakeRunners(regions map[string]fakeRegion) func(serviceinfo.ServiceInfo) rollback.Runner {
	return func(svc serviceinfo.ServiceInfo) rollback.Runner {
		return func(cmd []string) (string, error) {
			region := regions[svc.Region]
			joined := strings.Join(cmd, " ")
			switch {
			case region.broken:
				return "", errors.New("PERMISSION_DENIED in %s", svc.Region)
			case strings.Contains(joined, "services describe"):
				return region.describe(), nil
			case strings.Contains(joined, "revisions list"):
				return region.list(), nil
			default:
				return "", errors.New("unexpected command: %s", joined)
			}
		}
	}
}

func multiRegionWeb(regions ...string) []serviceinfo.ServiceInfo {
	return serviceinfo.ExpandMultiRegion(serviceinfo.ServiceInfo{
		Name: "web", Provider: "gcp", Type: "gcp-cloud-run-from-image", Project: "p", Regions: regions,
	})
}

// The deploy moved us-central1 to v2 and failed in europe-west1, which still
// serves its first revision. us-central1 is rolled back, europe-west1 is
// skipped, and that is not a failure.
func TestPlanRollbacksSkipsRegionWithNothingToDo(t *testing.T) {
	t.Parallel()

	services := multiRegionWeb("us-central1", "europe-west1")
	plans := planRollbacks(services, "", fakeRunners(map[string]fakeRegion{
		"us-central1":  {serving: "web-00002-bbb", revisions: []string{"web-00001-aaa", "web-00002-bbb"}},
		"europe-west1": {serving: "web-00001-xxx", revisions: []string{"web-00001-xxx", "web-00002-yyy"}},
	}))

	require.Len(t, plans.run, 1)
	require.Equal(t, "web (us-central1)", plans.run[0].Service)
	require.Equal(t, "web-00001-aaa", plans.run[0].To)

	require.Len(t, plans.skipped, 1)
	skip := plans.skipped[0]
	require.Equal(t, "web (europe-west1)", skip.Service)
	require.Equal(t, "europe-west1", skip.Region)
	require.Equal(t, statusSkipped, skip.Status)
	require.True(t, skip.Success)
	require.Equal(t, "web (europe-west1): no earlier healthy revision than web-00001-xxx to roll back to", skip.Reason)

	require.Empty(t, plans.failed)
	require.NoError(t, rollbackFailure(plans.skipped))
}

// A region whose query fails is a failure, not a skip, but it doesn't stop
// the other regions from being planned.
func TestPlanRollbacksFailureDoesNotBlockOtherRegions(t *testing.T) {
	t.Parallel()

	services := multiRegionWeb("us-central1", "europe-west1", "asia-east1")
	plans := planRollbacks(services, "", fakeRunners(map[string]fakeRegion{
		"us-central1":  {serving: "web-00002-bbb", revisions: []string{"web-00001-aaa", "web-00002-bbb"}},
		"europe-west1": {broken: true},
		"asia-east1":   {serving: "web-00001-ccc", revisions: []string{"web-00001-ccc"}},
	}))

	require.Len(t, plans.run, 1)
	require.Equal(t, "web (us-central1)", plans.run[0].Service)
	require.Len(t, plans.skipped, 1)
	require.Equal(t, "web (asia-east1)", plans.skipped[0].Service)

	require.Len(t, plans.failed, 1)
	failed := plans.failed[0]
	require.Equal(t, "web (europe-west1)", failed.Service)
	require.Equal(t, statusFailed, failed.Status)
	require.False(t, failed.Success)
	require.Contains(t, failed.Error, "PERMISSION_DENIED in europe-west1")
	require.True(t, strings.HasPrefix(failed.Error, "web (europe-west1)"), failed.Error)

	err := rollbackFailure(plans.failed)
	require.ErrorContains(t, err, "rollback failed for: web (europe-west1)")
	// The cause is in the error, printed once, with the name once.
	require.ErrorContains(t, err, "\n  web (europe-west1)")
	require.ErrorContains(t, err, "PERMISSION_DENIED in europe-west1")
	require.NotContains(t, err.Error(), "web (europe-west1): web (europe-west1)")
	require.Equal(t, exitcodes.Deploy, exitcodes.CodeFrom(err))
}

// --to with --region: one region of a multi-region service, by revision name.
func TestPlanRollbacksToInOneRegion(t *testing.T) {
	t.Parallel()

	services := servicesInRegion(multiRegionWeb("us-central1", "europe-west1"), "europe-west1")
	require.Len(t, services, 1)

	regions := map[string]fakeRegion{
		"europe-west1": {serving: "web-00003-zzz", revisions: []string{"web-00001-xxx", "web-00002-yyy", "web-00003-zzz"}},
	}
	plans := planRollbacks(services, "web-00001-xxx", fakeRunners(regions))
	require.Len(t, plans.run, 1)
	require.Equal(t, "web-00001-xxx", plans.run[0].To)

	// Already on the target: skipped.
	plans = planRollbacks(services, "web-00003-zzz", fakeRunners(regions))
	require.Empty(t, plans.run)
	require.Len(t, plans.skipped, 1)
	require.Contains(t, plans.skipped[0].Reason, "revision web-00003-zzz is already serving")

	// No such revision in this region: a failure.
	plans = planRollbacks(services, "web-00009-nop", fakeRunners(regions))
	require.Empty(t, plans.run)
	require.Len(t, plans.failed, 1)
	require.Contains(t, plans.failed[0].Error, "revision web-00009-nop not found")
}

func TestServicesInRegion(t *testing.T) {
	t.Parallel()

	services := multiRegionWeb("us-central1", "europe-west1")
	require.Len(t, servicesInRegion(services, "us-central1"), 1)
	require.Equal(t, "us-central1", servicesInRegion(services, "us-central1")[0].Region)
	require.Empty(t, servicesInRegion(services, "asia-east1"))
}

func TestRollbackFailureCountsOnlyFailures(t *testing.T) {
	t.Parallel()

	results := []rollbackResult{
		{Plan: rollback.Plan{Service: "a"}, Status: statusRolledBack, Success: true},
		{Plan: rollback.Plan{Service: "b"}, Status: statusSkipped, Success: true},
	}
	require.NoError(t, rollbackFailure(results))

	results = append(results,
		rollbackResult{Plan: rollback.Plan{Service: "c"}, Status: statusFailed},
		rollbackResult{Plan: rollback.Plan{Service: "d"}, Status: statusFailed},
	)
	require.ErrorContains(t, rollbackFailure(results), "rollback failed for: c, d")
}
