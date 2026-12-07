package cmd

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/sid-technologies/pilum/ingredients/docker"
	"github.com/sid-technologies/pilum/lib/changes"
	"github.com/sid-technologies/pilum/lib/ci"
	"github.com/sid-technologies/pilum/lib/configutil"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/history"
	"github.com/sid-technologies/pilum/lib/lock"
	"github.com/sid-technologies/pilum/lib/orchestrator"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/path"
	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/telemetry"
	"github.com/sid-technologies/pilum/lib/toolchain"
	"github.com/sid-technologies/pilum/lib/types"
	"github.com/sid-technologies/pilum/lib/webhook"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// deploymentOptions holds parsed flag values for deployment commands.
type deploymentOptions struct {
	Tag          string
	Debug        bool
	Timeout      int
	TimeoutSet   bool
	Retries      int
	RetriesSet   bool
	DryRun       bool
	Force        bool
	GitHubStatus bool
	MaxWorkers   int
	OnlyTags     []string
	ExcludeTags  []string
	TagsImplied  bool // tag filters are the command's defaults, not flags
	OnlyChanged  bool
	Since        string
	NoDeps       bool
	FailFast     bool
	NoWarm       bool
	Env          string
	Provider     string
	RecipePaths  []string
}

// getDeploymentOptions extracts all standard deployment flags from viper.
func getDeploymentOptions() deploymentOptions {
	return deploymentOptions{
		Tag:          viper.GetString("tag"),
		Debug:        viper.GetBool("debug"),
		Timeout:      viper.GetInt("timeout"),
		TimeoutSet:   viper.IsSet("timeout"),
		Retries:      viper.GetInt("retries"),
		RetriesSet:   viper.IsSet("retries"),
		DryRun:       viper.GetBool("dry-run"),
		Force:        viper.GetBool("force"),
		GitHubStatus: viper.GetBool("github-status"),
		MaxWorkers:   viper.GetInt("max-workers"),
		OnlyTags:     parseCommaSeparated(viper.GetString("only-tags")),
		ExcludeTags:  parseCommaSeparated(viper.GetString("exclude-tags")),
		OnlyChanged:  viper.GetBool("only-changed"),
		Since:        viper.GetString("since"),
		NoDeps:       viper.GetBool("no-deps"),
		FailFast:     viper.GetBool("fail-fast"),
		NoWarm:       viper.GetBool("no-warm"),
		Env:          viper.GetString("env"),
		Provider:     viper.GetString("provider"),
		RecipePaths:  viper.GetStringSlice("recipe-path"),
	}
}

// toPipelineOptions converts deploymentOptions to types.PipelineOptions.
func (o deploymentOptions) toPipelineOptions() types.PipelineOptions {
	return types.PipelineOptions{
		Tag:         o.Tag,
		Debug:       o.Debug,
		Timeout:     o.Timeout,
		TimeoutSet:  o.TimeoutSet,
		Retries:     o.Retries,
		RetriesSet:  o.RetriesSet,
		DryRun:      o.DryRun,
		MaxWorkers:  o.MaxWorkers,
		OnlyTags:    o.OnlyTags,
		ExcludeTags: o.ExcludeTags,
		TagsImplied: o.TagsImplied,
		NoDeps:      o.NoDeps,
		FailFast:    o.FailFast,
		NoWarm:      o.NoWarm,
	}
}

func bindFlagsForDeploymentCommands(cmd *cobra.Command) error {
	flagBindings := []string{
		"tag",
		"debug",
		"timeout",
		"retries",
		"dry-run",
		"force",
		"github-status",
		"max-workers",
		"only-tags",
		"exclude-tags",
		"only-changed",
		"since",
		"no-deps",
		"fail-fast",
		"no-warm",
		"env",
		"provider",
		"recipe-path",
	}

	for _, flag := range flagBindings {
		if f := cmd.Flags().Lookup(flag); f != nil {
			if err := viper.BindPFlag(flag, f); err != nil {
				return errors.Wrap(err, "error binding %s flag", flag)
			}
		}
	}

	return nil
}

