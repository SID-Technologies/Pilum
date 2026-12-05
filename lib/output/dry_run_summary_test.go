package output

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// captureStdout runs fn with os.Stdout redirected. Not parallel: it swaps a
// process global.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	fn()

	require.NoError(t, w.Close())
	os.Stdout = old

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)

	return buf.String()
}

func TestPrintDryRunCompleteSaysWhatWouldRun(t *testing.T) {
	om := NewPipelineOutput()

	got := captureStdout(t, func() { om.PrintDryRunComplete(1, 2) })

	require.Contains(t, got, "Dry run: 1 service, 2 steps would run")
	require.NotContains(t, got, "completed successfully")
	require.NotContains(t, got, "Total time")
}

func TestPrintDryRunCompletePluralAndUnbuiltDeps(t *testing.T) {
	om := NewPipelineOutput()
	om.NoteUnbuiltDependency("api", "db")

	got := captureStdout(t, func() { om.PrintDryRunComplete(3, 1) })

	require.Contains(t, got, "Dry run: 3 services, 1 step would run")
	require.Contains(t, got, "api → db")
}
