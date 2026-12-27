package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sid-technologies/pilum/examples"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/providers"
	"github.com/sid-technologies/pilum/lib/recipe"
	serviceinfo "github.com/sid-technologies/pilum/lib/service_info"
	"github.com/sid-technologies/pilum/lib/suggest"
	"github.com/sid-technologies/pilum/lib/templates"

	"github.com/spf13/cobra"
)

func InitCmd() *cobra.Command {
	var provider string
	var service string
	var name string
	var language string
	var force bool
	var set []string

	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize a new service configuration",
		Long: `Interactively create a pilum.yaml file for a new service.

Non-interactive mode: provide --provider, --name, and --language flags
to skip all prompts and generate directly. Useful for CI/CD and AI agents.

  pilum init --provider=gcp --service=cloud-run --name=my-api --language=go
  pilum init -p cloudflare -s pages -n my-site -l node --force`,
		RunE: withJSON(func(_ *cobra.Command, _ []string) (any, error) {
			opts := initOptions{
				provider: provider,
				service:  service,
				name:     name,
				language: language,
				force:    force,
				set:      set,
			}
			if err := runInit(opts); err != nil {
				return nil, err
			}
			return struct {
				Success  bool   `json:"success"`
				File     string `json:"file"`
				Provider string `json:"provider"`
				Name     string `json:"name"`
			}{true, "pilum.yaml", opts.provider, opts.name}, nil
		}),
	}

	cmd.Flags().StringVarP(&provider, "provider", "p", "", "Cloud provider (gcp, aws, azure, cloudflare, homebrew, npm)")
	cmd.Flags().StringVarP(&service, "service", "s", "", "Deployment service (cloud-run, lambda, pages, etc.)")
	cmd.Flags().StringVarP(&name, "name", "n", "", "Service name (non-interactive mode)")
	cmd.Flags().StringVarP(&language, "language", "l", "", "Build language (non-interactive mode)")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Overwrite existing pilum.yaml without prompting")
	cmd.Flags().StringArrayVar(&set, "set", nil, "Set a recipe field, as key=value (repeatable; non-interactive mode)")

	return cmd
}

// initOptions holds all flags for the init command.
type initOptions struct {
	provider string
	service  string
	name     string
	language string
	force    bool
	set      []string // key=value pairs from --set
}

// isNonInteractive returns true when enough flags are provided to skip all prompts.
func (o initOptions) isNonInteractive() bool {
	return o.provider != "" && o.name != "" && o.language != ""
}

func runInit(opts initOptions) error {
	// Non-interactive mode: skip all prompts
	if opts.isNonInteractive() {
		return runInitNonInteractive(opts)
	}

	return runInitInteractive(opts)
}