// addCommandFlags adds standard deployment flags to a command.
// Set includeDryRun to false for commands that are always dry-run mode.
func addCommandFlags(cmd *cobra.Command, includeDryRun bool) {
	// Empty default lets pilum.yaml `version:` take precedence; falls through to "latest".
	cmd.Flags().StringP("tag", "t", "", "Tag for the services (default: latest, or pilum.yaml `version:` if set)")
	cmd.Flags().BoolP("debug", "d", false, "Enable debug mode")
	cmd.Flags().IntP("timeout", "T", 60, "Timeout per step in seconds, for steps without their own. Raises a recipe step's timeout, never lowers it")
	cmd.Flags().IntP("retries", "r", 0, "Retries for each step, unless its recipe pins retries (overrides default_retries)")
	cmd.Flags().Int("max-workers", 0, "Maximum parallel workers (0 = auto)")
	cmd.Flags().String("only-tags", "", "Only run steps with these tags (comma-separated)")
	cmd.Flags().String("exclude-tags", "", "Exclude steps with these tags (comma-separated)")
	cmd.Flags().Bool("only-changed", false, "Only deploy services with changes since base branch")
	cmd.Flags().String("since", "", "Git ref to compare against (default: main or master)")
	cmd.Flags().Bool("no-deps", false, "Disable dependency-based deployment ordering")
	cmd.Flags().Bool("fail-fast", false, "Stop every service at the first failure (default: only the failed service and what depends on it stop)")
	cmd.Flags().Bool("no-warm", false, "Skip build.warm, the shared cache fill before builds")
	cmd.Flags().StringP("env", "e", "", "Environment to apply (merges overrides from environments block)")
	cmd.Flags().String("provider", "", "Filter services by provider (e.g., gcp, aws, azure)")
	cmd.Flags().BoolP("force", "f", false, "Force operation (override deployment lock)")
	cmd.Flags().Bool("github-status", false, "Post commit status to GitHub (auto-detected in GitHub Actions)")
	cmd.Flags().StringSlice("recipe-path", nil, "Also load recipes from this directory (repeatable); one with a built-in recipe's name replaces it")

	if includeDryRun {
		cmd.Flags().BoolP("dry-run", "D", false, "Perform a dry run without executing the build")
	}
}

