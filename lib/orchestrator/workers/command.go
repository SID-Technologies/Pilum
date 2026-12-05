package workers

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/sid-technologies/pilum/lib/errclass"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/output"
)

// sensitiveEnvSuffixes contains key suffixes that indicate secrets.
// Values for matching keys are redacted in debug output.
var sensitiveEnvSuffixes = []string{
	"_TOKEN",
	"_SECRET",
	"_KEY",
	"_PASSWORD",
	"_CREDENTIAL",
	"_API_KEY",
}

// shouldRedact returns true if the env var key matches a sensitive pattern.
func shouldRedact(key string) bool {
	upper := strings.ToUpper(key)
	for _, suffix := range sensitiveEnvSuffixes {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

// redactEnvVars returns a copy of the env vars map with sensitive values replaced.
func redactEnvVars(envVars map[string]string) map[string]string {
	redacted := make(map[string]string, len(envVars))
	for k, v := range envVars {
		if shouldRedact(k) {
			redacted[k] = "[REDACTED]"
		} else {
			redacted[k] = v
		}
	}
	return redacted
}

// CommandWorker executes commands with configurable execution context.
func CommandWorker(taskInfo *TaskInfo) (bool, error) {
	if taskInfo.Debug {
		output.Debugf("Executing command for %s", taskInfo.ServiceName)
		output.Debugf("Command: %v", taskInfo.Command)
		output.Debugf("Working directory: %s", taskInfo.Cwd)
		output.Debugf("Execution mode: %s", taskInfo.ExecutionMode)
		output.Debugf("Timeout: %d", taskInfo.Timeout)
		output.Debugf("Environment variables: %v", redactEnvVars(taskInfo.EnvVars))
	}

	var lastError string
	var lastOutput string
	// notRetrying explains why retries were skipped, when they were.
	var notRetrying string

attempts:
	for attempt := 0; attempt <= taskInfo.Retries; attempt++ {
		var cmd *exec.Cmd
		var workingDir string

		// Determine working directory
		switch taskInfo.ExecutionMode {
		case "root":
			var err error
			workingDir, err = os.Getwd()
			if err != nil {
				return false, errors.Wrap(err, "error getting current working directory for %s", taskInfo.ServiceName)
			}
		case "service_dir":
			workingDir = taskInfo.Cwd
		default:
			return false, errors.New("invalid execution mode '%s' for %s", taskInfo.ExecutionMode, taskInfo.ServiceName)
		}

		// Prepare command
		switch v := taskInfo.Command.(type) {
		case string:
			cmd = exec.Command("sh", "-c", v)
		case []string:
			if len(v) < 1 {
				return false, errors.New("empty command array for %s", taskInfo.ServiceName)
			}
			cmd = exec.Command(v[0], v[1:]...) //nolint:gosec // Command comes from trusted recipe config
		case []any:
			// Handle YAML parsed arrays ([]interface{})
			if len(v) < 1 {
				return false, errors.New("empty command array for %s", taskInfo.ServiceName)
			}
			args := make([]string, len(v))
			for i, arg := range v {
				args[i] = fmt.Sprintf("%v", arg)
			}
			cmd = exec.Command(args[0], args[1:]...) //nolint:gosec // Command comes from trusted recipe config
		default:
			return false, errors.New("invalid command type for %s: %T", taskInfo.ServiceName, taskInfo.Command)
		}

		// Set working directory
		cmd.Dir = workingDir

		// Prepare environment variables
		cmd.Env = os.Environ()
		for key, value := range taskInfo.EnvVars {
			cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", key, os.ExpandEnv(value)))
		}

		// Set up output pipes
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return false, errors.Wrap(err, "error creating stdout pipe for %s", taskInfo.ServiceName)
		}

		stderr, err := cmd.StderrPipe()
		if err != nil {
			return false, errors.Wrap(err, "error creating stderr pipe for %s", taskInfo.ServiceName)
		}

		// Start command
		if err := cmd.Start(); err != nil {
			if attempt < taskInfo.Retries {
				retryDelay := ExponentialBackoffWithJitter(attempt, 1.0, 60.0)
				time.Sleep(time.Duration(retryDelay * float64(time.Second)))

				continue
			}

			return false, errors.Wrap(err, "error starting command for %s", taskInfo.ServiceName)
		}

		// Always capture stderr and stdout into buffers so we can report
		// meaningful errors when a command fails.
		// In verbose mode, also stream to the terminal via TeeReader.
		var stderrBuf, stdoutBuf bytes.Buffer
		var wg sync.WaitGroup

		wg.Add(1)
		go func() {
			defer wg.Done()
			if output.IsVerbose() {
				tee := io.TeeReader(stderr, &stderrBuf)
				streamOutput(tee, taskInfo.ServiceName, true)
			} else {
				_, _ = io.Copy(&stderrBuf, stderr)
			}
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			if output.IsVerbose() {
				tee := io.TeeReader(stdout, &stdoutBuf)
				streamOutput(tee, taskInfo.ServiceName, false)
			} else {
				_, _ = io.Copy(&stdoutBuf, stdout)
			}
		}()

		// Set up timeout context
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(taskInfo.Timeout)*time.Second)
		defer cancel() //nolint:revive // defer in loop is intentional for cleanup on each iteration

		// Monitor command execution
		done := make(chan error, 1)
		go func() {
			// Wait closes the pipes, so the readers must drain them first or
			// the end of the output is lost.
			wg.Wait()
			done <- cmd.Wait()
		}()

		// Wait for command to complete or timeout
		select {
		case <-ctx.Done():
			err := TerminateProcessTree(cmd.Process.Pid)
			if err != nil {
				return false, errors.Wrap(err, "command timed out after %ds and could not be stopped", taskInfo.Timeout)
			}

			return false, errors.New("command timed out after %ds", taskInfo.Timeout)
		case err := <-done:
			// Command completed
			if err == nil {
				return true, nil
			}

			// Capture output for error reporting
			lastError = strings.TrimSpace(stderrBuf.String())
			lastOutput = strings.TrimSpace(stdoutBuf.String())

			output.Debugf("Command failed for %s", taskInfo.ServiceName)
			output.Debugf("Error output: %s", lastError)

			// Expired credentials and missing permissions fail the same way
			// every time, and each retry repeats the refused call.
			class := errclass.NonRetryable(lastError + "\n" + lastOutput)
			if class != errclass.None {
				if attempt < taskInfo.Retries {
					notRetrying = notRetryingReason(class)
					output.Debugf("%s for %s", notRetrying, taskInfo.ServiceName)
				}
				break attempts
			}

			// Retry if not the last attempt
			if attempt < taskInfo.Retries {
				retryDelay := ExponentialBackoffWithJitter(attempt, 1.0, 60.0)
				output.Debugf("Retrying for %s in %.2f seconds...", taskInfo.ServiceName, retryDelay)
				time.Sleep(time.Duration(retryDelay * float64(time.Second)))
			}
		}
	}

	// All retries exhausted, or skipped — return the error with captured output
	failed := "command failed for " + taskInfo.ServiceName
	if notRetrying != "" {
		failed += " (" + notRetrying + ")"
	}

	if lastError != "" {
		return false, errors.New("%s:\n%s", failed, lastError)
	}

	if lastOutput != "" {
		return false, errors.New("%s:\n%s", failed, lastOutput)
	}

	return false, errors.New("%s", failed)
}

// notRetryingReason is the line a failed step's error carries when its
// retries were skipped because they couldn't succeed.
func notRetryingReason(class errclass.Class) string {
	if class == errclass.Permission {
		return "not retrying: permission denied"
	}
	return "not retrying: credentials expired or invalid"
}

// streamOutput reads from a pipe and prints lines with service name prefix.
func streamOutput(r io.Reader, serviceName string, isStderr bool) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if isStderr {
			output.VerboseStderr(serviceName, line)
		} else {
			output.VerboseStdout(serviceName, line)
		}
	}
}