func runInitNonInteractive(opts initOptions) error {
	// Validate provider
	if !providers.IsValidProvider(opts.provider) {
		suggestion := suggest.FormatSuggestion(opts.provider, providers.GetProviders())
		if suggestion != "" {
			return exitcodes.WithCode(exitcodes.InvalidArgs,
				errors.New("unknown provider '%s' - %s", opts.provider, suggestion))
		}
		return exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("unknown provider '%s'", opts.provider))
	}

	// Validate service if provider has services and one was given
	availableServices := providers.GetServices(opts.provider)
	if len(availableServices) > 0 && opts.service == "" {
		return exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("provider '%s' requires --service flag (options: %s)",
				opts.provider, strings.Join(availableServices, ", ")))
	}
	if opts.service != "" && !providers.IsValidService(opts.provider, opts.service) {
		suggestion := suggest.FormatSuggestion(opts.service, availableServices)
		if suggestion != "" {
			return exitcodes.WithCode(exitcodes.InvalidArgs,
				errors.New("unknown service '%s' for provider '%s' - %s", opts.service, opts.provider, suggestion))
		}
		return exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("unknown service '%s' for provider '%s'", opts.service, opts.provider))
	}

	// Validate language
	languageList := templates.GetAvailableLanguages()
	if !slices.Contains(languageList, opts.language) {
		suggestion := suggest.FormatSuggestion(opts.language, languageList)
		if suggestion != "" {
			return exitcodes.WithCode(exitcodes.InvalidArgs,
				errors.New("unknown language '%s' - %s", opts.language, suggestion))
		}
		return exitcodes.WithCode(exitcodes.InvalidArgs,
			errors.New("unknown language '%s' (available: %s)", opts.language, strings.Join(languageList, ", ")))
	}

	// Check for existing file
	if !opts.force {
		if _, err := os.Stat("pilum.yaml"); err == nil {
			return exitcodes.WithCode(exitcodes.IO,
				errors.New("pilum.yaml already exists (use --force to overwrite)"))
		}
	}

	// Load recipes and find match
	recipes, err := recipe.LoadEmbeddedRecipes()
	if err != nil {
		return exitcodes.WithCode(exitcodes.Config, errors.Wrap(err, "failed to load recipes"))
	}

	recipe := findRecipeByKey(recipes, opts.provider, opts.service)

	// Build values from recipe defaults
	values := map[string]string{"name": opts.name}
	if recipe != nil {
		// Apply defaults from required fields
		for _, field := range recipe.GetRequiredFields() {
			if field.Default != "" {
				if _, exists := values[field.Name]; !exists {
					values[field.Name] = field.Default
				}
			}
		}
		// Apply defaults from optional fields
		for _, field := range recipe.GetOptionalFields() {
			if field.Default != "" {
				values[field.Name] = field.Default
			}
		}
	}

	err = applySetFlags(opts.set, values)
	if err != nil {
		return exitcodes.WithCode(exitcodes.InvalidArgs, err)
	}

	// Load build template
	buildConfig, err := templates.GetBuildConfig(opts.language)
	if err != nil {
		return errors.Wrap(err, "failed to load build template for %s", opts.language)
	}

	scaffoldDockerTemplate(recipe, opts.language, values)

	missing := missingRequiredFields(recipe, values)

	// Generate and write
	yaml := generateServiceYAML(opts.provider, opts.service, values, fieldTypes(recipe), buildDefaults(recipe, buildConfig, values))

	if err := os.WriteFile("pilum.yaml", []byte(yaml), 0600); err != nil {
		return exitcodes.WithCode(exitcodes.IO, errors.Wrap(err, "failed to write pilum.yaml"))
	}

	output.Success("Created pilum.yaml")
	if len(missing) > 0 {
		output.Warning("Required fields left unset: %s. Set them in pilum.yaml, or rerun with --set %s=<value>",
			strings.Join(missing, ", "), missing[0])
	}
	output.Dimmed("Run 'pilum check' to validate your configuration")

	return nil
}

// applySetFlags copies --set key=value pairs into values.
func applySetFlags(set []string, values map[string]string) error {
	for _, kv := range set {
		key, value, ok := strings.Cut(kv, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return errors.New("--set takes key=value, got %q", kv)
		}
		values[key] = strings.TrimSpace(value)
	}
	return nil
}

// missingRequiredFields lists the recipe's required fields that have no
// value. "template" is not listed: a Dockerfile next to pilum.yaml works too.
func missingRequiredFields(r *recipe.Recipe, values map[string]string) []string {
	if r == nil {
		return nil
	}
	var missing []string
	for _, field := range nonTemplateFields(r.GetRequiredFields()) {
		if values[field.Name] == "" {
			missing = append(missing, field.Name)
		}
	}
	return missing
}

