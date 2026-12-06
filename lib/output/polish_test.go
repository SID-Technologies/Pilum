package output

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The dry-run summary goes through the color-aware printers like the rest.
func TestDryRunSummaryHonorsNoColor(t *testing.T) {
	setColorMode(t, ColorNever)
	out := captureStdoutStderr(t, func() { NewPipelineOutput().PrintDryRunComplete(2, 3) })
	require.Contains(t, out, "Dry run: 2 services, 3 steps would run")
	require.NotContains(t, out, "\x1b")
}

// A skip line names why: the dependency failed, or was itself skipped.
func TestSkippedDependencySaysWhy(t *testing.T) {
	setColorMode(t, ColorNever)
	om := NewPipelineOutput()
	out := captureStdoutStderr(t, func() {
		om.PrintSkippedDependency("api", "db", "failed")
		om.PrintSkippedDependency("worker", "api", "was skipped")
	})
	require.Contains(t, out, "(dependency db failed)")
	require.Contains(t, out, "(dependency api was skipped)")
}

// Quiet mode keeps failures and drops info lines and successful progress.
func TestQuietModeDropsInfoAndSuccessLines(t *testing.T) {
	setColorMode(t, ColorNever)
	setMode(t, ModeQuiet)
	out := captureStdoutStderr(t, func() {
		Info("Using 4 workers")
		sm := newSpinnerManager(false)
		sm.AddSpinner("api", "deploy", 10)
		sm.AddSpinner("db", "deploy", 10)
		sm.Start()
		sm.Complete("api", true, time.Second, nil)
		sm.Complete("db", false, time.Second, errors.New("boom"))
		sm.Stop()
		sm.RenderFinal()
	})
	require.NotContains(t, out, "Using 4 workers")
	require.NotContains(t, out, "api")
	require.Contains(t, out, "db")
	require.Contains(t, out, "boom")
	require.Equal(t, 1, strings.Count(out, "\n"), out)
}

// In static output a multi-line error stays indented under its service.
func TestStaticFailureIndentsContinuationLines(t *testing.T) {
	s := &serviceSpinner{name: "api", done: true, err: errors.New("deploy failed\ncause: quota exceeded\n")}
	line := staticLine(s)
	require.Contains(t, line, "deploy failed\n    cause: quota exceeded")
	require.Equal(t, 1, strings.Count(line, "\n    "), line)
}