// runPipeline executes the common deployment pipeline: find services → load recipes → run.
// cmdName identifies the command (e.g. "deploy", "build") for history recording.
// The noServicesMsg is shown as a warning if no services are found.
func runPipeline(cmdName string, args []string, opts deploymentOptions, noServicesMsg string) error {
	output.SetDebug(opts.Debug)
	telemetry.Begin(cmdName, map[string]bool{
		"dry_run":      opts.DryRun,
		"only_changed": opts.OnlyChanged,
		"no_deps":      opts.NoDeps,
		"no_warm":      opts.NoWarm,
		"force":        opts.Force,
	})

	// Normalize service names: support both space-separated and comma-separated inputs.
	// "service-a,service-b" → ["service-a", "service-b"]
	var normalizedArgs []string
	for _, arg := range args {
		for _, name := range strings.Split(arg, ",") {
			name = strings.TrimSpace(name)
			if name != "" {
				normalizedArgs = append(normalizedArgs, name)
			}
		}
	}

	filterOpts := serviceinfo.FilterOptions{
		Names:       normalizedArgs,
		NoGitIgnore: NoGitIgnore(),
		Env:         opts.Env,
		Provider:    opts.Provider,
	}

	services, err := serviceinfo.FindAndFilterServicesWithOptions(".", filterOpts)
	if err != nil {
		return exitcodes.WithCode(exitcodes.NoServices, errors.Wrap(err, "error finding services"))
	}
	applyProjectBuildDefaults(services)

	if opts.OnlyChanged && len(services) > 0 {
		services, err = changes.Filter(services, changes.Options{Since: opts.Since})
		if err != nil {
			return errors.Wrap(err, "error detecting changed services")
		}
		// Nothing changed is a successful run, even when services were named:
		// a release that only touches docs deploys nothing.
		if len(services) == 0 {
			output.Info("No services changed; nothing to %s", cmdName)
			return nil
		}
	}

	warnSchemaProblems(services)

	recipes, err := loadRecipes(opts.RecipePaths)
	if err != nil {
		return err
	}
	recipeOf := telemetryServices(services, recipes)

	if len(services) == 0 {
		// If the user explicitly named services but none were found, fail hard.
		// If no names were given (deploy all), warn and succeed.
		if len(normalizedArgs) > 0 {
			return exitcodes.WithCode(exitcodes.NoServices, errors.New("%s", noServicesMsg))
		}
		output.Warning("%s", noServicesMsg)
		return nil
	}

	if len(recipes) == 0 {
		output.Warning("No recipes found")
		return nil
	}

	pipelineOpts := opts.toPipelineOptions()
	pipeline := orchestrator.NewPipeline(services, recipes, pipelineOpts)

	// Before the lock, commit status, webhooks and history: an invalid config
	// is a config error (as in pilum check), and tag filters that select
	// nothing are a usage error, not a failed deploy.
	err = pipeline.ValidateServices()
	if err != nil {
		return exitcodes.WithCode(exitcodes.Config, err)
	}

	err = pipeline.CheckDependencies()
	if err != nil {
		return exitcodes.WithCode(exitcodes.InvalidArgs, err)
	}

	nothingToRun, err := pipeline.CheckTagFilters()
	if err != nil {
		return exitcodes.WithCode(exitcodes.InvalidArgs, err)
	}
	if nothingToRun {
		return nil
	}

	// Acquire deployment lock (skip for dry-runs). Without a project root the
	// lock lives in the working directory rather than being skipped.
	if !opts.DryRun {
		projectRoot, rootErr := path.ProjectRootOrCwd()
		if rootErr != nil {
			return exitcodes.WithCode(exitcodes.Lock, errors.Wrap(rootErr, "finding project root for the deployment lock"))
		}
		release, lockErr := acquireLock(projectRoot, cmdName, services, opts.Force)
		if lockErr != nil {
			return lockErr
		}
		defer release()
	}

	// GitHub commit status (opt-in via flag or auto-detected in CI)
	var ghEnv *ci.GitHubEnv
	if opts.GitHubStatus {
		ghEnv = ci.DetectGitHub()
	}
	statusContext := fmt.Sprintf("pilum/%s", cmdName)
	if ghEnv != nil {
		_ = ghEnv.PostStatus(ci.StatePending, statusContext,
			fmt.Sprintf("Deploying %d service(s)...", len(services)), "")
	}

	// Load webhook configs from .pilum.yml
	webhookConfigs := loadWebhookConfigs()
	serviceNames := make([]string, len(services))
	for i, svc := range services {
		serviceNames[i] = svc.Name
	}

	// Fire start webhook
	if len(webhookConfigs) > 0 {
		webhook.Send(webhookConfigs, webhook.Payload{
			Event:    webhook.EventStart,
			Command:  cmdName,
			Tag:      opts.Tag,
			Services: serviceNames,
			Success:  true,
			Text:     fmt.Sprintf("Starting %s for %d service(s) with tag %s", cmdName, len(services), opts.Tag),
		})
	}

	startTime := time.Now()
	runErr := pipeline.Run()
	duration := time.Since(startTime).Round(time.Second)
	for _, r := range pipeline.Results() {
		telemetry.AddSteps(telemetry.Step{
			Recipe: recipeOf[r.ServiceName], Name: r.StepName, Success: r.Success, Duration: r.Duration, Err: r.Error,
		})
	}

	// Post final GitHub status
	if ghEnv != nil {
		if runErr != nil {
			_ = ghEnv.PostStatus(ci.StateFailure, statusContext,
				fmt.Sprintf("Failed after %s", duration), "")
		} else {
			_ = ghEnv.PostStatus(ci.StateSuccess, statusContext,
				fmt.Sprintf("Deployed %d service(s) in %s", len(services), duration), "")
		}
	}

	// Fire completion webhook
	if len(webhookConfigs) > 0 {
		p := webhook.Payload{
			Command:  cmdName,
			Tag:      opts.Tag,
			Services: serviceNames,
			Duration: duration.String(),
		}
		if runErr != nil {
			p.Event = webhook.EventFailure
			p.Success = false
			p.Error = runErr.Error()
			p.Text = fmt.Sprintf("%s failed after %s: %s", cmdName, duration, runErr.Error())
		} else {
			p.Event = webhook.EventSuccess
			p.Success = true
			p.Text = fmt.Sprintf("%s completed for %d service(s) in %s", cmdName, len(services), duration)
		}
		webhook.Send(webhookConfigs, p)
	}

	// Record history (skip dry-runs)
	if !opts.DryRun {
		recordHistory(cmdName, opts.Tag, pipeline, time.Since(startTime), runErr)
	}

	if runErr != nil {
		return exitcodes.WithCode(exitcodes.Deploy, runErr)
	}
	return nil
}