func runInitInteractive(opts initOptions) error {
	reader := bufio.NewReader(os.Stdin)

	// Check if pilum.yaml already exists
	if _, err := os.Stat("pilum.yaml"); err == nil {
		if opts.force {
			output.Warning("Overwriting existing pilum.yaml")
		} else {
			output.Warning("pilum.yaml already exists in this directory")
			overwrite, promptErr := prompt(reader, "Overwrite? (y/N)", "n")
			if promptErr != nil {
				return promptErr
			}
			if strings.ToLower(overwrite) != "y" && strings.ToLower(overwrite) != "yes" {
				output.Info("Init canceled")
				return nil
			}
		}
	}

	// Load available recipes
	recipes, err := recipe.LoadEmbeddedRecipes()
	if err != nil {
		return errors.Wrap(err, "failed to load recipes")
	}

	if len(recipes) == 0 {
		return errors.New("no recipes found")
	}

	// Step 1: Select provider
	provider, err := selectProvider(reader, opts.provider)
	if err != nil {
		return err
	}

	// Step 2: Select service (if applicable)
	service, err := selectService(reader, provider, opts.service)
	if err != nil {
		return err
	}

	// Step 3: Find recipe
	recipe := findRecipeByKey(recipes, provider, service)
	recipeKey := provider
	if service != "" {
		recipeKey = provider + "-" + service
	}

	if recipe == nil {
		output.Warning("No recipe found for '%s' - using minimal template", recipeKey)
	} else {
		output.Header("Creating pilum.yaml for %s", recipe.Name)
	}

	// Step 4: Collect required field values
	values := make(map[string]string)

	// Use --name flag if provided, otherwise prompt
	if opts.name != "" {
		values["name"] = opts.name
	} else {
		name, promptErr := prompt(reader, "Service name", filepath.Base(mustGetwd()))
		if promptErr != nil {
			return promptErr
		}
		values["name"] = name
	}

	// Prompt for required fields from recipe. "template" is deferred until after
	// the build language is known (see scaffoldDockerTemplate below) so we can
	// scaffold the Dockerfile instead of asking for an arbitrary string here.
	if recipe != nil {
		if err := promptForFields(reader, nonTemplateFields(recipe.GetRequiredFields()), values, true); err != nil {
			return err
		}
	}

	// Step 5: Prompt for optional fields
	if recipe != nil && len(recipe.GetOptionalFields()) > 0 {
		fmt.Println()
		output.Header("Optional configuration (press Enter to use defaults)")
		if err := promptForFields(reader, nonTemplateFields(recipe.GetOptionalFields()), values, false); err != nil {
			return err
		}
	}

	// Step 6: Select build language
	var language string
	if opts.language != "" {
		language = opts.language
	} else {
		language, err = selectLanguage(reader)
		if err != nil {
			return err
		}
	}

	// Step 7: Load build template
	buildConfig, err := templates.GetBuildConfig(language)
	if err != nil {
		return errors.Wrap(err, "failed to load build template for %s", language)
	}

	scaffoldDockerTemplate(recipe, language, values)

	// Step 8: Generate and write pilum.yaml
	yaml := generateServiceYAML(provider, service, values, fieldTypes(recipe), buildDefaults(recipe, buildConfig, values))

	if err := os.WriteFile("pilum.yaml", []byte(yaml), 0600); err != nil {
		return errors.Wrap(err, "failed to write pilum.yaml")
	}

	output.Success("Created pilum.yaml")
	output.Dimmed("Run 'pilum check' to validate your configuration")

	return nil
}

func selectProvider(reader *bufio.Reader, providerFlag string) (string, error) {
	if providerFlag != "" {
		if !providers.IsValidProvider(providerFlag) {
			suggestion := suggest.FormatSuggestion(providerFlag, providers.GetProviders())
			if suggestion != "" {
				return "", errors.New("unknown provider '%s' - %s", providerFlag, suggestion)
			}
			return "", errors.New("unknown provider '%s'", providerFlag)
		}
		return providerFlag, nil
	}

	availableProviders := providers.GetProviders()
	output.Header("Available providers")
	for i, p := range availableProviders {
		displayName := providers.GetProviderName(p)
		fmt.Printf("  %d. %s (%s)\n", i+1, p, displayName)
	}
	fmt.Println()

	provider, err := prompt(reader, "Select provider", availableProviders[0])
	if err != nil {
		return "", err
	}

	// Allow selection by number
	if num, parseErr := strconv.Atoi(provider); parseErr == nil && num > 0 && num <= len(availableProviders) {
		provider = availableProviders[num-1]
	}

	if !providers.IsValidProvider(provider) {
		suggestion := suggest.FormatSuggestion(provider, availableProviders)
		if suggestion != "" {
			return "", errors.New("unknown provider '%s' - %s", provider, suggestion)
		}
		return "", errors.New("unknown provider '%s'", provider)
	}

	return provider, nil
}

