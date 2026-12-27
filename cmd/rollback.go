package cmd

import (
	"bufio"
	stderrors "errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/history"
	"github.com/sid-technologies/pilum/lib/orchestrator/workers"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/path"
	"github.com/sid-technologies/pilum/lib/rollback"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/telemetry"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// Outcomes of one service instance's rollback, in rollbackResult.Status.
const (
	statusPlanned    = "planned"     // dry run: would roll back
	statusRolledBack = "rolled_back" // rolled back
	statusSkipped    = "skipped"     // nothing to roll back (no earlier version, or already on the target)
	statusFailed     = "failed"      // planning, the rollback command or its wait failed
)

// rollbackResult is one service instance's outcome, for JSON output and history.
type rollbackResult struct {
	rollback.Plan
	Status   string `json:"status"`
	Success  bool   `json:"success"`
	Duration string `json:"duration,omitempty"`
	Error    string `json:"error,omitempty"`
	Reason   string `json:"reason,omitempty"` // why it was skipped
}

// rollbackPlans is every instance's plan, split by what happens next.
type rollbackPlans struct {
	run     []rollback.Plan
	skipped []rollbackResult
	failed  []rollbackResult
}

func RollbackCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rollback <services...>",
		Short: "Roll services back to their previous version",
		Long: `Roll one or more deployed services back to the version before the one
currently deployed. Run it again to step back further.

Cloud Run services: moves 100% of traffic to the previous healthy revision.
No rebuild, and that revision's full config (env, CPU, secrets) comes back
with it. The next 'pilum deploy' sends traffic to the new revision again.

Cloud Run jobs: points the job at the image of its previous execution,
keeping the job's current config.

Managed instance groups (gcp-mig-container): rolls the group onto the
previous instance template (no surge beyond mig.max_surge, nothing taken
down early) and waits until it is stable. --to takes a template name or tag.

ECS services (aws-ecs): points the service at the previous task definition
revision, skipping revisions whose rollout failed, and waits for the
rollout. That revision's whole config comes back with it. --to takes a
revision number (41), family:revision, an ARN, or an image tag.

Lambda functions (aws-lambda, aws-lambda-image): moves the alias (live by
default) back to the previous published version. Instant, nothing rebuilt.
Callers of the bare function name ($LATEST) are not affected. --to takes a
version number or the tag it was deployed with.

Cloudflare Workers (cloudflare-workers): sends all traffic to the previous
deployed version. Instant, nothing rebuilt. Data in KV, R2, D1 and Durable
Objects stays as it is. --to takes a version ID or the tag it was deployed
with.

Multi-region services roll back each region on its own. A region with
nothing to roll back (no earlier version, or already on the target) is
skipped and reported, and the other regions still roll back. A region that
fails makes the command exit non-zero, after the others have run. Revision
names are per region, so --to with a multi-region service needs --region.

The previous version is read from the cloud provider, so this works from any
machine, including CI. Asks for confirmation unless --yes is passed.`,
		Example: `  pilum rollback api                      # Previous revision
  pilum rollback api --to api-00041-xyz   # Specific revision
  pilum rollback nightly-job --to v1.4.2  # Job: image tag
  pilum rollback ecs-api --to 41          # ECS: task definition revision
  pilum rollback web --region europe-west1 --to web-00041-xyz  # One region
  pilum rollback api worker --dry-run     # Show the plan only
  pilum rollback api --yes                # No prompt (required in CI)`,
		Args: cobra.MinimumNArgs(1),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			for _, flag := range []string{"to", "region", "yes", "dry-run", "force", "timeout", "debug", "env"} {
				if f := cmd.Flags().Lookup(flag); f != nil {
					if err := viper.BindPFlag(flag, f); err != nil {
						return errors.Wrap(err, "error binding %s flag", flag)
					}
				}
			}
			return nil
		},
		RunE: withJSON(func(_ *cobra.Command, args []string) (any, error) {
			return runRollback(args)
		}),
	}

	cmd.Flags().String("to", "", "Target revision (services, ECS), version or tag (Lambda, Workers), image tag/reference (jobs) or template name/tag (MIGs); default: previous version")
	cmd.Flags().String("region", "", "Roll back only this region of a multi-region service (needed with --to)")
	cmd.Flags().BoolP("yes", "y", false, "Skip the confirmation prompt (required when not interactive)")
	cmd.Flags().BoolP("dry-run", "D", false, "Show the rollback plan without changing anything")
	cmd.Flags().BoolP("force", "f", false, "Force operation (override deployment lock)")
	cmd.Flags().IntP("timeout", "T", 60, "Timeout per command in seconds")
	cmd.Flags().BoolP("debug", "d", false, "Enable debug mode")
	cmd.Flags().StringP("env", "e", "", "Environment to apply (merges overrides from environments block)")

	return cmd
}

