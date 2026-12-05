//nolint:revive // types is a common package name for shared type definitions
package types

import "time"

// TaskResult holds the result of a service task execution.
type TaskResult struct {
	ServiceName string
	StepName    string
	Success     bool
	// Skipped is a service that didn't run its remaining steps because a
	// dependency failed or --fail-fast stopped the run. Success is false.
	Skipped  bool
	Duration time.Duration
	Error    error
}

// DryRunEntry represents a single dry-run step for JSON output.
type DryRunEntry struct {
	Service string `json:"service"`
	Step    string `json:"step"`
	Command string `json:"command"`
	Wave    int    `json:"wave,omitempty"`
}

// PipelineOptions configures the pipeline.
type PipelineOptions struct {
	Tag          string
	Registry     string // Docker registry prefix (overrides pilum.yaml)
	TemplatePath string // Default template path for services that don't specify one
	Debug        bool
	Timeout      int
	TimeoutSet   bool // --timeout was given, so it beats a step's timeout
	Retries      int
	RetriesSet   bool // --retries was given, so it beats a step's default_retries
	DryRun       bool
	MaxWorkers   int
	MaxSteps     int      // Maximum number of steps to run (0 = all)
	ExcludeTags  []string // Exclude steps with these tags (e.g., "deploy")
	OnlyTags     []string // Only run steps with these tags (e.g., "deploy")
	// TagsImplied marks OnlyTags/ExcludeTags as the command's own defaults
	// (build, push, publish) rather than flags the user typed. A filter the
	// user typed that selects nothing is an error; a command default that
	// selects nothing just means there is nothing for that command to do.
	TagsImplied bool
	NoDeps      bool // Disable wave-based deployment ordering
	FailFast    bool // Stop every service at the first failure
	NoWarm      bool // Skip the build.warm phase
}