func selectService(reader *bufio.Reader, provider, serviceFlag string) (string, error) {
	availableServices := providers.GetServices(provider)
	if len(availableServices) == 0 {
		return "", nil
	}

	if serviceFlag != "" {
		if !providers.IsValidService(provider, serviceFlag) {
			suggestion := suggest.FormatSuggestion(serviceFlag, availableServices)
			if suggestion != "" {
				return "", errors.New("unknown service '%s' for provider '%s' - %s", serviceFlag, provider, suggestion)
			}
			return "", errors.New("unknown service '%s' for provider '%s'", serviceFlag, provider)
		}
		return serviceFlag, nil
	}

	output.Header("Available services for %s", provider)
	for i, s := range availableServices {
		fmt.Printf("  %d. %s\n", i+1, s)
	}
	fmt.Println()

	service, err := prompt(reader, "Select service", availableServices[0])
	if err != nil {
		return "", err
	}

	// Allow selection by number
	if num, parseErr := strconv.Atoi(service); parseErr == nil && num > 0 && num <= len(availableServices) {
		service = availableServices[num-1]
	}

	if !providers.IsValidService(provider, service) {
		suggestion := suggest.FormatSuggestion(service, availableServices)
		if suggestion != "" {
			return "", errors.New("unknown service '%s' for provider '%s' - %s", service, provider, suggestion)
		}
		return "", errors.New("unknown service '%s' for provider '%s'", service, provider)
	}

	return service, nil
}

func selectLanguage(reader *bufio.Reader) (string, error) {
	languages := templates.GetAvailableLanguages()
	if len(languages) == 0 {
		return "go", nil // fallback
	}

	fmt.Println()
	output.Header("Build language")
	for i, lang := range languages {
		fmt.Printf("  %d. %s\n", i+1, lang)
	}
	fmt.Println()

	language, err := prompt(reader, "Select language", languages[0])
	if err != nil {
		return "", err
	}

	// Allow selection by number
	if num, parseErr := strconv.Atoi(language); parseErr == nil && num > 0 && num <= len(languages) {
		language = languages[num-1]
	}

	// Validate language exists
	if slices.Contains(languages, language) {
		return language, nil
	}

	suggestion := suggest.FormatSuggestion(language, languages)
	if suggestion != "" {
		return "", errors.New("unknown language '%s' - %s", language, suggestion)
	}
	return "", errors.New("unknown language '%s'", language)
}

// requiresTemplate reports whether a recipe builds a docker image, so its
// service needs a Dockerfile. The same test `pilum check` uses.
func requiresTemplate(r *recipe.Recipe) bool {
	return r != nil && buildsImage(*r)
}

// nonTemplateFields drops "template" from a required-fields list so the
// generic prompt loop skips it. The value is resolved later, once the build
// language is known, by scaffoldDockerTemplate.
func nonTemplateFields(fields []recipe.Field) []recipe.Field {
	out := make([]recipe.Field, 0, len(fields))
	for _, field := range fields {
		if field.Name == "template" {
			continue
		}
		out = append(out, field)
	}
	return out
}