// acquireLock takes the project deployment lock and releases it on return or
// on SIGINT/SIGTERM. Call the returned func (typically deferred) to release.
func acquireLock(projectRoot, cmdName string, services []serviceinfo.ServiceInfo, force bool) (func(), error) {
	serviceNames := make([]string, len(services))
	for i, svc := range services {
		serviceNames[i] = svc.Name
	}
	if err := lock.Acquire(projectRoot, cmdName, serviceNames, force); err != nil {
		return nil, exitcodes.WithCode(exitcodes.Lock, err)
	}

	// Handle SIGINT/SIGTERM to release the lock on Ctrl+C or kill.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig, ok := <-sigCh
		if !ok {
			return
		}
		lock.Release(projectRoot)
		// Re-raise the signal so the process exits with the correct status.
		signal.Reset(sig)
		p, _ := os.FindProcess(os.Getpid())
		_ = p.Signal(sig)
	}()

	return func() {
		signal.Stop(sigCh)
		close(sigCh)
		lock.Release(projectRoot)
	}, nil
}

// telemetryLanguage is the language a service reports to telemetry: its
// build.language, or when that's unset the language of a manifest in its own
// directory (go.mod, package.json, ...), or "dockerfile" when it builds from a
// Dockerfile with neither. "" means there's nothing to build. Only the
// language name leaves the machine; telemetry maps anything unrecognized to
// "other".
func telemetryLanguage(svc serviceinfo.ServiceInfo) string {
	if svc.BuildConfig.Language != "" {
		return svc.BuildConfig.Language
	}
	dir := svc.Path
	if dir == "" {
		dir = "."
	}
	detected := toolchain.Detect(dir)
	if detected != "" {
		return detected
	}
	if svc.Template != "" {
		return telemetry.LanguageDockerfile
	}
	info, err := os.Stat(filepath.Join(dir, docker.LocalDockerfile))
	if err == nil && !info.IsDir() {
		return telemetry.LanguageDockerfile
	}
	return ""
}

// telemetryServices records each service's recipe and build language for
// telemetry and returns a display-name-to-recipe map for labeling step
// results. Telemetry turns recipes that aren't built in into "custom",
// including a project recipe that replaces a built-in one, and languages
// without a build template into "other".
func telemetryServices(services []serviceinfo.ServiceInfo, loaded []recipe.Info) map[string]string {
	recipes := make([]string, len(services))
	languages := make([]string, len(services))
	recipeOf := make(map[string]string, len(services))
	for i := range services {
		recipes[i] = services[i].RecipeKey()
		languages[i] = telemetryLanguage(services[i])
		recipeOf[services[i].DisplayName()] = recipes[i]
	}
	project := map[string]bool{}
	for _, info := range loaded {
		if !info.IsBuiltin() {
			project[info.Recipe.Name] = true
			project[info.RecipeKey()] = true
		}
	}
	telemetry.SetServices(recipes, project)
	telemetry.SetLanguages(languages)
	return recipeOf
}

// recordHistory saves a pipeline run to the history file.
func recordHistory(cmdName, tag string, pipeline *orchestrator.Pipeline, duration time.Duration, runErr error) {
	root, err := path.ProjectRootOrCwd()
	if err != nil {
		output.Debugf("not recording history: %v", err)
		return
	}

	results := pipeline.Results()
	services := make([]history.ServiceResult, len(results))
	allSuccess := runErr == nil
	for i, r := range results {
		sr := history.ServiceResult{
			Name:     r.ServiceName,
			Step:     r.StepName,
			Success:  r.Success,
			Duration: r.Duration.Round(time.Millisecond).String(),
		}
		if r.Error != nil {
			sr.Error = historyError(r.Error)
		}
		services[i] = sr
	}

	entry := history.NewEntry(cmdName, tag, allSuccess, duration, services)
	_ = history.Record(root, entry)
}

// maxHistoryError caps a history entry's error. A step's error carries the
// failed command's output, which can run to pages.
const maxHistoryError = 1000

