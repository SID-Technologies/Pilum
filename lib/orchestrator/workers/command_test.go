package workers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sid-technologies/pilum/lib/orchestrator/workers"

	"github.com/stretchr/testify/require"
)

// attemptsCommand appends a line to a counter file on each run, prints msg
// to stderr and fails.
func attemptsCommand(counter, msg string) string {
	return "echo run >> '" + counter + "' && echo '" + msg + "' >&2 && exit 1"
}

func countRuns(t *testing.T, counter string) int {
	t.Helper()
	data, err := os.ReadFile(counter)
	require.NoError(t, err)
	return strings.Count(string(data), "run\n")
}

// An expired token or a missing permission fails the same way every time,
// so the step runs once however many retries it has.
func TestCommandWorkerDoesNotRetryAuthErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		msg    string
		reason string
	}{
		{"aws expired token", "An error occurred (ExpiredTokenException): The security token included in the request is expired", "not retrying: credentials expired or invalid"},
		{"aws access denied", "An error occurred (AccessDeniedException) when calling the UpdateFunctionCode operation", "not retrying: permission denied"},
		{"gcp unauthenticated", "ERROR: (gcloud.run.deploy) 401 UNAUTHENTICATED", "not retrying: credentials expired or invalid"},
		{"gcp permission denied", "ERROR: (gcloud.run.deploy) PERMISSION_DENIED: denied", "not retrying: permission denied"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			counter := filepath.Join(t.TempDir(), "runs")
			taskInfo := workers.NewTaskInfo(attemptsCommand(counter, tc.msg), "", "svc", "root", nil, nil, 10, false, 3)

			success, err := workers.CommandWorker(taskInfo)

			require.False(t, success)
			require.ErrorContains(t, err, "command failed for svc ("+tc.reason+")")
			require.ErrorContains(t, err, tc.msg)
			require.Equal(t, 1, countRuns(t, counter))
		})
	}
}

// With no retries to skip, the error doesn't claim any were skipped.
func TestCommandWorkerAuthErrorWithoutRetries(t *testing.T) {
	t.Parallel()

	counter := filepath.Join(t.TempDir(), "runs")
	taskInfo := workers.NewTaskInfo(attemptsCommand(counter, "AccessDenied"), "", "svc", "root", nil, nil, 10, false, 0)

	_, err := workers.CommandWorker(taskInfo)

	require.Error(t, err)
	require.NotContains(t, err.Error(), "not retrying")
	require.Equal(t, 1, countRuns(t, counter))
}

// Throttling can pass on a retry, so it is still retried.
func TestCommandWorkerRetriesThrottling(t *testing.T) {
	t.Parallel()

	counter := filepath.Join(t.TempDir(), "runs")
	msg := "An error occurred (ThrottlingException) when calling the UpdateFunctionCode operation: Rate exceeded"
	taskInfo := workers.NewTaskInfo(attemptsCommand(counter, msg), "", "svc", "root", nil, nil, 10, false, 1)

	_, err := workers.CommandWorker(taskInfo)

	require.Error(t, err)
	require.NotContains(t, err.Error(), "not retrying")
	require.Equal(t, 2, countRuns(t, counter))
}

func TestCommandWorkerStringCommand(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo hello",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerStringSliceCommand(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		[]string{"echo", "hello", "world"},
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerAnySliceCommand(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		[]any{"echo", "hello"},
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerEmptyStringSlice(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		[]string{},
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "empty command array")
}

func TestCommandWorkerEmptyAnySlice(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		[]any{},
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "empty command array")
}

func TestCommandWorkerInvalidCommandType(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		12345, // Invalid type
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid command type")
}

func TestCommandWorkerInvalidExecutionMode(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo hello",
		"",
		"test-service",
		"invalid_mode",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid execution mode")
}

// Regression: nil []string command (typed nil) should return an error, not silently fail.
// This was the root cause of the "execute job" step showing "failed:" with no message.
func TestCommandWorkerNilStringSlice(t *testing.T) {
	t.Parallel()

	var nilSlice []string // typed nil

	taskInfo := workers.NewTaskInfo(
		nilSlice,
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "empty command array")
}

// Regression: when a command fails and only writes to stdout (not stderr),
// the error message should include the stdout output.
func TestCommandWorkerFailingCommandCapturesStdout(t *testing.T) {
	t.Parallel()

	// Write error info to stdout (not stderr) then exit with failure
	taskInfo := workers.NewTaskInfo(
		"echo 'error details on stdout' && exit 1",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "error details on stdout")
}

func TestCommandWorkerServiceDirMode(t *testing.T) {
	t.Parallel()

	// Use a temp directory as the service directory
	tmpDir := t.TempDir()

	taskInfo := workers.NewTaskInfo(
		"pwd",
		tmpDir,
		"test-service",
		"service_dir",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerWithEnvVars(t *testing.T) {
	t.Parallel()

	envVars := map[string]string{
		"MY_TEST_VAR": "test_value",
	}

	taskInfo := workers.NewTaskInfo(
		"echo $MY_TEST_VAR",
		"",
		"test-service",
		"root",
		envVars,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerFailingCommand(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"exit 1",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0, // No retries
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "command failed for test-service")
}

func TestCommandWorkerFailingCommandCapturesStderr(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo 'something went wrong' >&2 && exit 1",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0, // No retries
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "something went wrong")
}

func TestCommandWorkerTimeout(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"sleep 10",
		"",
		"test-service",
		"root",
		nil,
		nil,
		1, // 1 second timeout
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "command timed out after 1s")
}

func TestCommandWorkerTimeoutWithChildren(t *testing.T) {
	t.Parallel()

	// The shell has a child (sleep) and a grandchild; the timeout still has to read as a timeout.
	taskInfo := workers.NewTaskInfo(
		"sh -c 'sleep 10' & sleep 10; wait",
		"",
		"test-service",
		"root",
		nil,
		nil,
		1,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
	require.Contains(t, err.Error(), "command timed out after 1s")
}

func TestCommandWorkerWithDebug(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo debug test",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		true, // Debug enabled
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerWritesFile(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.txt")

	taskInfo := workers.NewTaskInfo(
		"echo hello > "+testFile,
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)

	// Verify file was created
	_, err = os.Stat(testFile)
	require.NoError(t, err)
}

func TestCommandWorkerNonExistentCommand(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		[]string{"nonexistent_command_xyz_123"},
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.False(t, success)
	require.Error(t, err)
}

func TestCommandWorkerMultipleCommands(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo one && echo two && echo three",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerWithPipe(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo hello | cat",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}

func TestCommandWorkerLongOutput(t *testing.T) {
	t.Parallel()

	// Generate a command that produces a lot of output
	taskInfo := workers.NewTaskInfo(
		"seq 1 1000",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	success, err := workers.CommandWorker(taskInfo)

	require.True(t, success)
	require.NoError(t, err)
}