// scaffoldDockerTemplate writes a starter _templates/<language> Dockerfile for
// recipes that require one and sets values["template"] to match, so `pilum
// init` produces a service that passes `pilum check` out of the box instead
// of leaving the user to hand-write a Dockerfile with no guidance. It never
// overwrites an existing template file, and if there's no example for the
// chosen language it leaves "template" unset so the (informative) missing-
// field error in `pilum check` explains what to do next.
func scaffoldDockerTemplate(r *recipe.Recipe, language string, values map[string]string) {
	if !requiresTemplate(r) || values["template"] != "" {
		return
	}
	// A Dockerfile next to pilum.yaml is used when template is unset.
	if _, err := os.Stat("Dockerfile"); err == nil {
		output.Dimmed("Using the existing Dockerfile")
		return
	}

	name := language
	path := filepath.Join("_templates", name)

	if _, err := os.Stat(path); err == nil {
		values["template"] = name
		output.Dimmed("Using existing _templates/%s", name)
		return
	}

	content, ok := examples.DockerfileFor(language)
	if !ok {
		output.Warning("No example Dockerfile for language '%s' - add a Dockerfile next to pilum.yaml, or create _templates/<name> and set 'template' in pilum.yaml", language)
		return
	}

	if err := os.MkdirAll("_templates", 0750); err != nil {
		output.Warning("Could not create _templates/: %s", err)
		return
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		output.Warning("Could not write %s: %s", path, err)
		return
	}

	values["template"] = name
	output.Success("Created %s (edit it to match your service)", path)
}

func promptForFields(reader *bufio.Reader, fields []recipe.Field, values map[string]string, required bool) error {
	for _, field := range fields {
		// Skip if we already have this field (e.g., "name" is always prompted first)
		if _, ok := values[field.Name]; ok {
			continue
		}

		promptText := field.Name
		if field.Description != "" {
			promptText = fmt.Sprintf("%s (%s)", field.Name, field.Description)
		}

		value, err := prompt(reader, promptText, field.Default)
		if err != nil {
			return err
		}

		// For required fields, ensure a value is provided
		if required && value == "" && field.Default == "" {
			return errors.New("field '%s' is required", field.Name)
		}

		// Only store non-empty values for optional fields
		if value != "" {
			values[field.Name] = value
		}
	}
	return nil
}

func prompt(reader *bufio.Reader, label, defaultVal string) (string, error) {
	if defaultVal != "" {
		fmt.Printf("  %s [%s]: ", label, defaultVal)
	} else {
		fmt.Printf("  %s: ", label)
	}

	input, err := reader.ReadString('\n')
	if err != nil {
		return "", errors.Wrap(err, "failed to read input")
	}

	input = strings.TrimSpace(input)
	if input == "" {
		return defaultVal, nil
	}
	return input, nil
}

// findRecipeByKey finds the recipe the generated pilum.yaml will deploy
// with, using the same lookup as the pipeline.
func findRecipeByKey(recipes []recipe.Info, provider, service string) *recipe.Recipe {
	svc := serviceinfo.ServiceInfo{Provider: provider}
	if service != "" {
		svc.Type = provider + "-" + service
	}

	rec, ok := recipe.NewIndex(recipes).Find(&svc)
	if !ok {
		return nil
	}

	return &rec
}

// fieldTypes maps each recipe field to its declared type, so the generated
// YAML can quote strings that would otherwise parse as numbers.
func fieldTypes(rec *recipe.Recipe) map[string]string {
	types := make(map[string]string)
	if rec == nil {
		return types
	}

	for _, field := range rec.GetRequiredFields() {
		types[field.Name] = field.Type
	}
	for _, field := range rec.GetOptionalFields() {
		types[field.Name] = field.Type
	}

	return types
}

// yamlValue quotes values of string fields, so `cpu: "1"` stays a string
// instead of parsing as a number. Other values are written as-is.
func yamlValue(value, fieldType string) string {
	if fieldType == "string" {
		return strconv.Quote(value)
	}

	return value
}

func mustGetwd() string {
	dir, err := os.Getwd()
	if err != nil {
		return "my-service"
	}
	return dir
}

// recipeFieldKeys maps recipe fields that stand for a choice of keys to the
// key init writes.
var recipeFieldKeys = map[string]string{
	"aws.account":        "aws.account_id",
	"cloudflare.account": "cloudflare.account_id",
	"mig.location":       "mig.zone",
}

