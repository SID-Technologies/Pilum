package cmd

import (
	"os"
	"strings"

	"github.com/sid-technologies/pilum/lib/errors"
	"github.com/sid-technologies/pilum/lib/exitcodes"
	"github.com/sid-technologies/pilum/lib/output"
	"github.com/sid-technologies/pilum/lib/telemetry"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var configFile string

// Output mode flags
var (
	verboseFlag     bool
	quietFlag       bool
	jsonFlag        bool
	noGitIgnoreFlag bool
	noColorFlag     bool
)

// version is set at build time via ldflags:
// go build -ldflags="-X github.com/sid-technologies/pilum/cmd.version=v1.0.0"
var version = "dev"

// rootCmd represents the base command when called without any subcommands.
var rootCmd = &cobra.Command{
	Use:   "pilum",
	Short: "Cloud-agnostic deployment CLI",
	Long: `Pilum - Define once, deploy anywhere.

A cloud-agnostic deployment CLI that lets you define a service once
and deploy it to any cloud provider (AWS, GCP, Azure).

Define your service in a pilum.yaml file, specify the target provider,
and Pilum handles the build, containerization, and deployment.

Getting started:

  pilum init                       Create a pilum.yaml for your service
  pilum check                      Validate your configuration
  pilum deploy --tag=v1.0.0        Build, push, and deploy

Explore:

  pilum recipes                    List all supported providers
  pilum recipes <name>             Show required fields, options, and steps
  pilum build --help               Build examples by language (Go, Node, Python, Rust)

Pipeline commands:

  deploy    Full pipeline: build → push → deploy (use this by default)
  build     Build step only
  publish   Build + push (no deploy)
  push      Push images to registry only`,
}

func Execute() {
	askTelemetryOnFirstRun()
	err := rootCmd.Execute()
	// Opt-in only; sends nothing unless the user turned telemetry on, and
	// gives up after a second so it never delays or changes the exit.
	telemetry.Flush(version, err)
	if err != nil {
		output.Error("%s", err.Error())
		//nolint: revive // standard practice to use os.Exit in main package
		os.Exit(exitcodes.CodeFrom(err))
	}
}

// nolint: gochecknoinits // Standard Cobra pattern for initializing commands
func init() {
	cobra.OnInitialize(initConfig, initOutputMode)
	// Execute prints a command's error, once. Cobra would print it again,
	// followed by the usage of the failed command (for a step failure, a
	// hidden step command's flags the user never typed).
	rootCmd.SilenceErrors = true
	rootCmd.SilenceUsage = true
	rootCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return errors.Wrap(err, "run '%s --help' for usage", cmd.CommandPath())
	})
	rootCmd.Version = version
	rootCmd.SetVersionTemplate("pilum {{ .Version }}\n")
	defaultHelpFunc := rootCmd.HelpFunc()
	rootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if cmd.Parent() == nil {
			// --help returns before cobra's initializers run, so apply
			// --no-color here too.
			initOutputMode()
			banner := output.PrintBanner(version)
			output.Print(banner)
		}
		defaultHelpFunc(cmd, args)
	})

	// Add persistent flags for output mode
	rootCmd.PersistentFlags().BoolVarP(&verboseFlag, "verbose", "v", false, "Stream command output in real-time")
	rootCmd.PersistentFlags().BoolVarP(&quietFlag, "quiet", "q", false, "Minimal output (CI-friendly)")
	rootCmd.PersistentFlags().BoolVar(&jsonFlag, "json", false, "Output as JSON for scripting")
	rootCmd.PersistentFlags().BoolVar(&noGitIgnoreFlag, "no-gitignore", false, "Don't read .gitignore for ignore patterns")
	rootCmd.PersistentFlags().BoolVar(&noColorFlag, "no-color", false,
		"Disable colored output (also NO_COLOR or PILUM_NO_COLOR; off by default when output isn't a terminal)")

	// Mark flags as mutually exclusive
	rootCmd.MarkFlagsMutuallyExclusive("verbose", "quiet", "json")
}

// initOutputMode sets the global output mode and color override from flags.
func initOutputMode() {
	// PILUM_NO_COLOR reaches here through viper's PILUM_ prefix (initConfig).
	if noColorFlag || viper.GetBool("no-color") {
		output.SetColorMode(output.ColorNever)
	} else {
		output.SetColorMode(output.ColorAuto)
	}

	switch {
	case verboseFlag:
		output.SetMode(output.ModeVerbose)
	case quietFlag:
		output.SetMode(output.ModeQuiet)
	case jsonFlag:
		output.SetMode(output.ModeJSON)
	default:
		output.SetMode(output.ModeNormal)
	}
}

func initConfig() {
	configFile = ".pilum.yml"
	viper.SetConfigType("yaml")
	viper.SetConfigFile(configFile)

	// Only PILUM_-prefixed variables set flags (PILUM_TAG, PILUM_DRY_RUN).
	// Unprefixed, any TAG, ENV or DEBUG in a CI environment silently became
	// a flag value.
	viper.SetEnvPrefix("PILUM")
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	viper.AutomaticEnv()

	if err := viper.ReadInConfig(); err == nil {
		output.Debugf("Using configuration file: %s", viper.ConfigFileUsed())
	}
}

// NoGitIgnore returns whether the --no-gitignore flag is set.
func NoGitIgnore() bool {
	return noGitIgnoreFlag
}