func runRollback(args []string) (any, error) {
	to := viper.GetString("to")
	region := viper.GetString("region")
	dryRun := viper.GetBool("dry-run")
	timeout := viper.GetInt("timeout")
	debug := viper.GetBool("debug")
	output.SetDebug(debug)
	telemetry.Begin("rollback", map[string]bool{"dry_run": dryRun, "force": viper.GetBool("force")})

	var names []string
	for _, arg := range args {
		for _, name := range strings.Split(arg, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
	}

	services, err := serviceinfo.FindAndFilterServicesWithOptions(".", serviceinfo.FilterOptions{
		Names:       names,
		NoGitIgnore: NoGitIgnore(),
		Env:         viper.GetString("env"),
	})
	if err != nil {
		return nil, exitcodes.WithCode(exitcodes.NoServices, errors.Wrap(err, "error finding services"))
	}
	if len(services) == 0 {
		return nil, exitcodes.WithCode(exitcodes.NoServices, errors.New("no services found matching: %s", strings.Join(names, ", ")))
	}
	if region != "" {
		services = servicesInRegion(services, region)
		if len(services) == 0 {
			return nil, exitcodes.WithCode(exitcodes.NoServices,
				errors.New("no instance of %s deploys to region %s", strings.Join(names, ", "), region))
		}
	}
	// Rollback runs no recipe steps, so a broken recipe folder shouldn't stop
	// it; the recipes only tell telemetry which names are the project's own.
	loaded, _ := loadRecipes(nil)
	recipeOf := telemetryServices(services, loaded)

	// Revision names are per service and per region, so an explicit target
	// only makes sense for a single instance.
	if to != "" && len(services) > 1 {
		return nil, exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("--to needs exactly one service instance, got %d (multi-region services roll back per region; pick one with --region)", len(services)))
	}

	for _, svc := range services {
		if _, ok := rollback.KindFor(svc); !ok {
			return nil, exitcodes.WithCode(exitcodes.InvalidArgs,
				errors.New("rollback is not supported for %s (recipe %s); supported: Cloud Run services and jobs, GCP MIGs, ECS services, Lambda functions, Cloudflare Workers",
					svc.DisplayName(), svc.RecipeKey()))
		}
	}

	plans := planRollbacks(services, to, func(s serviceinfo.ServiceInfo) rollback.Runner {
		return func(cmd []string) (string, error) {
			return workers.CaptureWorker(workers.NewTaskInfo(cmd, "", s.DisplayName(), "root", nil, nil, timeout, debug, queryRetries))
		}
	})

	printRollbackPlan(plans)

	if dryRun {
		results := make([]rollbackResult, 0, len(plans.run)+len(plans.skipped)+len(plans.failed))
		for _, p := range plans.run {
			output.Dimmed("  %s: %s", p.Service, output.FormatCommand(p.Command))
			if len(p.Wait) > 0 {
				output.Dimmed("  %s: %s", p.Service, output.FormatCommand(p.Wait))
			}
			results = append(results, rollbackResult{Plan: p, Status: statusPlanned, Success: true})
		}
		results = append(append(results, plans.skipped...), plans.failed...)
		return results, rollbackFailure(results)
	}

	var results []rollbackResult
	if len(plans.run) > 0 {
		if !viper.GetBool("yes") {
			confirmErr := confirmRollback(len(plans.run))
			if confirmErr != nil {
				return nil, exitcodes.WithCode(exitcodes.InvalidArgs, confirmErr)
			}
		}

		projectRoot, rootErr := path.ProjectRootOrCwd()
		if rootErr != nil {
			return nil, exitcodes.WithCode(exitcodes.Lock, errors.Wrap(rootErr, "finding project root for the deployment lock"))
		}
		release, lockErr := acquireLock(projectRoot, "rollback", services, viper.GetBool("force"))
		if lockErr != nil {
			return nil, lockErr
		}
		defer release()

		start := time.Now()
		results = executeRollbacks(plans.run, timeout, debug)
		recordRollbackHistory(results, time.Since(start))
		for _, r := range results {
			d, _ := time.ParseDuration(r.Duration)
			var stepErr error
			if r.Error != "" {
				stepErr = stderrors.New(r.Error) // classified locally, never sent
			}
			telemetry.AddSteps(telemetry.Step{Recipe: recipeOf[r.Service], Name: "rollback", Success: r.Success, Duration: d, Err: stepErr})
		}

		for _, r := range results {
			if r.Success {
				output.Success("%s → %s", r.Service, r.To)
			}
		}
	}

	results = append(append(results, plans.skipped...), plans.failed...)
	printRollbackSummary(results)
	return results, rollbackFailure(results)
}

