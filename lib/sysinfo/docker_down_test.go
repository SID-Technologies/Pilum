package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// With the daemon down, docker info still prints "0 0" on stdout. Only the
// stderr reason belongs in the error.
func TestCheckDockerReportsOnlyStderr(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\necho '0 0'\necho 'failed to connect to the docker API at unix:///var/run/docker.sock' >&2\nexit 1\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700)) //nolint:gosec // test stub must be executable
	t.Setenv("PATH", dir)

	_, err := CheckDocker(5 * time.Second)
	require.EqualError(t, err,
		"docker daemon is not running — start Docker and retry (failed to connect to the docker API at unix:///var/run/docker.sock)")
}
