package cmd

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/orchestrator/workers"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/query"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// queryRetries is how often status and logs retry a read-only query that
// fails, e.g. on a network blip. Reads are safe to repeat.
const queryRetries = 3

func LogsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "logs <service>",
		Aliases: []string{"log"},
		Short:   "Show logs for a deployed service",
		Long:    "Read logs for a deployed cloud service. Use --follow to stream logs in real-time.",
		Args:    cobra.ExactArgs(1),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			for _, flag := range []string{"lines", "follow", "timeout", "debug", "env"} {
				if f := cmd.Flags().Lookup(flag); f != nil {
					if err := viper.BindPFlag(flag, f); err != nil {
						return errors.Wrap(err, "error binding %s flag", flag)
					}
				}
			}
			return nil
		},
		RunE: withJSON(func(_ *cobra.Command, args []string) (any, error) {
			return runLogs(args[0])
		}),
	}

	cmd.Flags().IntP("lines", "n", 50, "Number of log lines to show")
	cmd.Flags().BoolP("follow", "f", false, "Stream logs in real-time")
	cmd.Flags().IntP("timeout", "T", 30, "Query timeout in seconds")
	cmd.Flags().BoolP("debug", "d", false, "Enable debug mode")
	cmd.Flags().StringP("env", "e", "", "Environment to apply (merges overrides from environments block)")

	return cmd
}

func runLogs(serviceName string) (any, error) {
	lines := viper.GetInt("lines")
	follow := viper.GetBool("follow")
	timeout := viper.GetInt("timeout")
	debug := viper.GetBool("debug")
	env := viper.GetString("env")

	filterOpts := serviceinfo.FilterOptions{
		Names:       []string{serviceName},
		NoGitIgnore: NoGitIgnore(),
		Env:         env,
	}

	services, err := serviceinfo.FindAndFilterServicesWithOptions(".", filterOpts)
	if err != nil {
		return nil, exitcodes.WithCode(exitcodes.NoServices, errors.Wrap(err, "error finding services"))
	}

	if len(services) == 0 {
		return nil, exitcodes.WithCode(exitcodes.NoServices,
			errors.New("service '%s' not found", serviceName))
	}

	svc := services[0]

	if !query.IsCloudProvider(svc.Provider) {
		return nil, exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("logs not available for provider '%s'", svc.Provider))
	}

	// Cloud Run follows by polling Cloud Logging, from a normal snapshot.
	polling := follow && query.FollowsByPolling(svc)

	logsCmd, err := query.GenerateLogsCommand(svc, lines, follow && !polling)
	if err != nil {
		return nil, err
	}

	if debug {
		output.Debugf("Logs command: %v", logsCmd)
	}

	// Follow mode: pipe directly to terminal
	if follow && !polling {
		return nil, runFollowMode(logsCmd)
	}

	// Snapshot mode: capture and display
	taskInfo := workers.NewTaskInfo(
		logsCmd,
		"",
		svc.DisplayName(),
		"root",
		nil,
		nil,
		timeout,
		debug,
		queryRetries,
	)

	logOutput, captureErr := workers.CaptureWorker(taskInfo)
	if captureErr != nil {
		return nil, captureErr
	}

	if polling {
		return nil, followCloudLogging(svc, logOutput, timeout, debug)
	}

	logOutput = query.RenderLogs(svc, logOutput)
	logOutput = query.LimitLogLines(svc, logOutput, lines)
	fmt.Print(logOutput)

	// Return structured data for JSON mode
	type jsonLogs struct {
		Service string `json:"service"`
		Output  string `json:"output"`
	}
	return jsonLogs{Service: svc.DisplayName(), Output: logOutput}, nil
}

// followCloudLogging prints the snapshot, then new entries every few
// seconds until interrupted (Ctrl-C ends it cleanly).
func followCloudLogging(svc serviceinfo.ServiceInfo, snapshot string, timeout int, debug bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	follower := &query.Follower{
		Service: svc,
		Run: func(c []string) (string, error) {
			if debug {
				output.Debugf("Logs command: %v", c)
			}
			// No retries here: the next poll is the retry.
			return workers.CaptureWorker(workers.NewTaskInfo(c, "", svc.DisplayName(), "root", nil, nil, timeout, debug, 0))
		},
		Print: func(line string) { fmt.Println(line) },
		Warn:  func(msg string) { output.Warning("%s", msg) },
		Sleep: func(ctx context.Context, d time.Duration) {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
			case <-t.C:
			}
		},
		Now: time.Now,
	}
	return follower.Follow(ctx, snapshot)
}

func runFollowMode(args []string) error {
	if len(args) < 1 {
		return errors.New("empty command")
	}

	cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // Command comes from trusted dispatch
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	return cmd.Run() //nolint:wrapcheck // Pass through exit code directly
}

//nolint:gochecknoinits // Standard Cobra pattern for initializing commands
func init() {
	rootCmd.AddCommand(LogsCmd())
}