// servicesInRegion keeps the instances deployed to region.
func servicesInRegion(services []serviceinfo.ServiceInfo, region string) []serviceinfo.ServiceInfo {
	var kept []serviceinfo.ServiceInfo
	for _, svc := range services {
		if svc.Region == region {
			kept = append(kept, svc)
		}
	}
	return kept
}

// planRollbacks plans every service instance in parallel, each on its own.
// One instance's outcome never stops another's: an instance with nothing to
// roll back is skipped, one whose plan fails is reported as failed, and the
// rest still run. After a multi-region deploy that failed in one region, the
// regions that moved can be rolled back while the one that didn't is skipped.
func planRollbacks(services []serviceinfo.ServiceInfo, to string, runnerFor func(serviceinfo.ServiceInfo) rollback.Runner) rollbackPlans {
	plans := make([]rollback.Plan, len(services))
	errs := make([]error, len(services))

	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func(idx int, s serviceinfo.ServiceInfo) {
			defer wg.Done()
			plans[idx], errs[idx] = rollback.NewPlan(s, to, runnerFor(s))
		}(i, svc)
	}
	wg.Wait()

	var out rollbackPlans
	for i, svc := range services {
		if errs[i] == nil {
			out.run = append(out.run, plans[i])
			continue
		}
		kind, _ := rollback.KindFor(svc)
		base := rollback.Plan{Service: svc.DisplayName(), Region: svc.Region, Kind: kind}
		msg := withServiceName(svc.DisplayName(), errs[i].Error())
		if errors.Is(errs[i], rollback.ErrNothingToDo) {
			out.skipped = append(out.skipped, rollbackResult{Plan: base, Status: statusSkipped, Success: true, Reason: msg})
		} else {
			out.failed = append(out.failed, rollbackResult{Plan: base, Status: statusFailed, Error: msg})
		}
	}
	return out
}

// withServiceName prefixes msg with the instance's name unless it already
// starts with it, so every skip and failure says which region it is about.
func withServiceName(name, msg string) string {
	if strings.HasPrefix(msg, name) {
		return msg
	}
	return name + ": " + msg
}

func executeRollbacks(plans []rollback.Plan, timeout int, debug bool) []rollbackResult {
	results := make([]rollbackResult, len(plans))

	var wg sync.WaitGroup
	for i, p := range plans {
		wg.Add(1)
		go func(idx int, plan rollback.Plan) {
			defer wg.Done()
			start := time.Now()
			ok, err := workers.CommandWorker(workers.NewTaskInfo(plan.Command, "", plan.Service, "root", nil, nil, timeout, debug, 1))
			if ok && len(plan.Wait) > 0 {
				ok, err = workers.CommandWorker(workers.NewTaskInfo(plan.Wait, "", plan.Service, "root", nil, nil,
					max(timeout, plan.WaitTimeout), debug, 1))
			}
			results[idx] = rollbackResult{
				Plan:     plan,
				Status:   statusRolledBack,
				Success:  ok,
				Duration: time.Since(start).Round(time.Millisecond).String(),
			}
			if !ok {
				results[idx].Status = statusFailed
			}
			if err != nil {
				results[idx].Error = err.Error()
			}
		}(i, p)
	}
	wg.Wait()

	return results
}

