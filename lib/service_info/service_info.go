package serviceinfo

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/sid-technologies/pilum/lib/configutil"
	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/schemas"
)

type EnvVars struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
}

type Secrets struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
}

type BuildFlag struct {
	Name   string   `yaml:"name"`   // e.g., "ldflags", "gcflags"
	Values []string `yaml:"values"` // e.g., ["-s", "-w"]
}

// Arg renders the flag as build commands pass it: -name='v1 v2'.
func (f BuildFlag) Arg() string {
	return fmt.Sprintf("-%s='%s'", f.Name, strings.Join(f.Values, " "))
}

// FlagArgs renders build.flags for the build command. Cargo takes GNU-style
// options (--target), which a single dash would break; the Go toolchain
// takes -ldflags.
func (bc BuildConfig) FlagArgs() []string {
	var args []string
	for _, flag := range bc.Flags {
		if len(flag.Values) == 0 {
			continue
		}
		arg := flag.Arg()
		if strings.EqualFold(strings.TrimSpace(bc.Language), "rust") {
			arg = "-" + arg
		}
		args = append(args, arg)
	}
	return args
}

type BuildResources struct {
	Memory int `yaml:"memory"` // Estimated build memory in MB (0 = use language default)
	CPU    int `yaml:"cpu"`    // Estimated CPU cores needed (0 = 1)
}

type BuildConfig struct {
	Language   string         `yaml:"language"`
	Version    string         `yaml:"version"`
	Cmd        string         `yaml:"cmd"`
	EnvVars    []EnvVars      `yaml:"env_vars"`
	Flags      []BuildFlag    `yaml:"flags"`
	VersionVar string         `yaml:"version_var"` // Go variable path for version injection (e.g., "main.version")
	Resources  BuildResources `yaml:"resources"`

	// Warm fills the language's shared build cache once per run, before the
	// per-service builds start. Services with the same Warm, WarmDir and build
	// env share a single run. Unset, Pilum warms automatically when it
	// recognizes the toolchain; `warm: false` opts out.
	Warm         string `yaml:"warm"`
	WarmDir      string `yaml:"warm_dir"` // relative to the project root; default is the root
	WarmDisabled bool   `yaml:"-"`

	// Platform is the image platform docker builds for. Empty means
	// linux/amd64, which Cloud Run and most VMs run, whatever machine runs
	// Pilum.
	Platform string `yaml:"platform"`
	// DockerCache keeps the image's layer cache in its registry
	// (<image>:buildcache), so a fresh CI runner reuses unchanged layers.
	// Needs a buildx builder that can export cache (docker-container
	// driver, e.g. docker/setup-buildx-action).
	DockerCache bool `yaml:"docker_cache"`
	// DockerCacheSet is true when pilum.yaml sets docker_cache, so a
	// project-wide default in .pilum.yml doesn't override it.
	DockerCacheSet bool `yaml:"-"`
}

type RuntimeConfig struct {
	Service string `yaml:"service"`
}

// Probe is an HTTP GET readiness/startup probe.
type Probe struct {
	Path                string `yaml:"path"`
	Port                int    `yaml:"port"`
	InitialDelaySeconds int    `yaml:"initial_delay_seconds"`
	PeriodSeconds       int    `yaml:"period_seconds"`
	TimeoutSeconds      int    `yaml:"timeout_seconds"`
	FailureThreshold    int    `yaml:"failure_threshold"`
}

// Sidecar is an auxiliary container co-deployed with the ingress container.
// Cloud Run sidecars share the network namespace with the ingress container.
type Sidecar struct {
	Name         string    `yaml:"name"`
	Image        string    `yaml:"image"`
	Port         int       `yaml:"port"`
	Memory       string    `yaml:"memory"`
	CPU          string    `yaml:"cpu"`
	EnvVars      []EnvVars `yaml:"env_vars"`
	Secrets      []Secrets `yaml:"secrets"`
	Args         []string  `yaml:"args"`
	Command      []string  `yaml:"command"`
	DependsOn    []string  `yaml:"depends_on"`
	StartupProbe *Probe    `yaml:"startup_probe"`
}

