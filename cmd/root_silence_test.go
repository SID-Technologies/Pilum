package cmd

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

// Execute prints a command's error once; Cobra must not print it again or
// follow it with a usage screen.
func TestRootPrintsNoUsageOnError(t *testing.T) {
	require.True(t, rootCmd.SilenceErrors)
	require.True(t, rootCmd.SilenceUsage)

	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs([]string{"list", "--no-such-flag"})
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
	})

	err := rootCmd.Execute()
	require.ErrorContains(t, err, "unknown flag: --no-such-flag")
	require.ErrorContains(t, err, "run 'pilum list --help' for usage")
	require.NotContains(t, out.String(), "Usage:")
	require.NotContains(t, out.String(), "Error:")
}
