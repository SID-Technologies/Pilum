package workers_test

import (
	"testing"

	"github.com/sid-technologies/pilum/lib/orchestrator/workers"

	"github.com/stretchr/testify/require"
)

func TestCaptureWorkerStringCommand(t *testing.T) {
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

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Equal(t, "hello\n", out)
}

func TestCaptureWorkerStringSliceCommand(t *testing.T) {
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

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Equal(t, "hello world\n", out)
}

func TestCaptureWorkerAnySliceCommand(t *testing.T) {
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

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Equal(t, "hello\n", out)
}

func TestCaptureWorkerEmptyStringSlice(t *testing.T) {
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

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
}

func TestCaptureWorkerInvalidCommandType(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		12345,
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
}

func TestCaptureWorkerFailingCommand(t *testing.T) {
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
		0,
	)

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
}

func TestCaptureWorkerTimeout(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"sleep 10",
		"",
		"test-service",
		"root",
		nil,
		nil,
		1,
		false,
		0,
	)

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
	require.Contains(t, err.Error(), "command timed out after 1s")
}

func TestCaptureWorkerMultilineOutput(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo line1 && echo line2 && echo line3",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Equal(t, "line1\nline2\nline3\n", out)
}

func TestCaptureWorkerWithEnvVars(t *testing.T) {
	t.Parallel()

	envVars := map[string]string{
		"MY_TEST_VAR": "captured_value",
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

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Equal(t, "captured_value\n", out)
}

func TestCaptureWorkerServiceDirMode(t *testing.T) {
	t.Parallel()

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

	out, err := workers.CaptureWorker(taskInfo)

	require.NoError(t, err)
	require.Contains(t, out, tmpDir)
}

func TestCaptureWorkerInvalidExecutionMode(t *testing.T) {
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

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
}

// Regression: when a command fails and only writes to stdout (not stderr),
// the error message should include the stdout output as a fallback.
func TestCaptureWorkerFailingCommandCapturesStdout(t *testing.T) {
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

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
	require.Contains(t, err.Error(), "error details on stdout")
}

// Regression: when stderr has content, it should be preferred over stdout.
func TestCaptureWorkerFailingCommandPrefersStderr(t *testing.T) {
	t.Parallel()

	taskInfo := workers.NewTaskInfo(
		"echo 'stdout info' && echo 'stderr info' >&2 && exit 1",
		"",
		"test-service",
		"root",
		nil,
		nil,
		10,
		false,
		0,
	)

	_, err := workers.CaptureWorker(taskInfo)

	require.Error(t, err)
	require.Contains(t, err.Error(), "stderr info")
}

// A transient failure is retried; any other is reported after one attempt.
func TestCaptureWorkerRetriesOnlyTransientErrors(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		message  string
		attempts string
	}{
		"transient": {"fetch failed", "2\n"},
		"permanent": {"This Worker does not exist", "1\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Fails the first time it runs, then succeeds.
			dir := t.TempDir()
			script := `echo x >> attempts; [ $(wc -l < attempts) -gt 1 ] && echo ok && exit; echo "` + tt.message + `" >&2; exit 1`
			out, err := workers.CaptureWorker(workers.NewTaskInfo(script, dir, "edge", "service_dir", nil, nil, 10, false, 3))

			if tt.attempts == "1\n" {
				require.ErrorContains(t, err, tt.message)
			} else {
				require.NoError(t, err)
				require.Equal(t, "ok\n", out)
			}
			count, err := workers.CaptureWorker(workers.NewTaskInfo("grep -c x attempts", dir, "edge", "service_dir", nil, nil, 10, false, 0))
			require.NoError(t, err)
			require.Equal(t, tt.attempts, count)
		})
	}
}