// historyError is err as stored in history: plain text, no terminal escape
// codes, blank lines dropped, at most maxHistoryError runes.
func historyError(err error) string {
	// Terminal escape sequences: colors, cursor moves.
	ansiEscape := regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	text := ansiEscape.ReplaceAllString(err.Error(), "")
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	text = strings.Join(lines, "\n")
	runes := []rune(text)
	if len(runes) > maxHistoryError {
		text = string(runes[:maxHistoryError]) + "…"
	}
	return text
}

// withJSON wraps a command function that returns structured data.
// In JSON mode: emits the returned value as JSON, suppresses text output.
// In normal mode: ignores the returned value, text output works as usual.
func withJSON(fn func(*cobra.Command, []string) (any, error)) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		result, err := fn(cmd, args)
		if output.IsJSON() {
			// A command that returns a result with its error (check) put
			// the error in the result, so the result is printed whole.
			if result != nil {
				output.JSON(result)
			} else if err != nil {
				output.JSON(map[string]any{"success": false, "error": err.Error()})
			}
		}
		return err
	}
}

// warnSchemaProblems prints where each service's pilum.yaml doesn't match the
// schema. Deploys don't stop for them; pilum check does.
func warnSchemaProblems(services []serviceinfo.ServiceInfo) {
	warned := map[string]bool{}
	for _, svc := range services {
		// Multi-region services share one pilum.yaml.
		if warned[svc.Path] || len(svc.SchemaProblems) == 0 {
			continue
		}
		warned[svc.Path] = true
		for _, problem := range svc.SchemaProblems {
			output.Warning("%s: %s (run pilum check)", svc.Name, problem)
		}
	}
}

// applyProjectBuildDefaults applies the build block of .pilum.yml to services
// that don't set the same key in their pilum.yaml. Only docker_cache is read.
func applyProjectBuildDefaults(services []serviceinfo.ServiceInfo) {
	build := configutil.MapFromAny(viper.Get("build"))
	_, set := build["docker_cache"]
	if !set {
		return
	}
	dockerCache := configutil.GetBool(build, "docker_cache", false)
	for i := range services {
		if !services[i].BuildConfig.DockerCacheSet {
			services[i].BuildConfig.DockerCache = dockerCache
		}
	}
}

// loadWebhookConfigs reads the webhooks array from .pilum.yml via Viper.
func loadWebhookConfigs() []webhook.Config {
	var configs []webhook.Config

	raw := viper.Get("webhooks")
	if raw == nil {
		return nil
	}

	items, ok := raw.([]any)
	if !ok {
		return nil
	}

	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}

		cfg := webhook.Config{}

		if u, ok := m["url"].(string); ok {
			cfg.URL = u
		}
		if cfg.URL == "" {
			continue
		}

		if events, ok := m["events"].([]any); ok {
			for _, e := range events {
				if s, ok := e.(string); ok {
					cfg.Events = append(cfg.Events, webhook.Event(s))
				}
			}
		}

		configs = append(configs, cfg)
	}

	return configs
}

// parseCommaSeparated splits a comma-separated string into a slice, trimming whitespace.
func parseCommaSeparated(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// loadRecipes loads the built-in recipes together with the project's own:
// the folders listed under recipes: in .pilum.yml, then each --recipe-path.
func loadRecipes(flagDirs []string) ([]recipe.Info, error) {
	dirs := append(projectRecipeDirs(), flagDirs...)
	recipes, err := recipe.Load(dirs)
	if err != nil {
		return nil, exitcodes.WithCode(exitcodes.Config, errors.Wrap(err, "error loading recipes"))
	}
	return recipes, nil
}

// projectRecipeDirs is the recipes: list in .pilum.yml, with relative paths
// taken from the directory .pilum.yml is in.
func projectRecipeDirs() []string {
	dirs := viper.GetStringSlice("recipes")
	base := filepath.Dir(viper.ConfigFileUsed())
	for i, dir := range dirs {
		if !filepath.IsAbs(dir) && viper.ConfigFileUsed() != "" {
			dirs[i] = filepath.Join(base, dir)
		}
	}
	return dirs
}

// noServicesFound handles a command that matched no services. Named services
// that don't exist are an error (exit 3), so a typo doesn't pass silently in
// CI; with no names it warns and succeeds.
func noServicesFound(args []string) error {
	if len(args) > 0 {
		return exitcodes.WithCode(exitcodes.NoServices,
			errors.New("no services found matching: %s", strings.Join(args, ", ")))
	}
	output.Warning("No services found")
	return nil
}