type ServiceInfo struct {
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	Type          string         `yaml:"-"`
	Template      string         `yaml:"template"`
	Path          string         `yaml:"-"`
	Config        map[string]any `yaml:"-"`
	BuildConfig   BuildConfig    `yaml:"build"`
	Runtime       RuntimeConfig  `yaml:"runtime"`
	EnvVars       []EnvVars      `yaml:"env_vars"`
	Secrets       []Secrets      `yaml:"secrets"`
	Region        string         `yaml:"region"`
	Regions       []string       `yaml:"regions"`
	IsMultiRegion bool           `yaml:"-"`
	Project       string         `yaml:"project"`
	License       string         `yaml:"license"`
	Provider      string         `yaml:"provider"`
	RegistryName  string         `yaml:"registry_name"`
	DependsOn     []string       `yaml:"depends_on"`
	// Watch lists extra paths (relative to where pilum runs) whose changes
	// count as this service's for --only-changed, e.g. a shared package
	// Pilum can't trace on its own.
	Watch    []string  `yaml:"watch"`
	Sidecars []Sidecar `yaml:"sidecars"`

	// ImageName + Version are used by gcp-artifact-registry-image to override
	// the defaults derived from Name. Ignored by deploy-only types.
	ImageName string `yaml:"image_name"`
	Version   string `yaml:"version"`

	// Image is the pre-built image ref for gcp-cloud-run-from-image deploys,
	// or the repository (no tag) that gcp-mig-container builds and pushes to.
	Image string `yaml:"image"`

	// configProblems are values pilum.yaml has but Pilum couldn't read.
	// Validate reports them so a deploy stops before it sends a command
	// built without them.
	configProblems []string

	// SchemaProblems are the places pilum.yaml doesn't match the schema,
	// such as an unknown key inside cloud_run. Discovery fills them in;
	// check reports them and other commands warn.
	SchemaProblems []schemas.Problem `yaml:"-"`
}

// DisplayName returns the service name with region suffix for multi-region deployments.
func (s *ServiceInfo) DisplayName() string {
	if s.IsMultiRegion && s.Region != "" {
		return s.Name + " (" + s.Region + ")"
	}
	return s.Name
}

// RecipeKey returns the recipe lookup key for this service.
// This matches the format used to index recipes: "provider-service" or just "provider".
// It uses the Type field (from "type" in config) which contains the full key.
func (s *ServiceInfo) RecipeKey() string {
	if s.Type != "" {
		return s.Type
	}
	return s.Provider
}

func (s *ServiceInfo) Validate() error {
	// Minimal base validation - provider-specific validation is done by recipes
	if s.Name == "" {
		return errors.New("missing required field: name")
	}
	// A type the provider can't be inferred from (often a typo) is left to
	// the recipe lookup, which names the closest recipe.
	if s.Provider == "" && s.Type == "" {
		return errors.New("missing required field: provider")
	}
	if len(s.configProblems) > 0 {
		return errors.New("invalid config: %s", strings.Join(s.configProblems, "; "))
	}
	return nil
}

func NewServiceInfo(config map[string]any, path string) *ServiceInfo {
	rt := configutil.MapFromAny(config["runtime"])
	runtime := RuntimeConfig{}

	if rt["service"] != nil {
		if svc, ok := rt["service"].(string); ok {
			runtime.Service = svc
		}
	}

	var problems []string

	envVars, envProblems := mergeEnvVarSources(config)
	problems = append(problems, envProblems...)

	secrets, secretProblems := configutil.StringMap(config["secrets"])
	problems = append(problems, prefixProblems("secrets", secretProblems)...)

	var secretVars []Secrets
	for k, v := range secrets {
		secretVars = append(secretVars, Secrets{Name: k, Value: v})
	}

	buildConfig, buildProblems := parseBuildConfig(config)
	problems = append(problems, buildProblems...)

	serviceType := configutil.GetString(config, "type", "")
	template := configutil.GetString(config, "template", "")

	provider := configutil.GetString(config, "provider", "")
	if provider == "" {
		switch serviceType {
		case "gcp-cloud-run", "gcp-cloud-run-job", "gcp-artifact-registry-image", "gcp-cloud-run-from-image", "gcp-mig-container", "gcp":
			provider = "gcp"
		case "aws-lambda", "aws-lambda-image", "aws-lambda-sam", "aws-ecr-image", "aws-ecs", "aws":
			provider = "aws"
		case "azure-container-apps", "azure":
			provider = "azure"
		case "homebrew":
			provider = "homebrew"
		case "npm":
			provider = "npm"
		case "cloudflare-pages", "cloudflare-workers", "cloudflare":
			provider = "cloudflare"
		default:
		}
	}

	sidecars, sidecarProblems := parseSidecars(config)
	problems = append(problems, sidecarProblems...)

	if provider == "aws" {
		problems = append(problems, awsAccountProblems(config)...)
	}

	return &ServiceInfo{
		Name:         configutil.GetString(config, "name", ""),
		Description:  configutil.GetString(config, "description", ""),
		Type:         serviceType,
		Template:     template,
		Path:         path,
		Config:       config,
		BuildConfig:  buildConfig,
		Runtime:      runtime,
		Region:       configutil.GetString(config, "region", ""),
		Regions:      configutil.GetStringSlice(config, "regions"),
		Project:      configutil.GetString(config, "project", ""),
		License:      configutil.GetString(config, "license", ""),
		Provider:     provider,
		RegistryName: configutil.GetString(config, "registry_name", ""),
		DependsOn:    configutil.GetStringSlice(config, "depends_on"),
		Watch:        configutil.GetStringSlice(config, "watch"),
		EnvVars:      envVars,
		Secrets:      secretVars,
		Sidecars:     sidecars,
		ImageName:    configutil.GetString(config, "image_name", ""),
		Version:      configutil.GetString(config, "version", ""),
		Image:        configutil.GetString(config, "image", ""),

		configProblems: problems,
	}
}

