package workerversions_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sid-technologies/pilum/lib/workerversions"

	"github.com/stretchr/testify/require"
)

const (
	id1 = "11111111-0000-4000-8000-000000000000"
	id2 = "22222222-0000-4000-8000-000000000000"
	id3 = "33333333-0000-4000-8000-000000000000"
	id4 = "44444444-0000-4000-8000-000000000000"
)

func version(id string, hour int, tag string) string {
	annotations := "{}"
	if tag != "" {
		annotations = fmt.Sprintf(`{"workers/tag": %q}`, tag)
	}
	return fmt.Sprintf(`{"id": %q, "metadata": {"created_on": "2026-12-01T%02d:00:00.5Z"}, "annotations": %s}`, id, hour, annotations)
}

func deployment(hour int, shares ...string) string {
	return fmt.Sprintf(`{"created_on": "2026-12-01T%02d:00:01.000000Z", "versions": [%s]}`, hour, strings.Join(shares, ","))
}

func share(id string, percentage int) string {
	return fmt.Sprintf(`{"version_id": %q, "percentage": %d}`, id, percentage)
}

// list is wrangler's output: oldest first, two documents.
func list(deployments, versions []string) string {
	return "[" + strings.Join(deployments, ",") + "]\n[" + strings.Join(versions, ",") + "]\n"
}

func TestLiveAndPrevious(t *testing.T) {
	t.Parallel()

	versions := []string{version(id1, 1, "v1"), version(id2, 2, "v2"), version(id3, 3, "v3"), version(id4, 4, "v4")}

	tests := []struct {
		name        string
		deployments []string
		versions    []string
		live        string
		previous    string // "" when there is none
	}{
		{"one version back", []string{deployment(1, share(id1, 100)), deployment(2, share(id2, 100))}, versions, id2, id1},
		{
			// v3 was uploaded, not deployed.
			"skips a version never deployed",
			[]string{deployment(1, share(id1, 100)), deployment(2, share(id2, 100)), deployment(4, share(id4, 100))},
			versions, id4, id2,
		},
		{
			// Rolled back from v2 to v1: the next step back is not v2.
			"after a rollback, keeps stepping back",
			[]string{deployment(1, share(id1, 100)), deployment(2, share(id2, 100)), deployment(5, share(id1, 100))},
			versions, id1, "",
		},
		{
			"gradual rollout: undoes the newer version",
			[]string{deployment(1, share(id1, 100)), deployment(2, share(id1, 90), share(id2, 10))},
			versions, id2, id1,
		},
		{"first deploy", []string{deployment(1, share(id1, 100))}, versions[:1], id1, ""},
		{
			"live version older than wrangler lists",
			[]string{deployment(2, share(id2, 100)), deployment(5, share(id1, 100))},
			versions[1:], id1, "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deployments, parsed, err := workerversions.ParseDeployments(list(tt.deployments, tt.versions))
			require.NoError(t, err)
			live, err := workerversions.Live(deployments, parsed)
			require.NoError(t, err)
			require.Equal(t, tt.live, live.ID)

			previous, found := workerversions.Previous(deployments, parsed, live)
			require.Equal(t, tt.previous != "", found)
			require.Equal(t, tt.previous, previous.ID)
		})
	}
}

func TestFind(t *testing.T) {
	t.Parallel()

	// v1 was deployed twice.
	_, versions, err := workerversions.ParseDeployments(list(nil,
		[]string{version(id1, 1, "v1"), version(id2, 2, "v1"), version(id3, 3, "")}))
	require.NoError(t, err)

	const unlisted = "99999999-0000-4000-8000-000000000000"
	for to, want := range map[string]string{
		"v1": id2, id1: id1, "33333333": id3, unlisted: unlisted,
		"v2": "", "3333": "",
	} {
		got, found := workerversions.Find(versions, to)
		require.Equal(t, want != "", found, to)
		require.Equal(t, want, got.ID, to)
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()

	_, _, err := workerversions.ParseDeployments("")
	require.ErrorContains(t, err, "less than expected")
	_, _, err = workerversions.ParseStatus(`{"versions": []}`)
	require.ErrorContains(t, err, "less than expected")
	_, _, err = workerversions.ParseStatus("not json")
	require.ErrorContains(t, err, "reading wrangler's JSON output")

	_, err = workerversions.Live(nil, nil)
	require.ErrorContains(t, err, "no deployment")
}

func TestLabel(t *testing.T) {
	t.Parallel()

	_, versions, err := workerversions.ParseDeployments(list(nil, []string{version(id1, 1, "v1"), version(id2, 2, "")}))
	require.NoError(t, err)
	require.Equal(t, "11111111 (v1)", workerversions.Label(versions, id1))
	require.Equal(t, "22222222", workerversions.Label(versions, id2))
	require.Equal(t, "short", workerversions.Label(versions, "short"))
}