// rollbackFailure is the command's error: nil unless an instance failed.
// Skipped instances alone are not a failure.
// Each failed instance is listed with its cause, printed once by the caller.
func rollbackFailure(results []rollbackResult) error {
	var failed []string
	var details strings.Builder
	for _, r := range results {
		if r.Status != statusFailed {
			continue
		}
		failed = append(failed, r.Service)
		if r.Error != "" {
			details.WriteString("\n  ")
			details.WriteString(strings.ReplaceAll(withServiceName(r.Service, strings.TrimSpace(r.Error)), "\n", "\n    "))
		}
	}
	if len(failed) == 0 {
		return nil
	}
	return exitcodes.WithCode(exitcodes.Deploy, errors.New("rollback failed for: %s%s", strings.Join(failed, ", "), details.String()))
}

func printRollbackPlan(plans rollbackPlans) {
	if output.IsJSON() {
		return // plans are emitted as the JSON result
	}
	if len(plans.run) > 0 {
		output.Header("Rollback plan")
		for _, p := range plans.run {
			output.Printf("  %-24s %s%s%s → %s\n", p.Service, output.Muted, p.From, output.Reset, p.To)
			if p.Kind != rollback.KindJob && p.ToImage != "" {
				output.Printf("  %-24s %s%s%s\n", "", output.Muted, p.ToImage, output.Reset)
			}
		}
		output.Println()
	}
	if len(plans.skipped) > 0 {
		output.Header("Nothing to roll back")
		for _, s := range plans.skipped {
			output.Dimmed("  %s", s.Reason)
		}
		output.Println()
	}
}

// printRollbackSummary prints one line of counts, so a partial rollback reads
// as partial at a glance.
func printRollbackSummary(results []rollbackResult) {
	if output.IsJSON() {
		return
	}
	var rolledBack, skipped, failed int
	for _, r := range results {
		switch r.Status {
		case statusRolledBack:
			rolledBack++
		case statusSkipped:
			skipped++
		case statusFailed:
			failed++
		default:
		}
	}
	summary := fmt.Sprintf("Rollback: %d rolled back, %d skipped, %d failed", rolledBack, skipped, failed)
	if failed > 0 {
		output.Warning("%s", summary)
		return
	}
	output.Info("%s", summary)
}

// confirmRollback asks before touching production. Without a terminal there is
// nobody to ask, so it refuses rather than guessing.
func confirmRollback(count int) error {
	if output.IsJSON() || !isInteractive() {
		return errors.New("refusing to roll back without confirmation; pass --yes to proceed non-interactively")
	}
	answer, err := prompt(bufio.NewReader(os.Stdin), fmt.Sprintf("Roll back %d service(s)? (y/N)", count), "n")
	if err != nil {
		// EOF: stdin closed before an answer, so treat it as "no".
		return errors.New("rollback canceled: no confirmation received (pass --yes to skip the prompt)")
	}
	if a := strings.ToLower(answer); a != "y" && a != "yes" {
		return errors.New("rollback canceled")
	}
	return nil
}

// ciEnvVars mark a CI runner, where nobody is there to answer a prompt.
var ciEnvVars = []string{"CI", "GITHUB_ACTIONS", "GITLAB_CI", "CIRCLECI", "JENKINS_URL", "BUILDKITE"}

// isInteractive reports whether stdin is a terminal a person could answer on.
// A character device alone isn't enough: /dev/null is one too, and it is what
// CI runners and `cmd </dev/null` hand us.
func isInteractive() bool {
	for _, v := range ciEnvVars {
		if os.Getenv(v) != "" {
			return false
		}
	}
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if devNull, err := os.Stat(os.DevNull); err == nil && os.SameFile(info, devNull) {
		return false
	}
	return true
}

func recordRollbackHistory(results []rollbackResult, duration time.Duration) {
	root, err := path.ProjectRootOrCwd()
	if err != nil {
		output.Debugf("not recording history: %v", err)
		return
	}

	services := make([]history.ServiceResult, len(results))
	allSuccess := true
	for i, r := range results {
		services[i] = history.ServiceResult{
			Name:     r.Service,
			Step:     fmt.Sprintf("rollback %s → %s", r.From, r.To),
			Success:  r.Success,
			Duration: r.Duration,
			Error:    r.Error,
		}
		allSuccess = allSuccess && r.Success
	}

	if recErr := history.Record(root, history.NewEntry("rollback", "", allSuccess, duration, services)); recErr != nil {
		output.Debugf("Failed to record history: %v", recErr)
	}
}

//nolint:gochecknoinits // Standard Cobra pattern for initializing commands
func init() {
	rootCmd.AddCommand(RollbackCmd())
}