var awsAccountID = regexp.MustCompile(`^[0-9]{12}$`)

// awsAccountProblems checks the account ID that ECR image names are built
// from. Unquoted, YAML reads 012345678901 as a number and drops the zero,
// which would push to someone else's registry name.
func awsAccountProblems(config map[string]any) []string {
	var problems []string
	fields := []struct {
		name  string
		value string
	}{
		{"aws.account_id", configutil.GetString(configutil.MapFromAny(config["aws"]), "account_id", "")},
		{"registry_name", configutil.GetString(config, "registry_name", "")},
	}
	for _, f := range fields {
		if f.value != "" && !awsAccountID.MatchString(f.value) {
			problems = append(problems, fmt.Sprintf("%s: %q is not a 12-digit AWS account ID (quote it so YAML keeps leading zeros)", f.name, f.value))
		}
	}
	return problems
}

func prefixProblems(field string, problems []string) []string {
	prefixed := make([]string, 0, len(problems))
	for _, p := range problems {
		prefixed = append(prefixed, field+": "+p)
	}

	return prefixed
}

// mergeEnvVarSources merges top-level env_vars with target-specific nested
// blocks (cloud_run.env_vars, mig.env_vars, etc.). Top-level wins on key conflicts.
func mergeEnvVarSources(config map[string]any) ([]EnvVars, []string) {
	merged := make(map[string]string)
	var problems []string

	for _, nestedKey := range []string{"cloud_run", "container_app", "lambda", "mig"} {
		nested := configutil.MapFromAny(config[nestedKey])
		vars, varProblems := configutil.StringMap(nested["env_vars"])
		problems = append(problems, prefixProblems(nestedKey+".env_vars", varProblems)...)

		for k, v := range vars {
			merged[k] = v
		}
	}

	vars, varProblems := configutil.StringMap(config["env_vars"])
	problems = append(problems, prefixProblems("env_vars", varProblems)...)

	for k, v := range vars {
		merged[k] = v
	}

	if len(merged) == 0 {
		return nil, problems
	}

	envVars := make([]EnvVars, 0, len(merged))
	for k, v := range merged {
		envVars = append(envVars, EnvVars{Name: k, Value: v})
	}

	return envVars, problems
}

func parseSidecars(config map[string]any) ([]Sidecar, []string) {
	raw, ok := config["sidecars"].([]any)
	if !ok || len(raw) == 0 {
		return nil, nil
	}

	sidecars := make([]Sidecar, 0, len(raw))
	var problems []string

	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}

		sidecar, sidecarProblems := parseSidecar(entry)
		sidecars = append(sidecars, sidecar)
		problems = append(problems, sidecarProblems...)
	}

	return sidecars, problems
}

func parseSidecar(entry map[string]any) (Sidecar, []string) {
	s := Sidecar{
		Name:      configutil.GetString(entry, "name", ""),
		Image:     configutil.GetString(entry, "image", ""),
		Port:      configutil.GetInt(entry, "port", 0),
		Memory:    configutil.GetString(entry, "memory", ""),
		CPU:       configutil.GetString(entry, "cpu", ""),
		Args:      configutil.GetStringSlice(entry, "args"),
		Command:   configutil.GetStringSlice(entry, "command"),
		DependsOn: configutil.GetStringSlice(entry, "depends_on"),
	}

	field := "sidecars." + s.Name

	envVars, envProblems := configutil.StringMap(entry["env_vars"])
	problems := prefixProblems(field+".env_vars", envProblems)
	for k, v := range envVars {
		s.EnvVars = append(s.EnvVars, EnvVars{Name: k, Value: v})
	}

	secrets, secretProblems := configutil.StringMap(entry["secrets"])
	problems = append(problems, prefixProblems(field+".secrets", secretProblems)...)
	for k, v := range secrets {
		s.Secrets = append(s.Secrets, Secrets{Name: k, Value: v})
	}

	probeMap := configutil.MapFromAny(entry["startup_probe"])
	if len(probeMap) > 0 {
		s.StartupProbe = &Probe{
			Path:                configutil.GetString(probeMap, "path", ""),
			Port:                configutil.GetInt(probeMap, "port", 0),
			InitialDelaySeconds: configutil.GetInt(probeMap, "initial_delay_seconds", 0),
			PeriodSeconds:       configutil.GetInt(probeMap, "period_seconds", 0),
			TimeoutSeconds:      configutil.GetInt(probeMap, "timeout_seconds", 0),
			FailureThreshold:    configutil.GetInt(probeMap, "failure_threshold", 0),
		}
	}

	return s, problems
}