// buildDefaults returns the build settings to write. A recipe that lists
// build.cmd without a default doesn't need a build (wrangler bundles a Worker
// itself), so the language's usual command and env vars are left out: the
// command may not exist in the project, and NODE_ENV=production makes npm
// skip devDependencies, where wrangler is.
func buildDefaults(r *recipe.Recipe, buildConfig *templates.BuildConfig, values map[string]string) *templates.BuildConfig {
	if r == nil {
		return buildConfig
	}
	for _, field := range r.GetOptionalFields() {
		if field.Name == "build.cmd" && field.Default == "" {
			return &templates.BuildConfig{Language: buildConfig.Language, Version: buildConfig.Version, Cmd: values["build.cmd"]}
		}
	}
	return buildConfig
}

func generateServiceYAML(provider, service string, values, types map[string]string, buildConfig *templates.BuildConfig) string {
	var sb strings.Builder
	if types == nil {
		types = map[string]string{}
	}

	// Header
	sb.WriteString("# Service configuration for Pilum\n")
	sb.WriteString("# See: https://github.com/sid-technologies/pilum\n\n")

	// Core fields
	fmt.Fprintf(&sb, "name: %s\n", values["name"])
	fmt.Fprintf(&sb, "provider: %s\n", provider)
	if service != "" {
		fmt.Fprintf(&sb, "type: %s-%s\n", provider, service)
	}

	// Group values by section (nested keys like "cloud_run.min_instances")
	topLevel := make(map[string]string)
	nested := make(map[string]map[string]string)

	for key, value := range values {
		if key == "name" {
			continue // Already written
		}

		realKey, virtual := recipeFieldKeys[key]
		if virtual {
			types[realKey] = types[key]
			key = realKey
		}

		if strings.Contains(key, ".") {
			parts := strings.SplitN(key, ".", 2)
			section := parts[0]
			field := parts[1]
			if nested[section] == nil {
				nested[section] = make(map[string]string)
			}
			nested[section][field] = value
		} else {
			topLevel[key] = value
		}
	}

	// Write top-level fields
	for key, value := range topLevel {
		fmt.Fprintf(&sb, "%s: %s\n", key, yamlValue(value, types[key]))
	}

	// Write build configuration
	sb.WriteString("\n# Build configuration\n")
	sb.WriteString("build:\n")
	fmt.Fprintf(&sb, "  language: %s\n", buildConfig.Language)
	fmt.Fprintf(&sb, "  version: \"%s\"\n", buildConfig.Version)
	if buildConfig.Cmd != "" {
		fmt.Fprintf(&sb, "  cmd: \"%s\"\n", buildConfig.Cmd)
	}

	if len(buildConfig.EnvVars) > 0 {
		sb.WriteString("  env_vars:\n")
		for k, v := range buildConfig.EnvVars {
			fmt.Fprintf(&sb, "    %s: \"%s\"\n", k, v)
		}
	}

	if len(buildConfig.Flags) > 0 {
		sb.WriteString("  flags:\n")
		for k, v := range buildConfig.Flags {
			fmt.Fprintf(&sb, "    %s:\n", k)
			switch val := v.(type) {
			case []any:
				for _, item := range val {
					fmt.Fprintf(&sb, "      - \"%v\"\n", item)
				}
			case string:
				fmt.Fprintf(&sb, "      - \"%s\"\n", val)
			default:
				// Flags are written as a string or a list; skip anything else.
			}
		}
	}

	// Recipe fields under build (e.g. output_dir) join the block above; a
	// second build: key would make the file invalid YAML.
	for key, value := range nested["build"] {
		if key == "language" || key == "version" || key == "cmd" {
			continue
		}
		fmt.Fprintf(&sb, "  %s: %s\n", key, yamlValue(value, types["build."+key]))
	}
	delete(nested, "build")

	// Write nested sections (e.g., cloud_run, homebrew, lambda)
	for section, fields := range nested {
		fmt.Fprintf(&sb, "\n# %s configuration\n", section)
		fmt.Fprintf(&sb, "%s:\n", section)
		for key, value := range fields {
			fmt.Fprintf(&sb, "  %s: %s\n", key, yamlValue(value, types[section+"."+key]))
		}
	}

	return sb.String()
}

// nolint: gochecknoinits // Standard Cobra pattern for initializing commands
func init() {
	rootCmd.AddCommand(InitCmd())
}