// ExpandMultiRegion expands a service with multiple regions into separate ServiceInfo instances.
// If the service has a Regions array, it creates one instance per region.
// If the service only has a single Region, it returns the original service unchanged.
func ExpandMultiRegion(svc ServiceInfo) []ServiceInfo {
	// If no regions array, return as-is
	if len(svc.Regions) == 0 {
		return []ServiceInfo{svc}
	}

	// Expand into multiple services, one per region
	expanded := make([]ServiceInfo, 0, len(svc.Regions))
	for _, region := range svc.Regions {
		instance := svc          // copy
		instance.Region = region // set specific region
		instance.Regions = nil   // clear regions array
		instance.IsMultiRegion = true
		expanded = append(expanded, instance)
	}

	return expanded
}

func parseBuildConfig(config map[string]any) (BuildConfig, []string) {
	buildMap := configutil.MapFromAny(config["build"])
	if len(buildMap) == 0 {
		return BuildConfig{}, nil
	}

	// Parse resources
	resources := BuildResources{}
	resMap := configutil.MapFromAny(buildMap["resources"])
	if len(resMap) > 0 {
		resources.Memory = configutil.GetInt(resMap, "memory", 0)
		resources.CPU = configutil.GetInt(resMap, "cpu", 0)
	}

	bc := BuildConfig{
		Language:   configutil.GetString(buildMap, "language", ""),
		Version:    configutil.GetString(buildMap, "version", ""),
		Cmd:        configutil.GetString(buildMap, "cmd", ""),
		WarmDir:    configutil.GetString(buildMap, "warm_dir", ""),
		VersionVar: configutil.GetString(buildMap, "version_var", ""),
		Resources:  resources,

		Platform:    configutil.GetString(buildMap, "platform", ""),
		DockerCache: configutil.GetBool(buildMap, "docker_cache", false),
	}
	_, bc.DockerCacheSet = buildMap["docker_cache"]

	// warm is a command, or false to opt out of automatic warming.
	switch warm := buildMap["warm"].(type) {
	case string:
		bc.Warm = warm
	case bool:
		bc.WarmDisabled = !warm
	default:
	}

	// Parse build env vars
	buildEnvVars, envProblems := configutil.StringMap(buildMap["env_vars"])
	problems := prefixProblems("build.env_vars", envProblems)
	for k, v := range buildEnvVars {
		bc.EnvVars = append(bc.EnvVars, EnvVars{Name: k, Value: v})
	}
	// Map order is random; sorted env vars keep commands, and cache keys, stable.
	slices.SortFunc(bc.EnvVars, func(a, b EnvVars) int { return strings.Compare(a.Name, b.Name) })

	// Parse build flags (e.g., ldflags: ["-s", "-w"])
	flagsMap := configutil.MapFromAny(buildMap["flags"])
	for flagName, flagVal := range flagsMap {
		var values []string
		switch v := flagVal.(type) {
		case []any:
			for _, item := range v {
				s, ok := item.(string)
				if !ok {
					problems = append(problems, fmt.Sprintf("build.flags.%s: values must be strings; quote %v", flagName, item))
					continue
				}
				values = append(values, s)
			}
		case []string:
			values = v
		case string:
			values = []string{v}
		default:
			problems = append(problems, fmt.Sprintf("build.flags.%s must be a string or a list of strings", flagName))
		}
		if len(values) > 0 {
			bc.Flags = append(bc.Flags, BuildFlag{Name: flagName, Values: values})
		}
	}
	// Map order is random; sorted flags keep commands, and cache keys, stable.
	slices.SortFunc(bc.Flags, func(a, b BuildFlag) int { return strings.Compare(a.Name, b.Name) })

	return bc, problems
}
