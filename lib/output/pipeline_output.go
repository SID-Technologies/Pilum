package output

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sid-technologies/pilum/lib/types"
)

// Color aliases using semantic colors.
const (
	colorReset   = Reset
	colorError   = ErrorColor
	colorSuccess = SuccessColor
	colorWarning = WarningColor
	colorPrimary = Primary
	colorMuted   = Muted
	colorBold    = Bold
	colorInfo    = InfoColor
)

// Symbol aliases.
const (
	symbolRunning = SymbolInfo
	symbolSuccess = SymbolSuccess
	symbolWarning = SymbolWarning
	symbolFailure = SymbolFailure
	symbolSkipped = SymbolSkipped
	symbolDryRun  = SymbolDryRun
)

// PipelineOutput handles formatted CLI output for the orchestrator.
type PipelineOutput struct {
	mu           sync.Mutex
	MaxNameLen   int
	useColors    bool
	serviceState map[string]string // tracks current state of each service

	// Dependencies declared by a selected service but absent from this run.
	// Recorded up front, reported in the summary: a notice printed before the
	// deploy scrolls away behind progress output, and the last thing on screen
	// ends up being an unqualified success line.
	unbuiltDeps []UnbuiltDependency
}

// UnbuiltDependency is a dependency that was not part of the run, and so was
// neither built nor updated.
type UnbuiltDependency struct {
	Service    string `json:"service"`
	Dependency string `json:"dependency"`
}

// NewPipelineOutput creates a new pipeline output manager.
func NewPipelineOutput() *PipelineOutput {
	return &PipelineOutput{
		useColors:    true,
		serviceState: make(map[string]string),
	}
}

// SetMaxNameLength sets the maximum service name length for alignment.
// NoteUnbuiltDependency records a dependency excluded from this run so the
// summary can report it.
func (o *PipelineOutput) NoteUnbuiltDependency(service, dependency string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.unbuiltDeps = append(o.unbuiltDeps, UnbuiltDependency{Service: service, Dependency: dependency})
}

func (o *PipelineOutput) SetMaxNameLength(length int) {
	o.MaxNameLen = length
}

// PrintHeader prints the main deployment header.
func (o *PipelineOutput) PrintHeader(message string) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	Println()
	Printf("%s%s%s\n", colorBold, message, colorReset)
	Println()
}

// rule is a header line n characters wide. "━" is three bytes, so a byte
// slice of a longer rule would cut a character in half.
func rule(n int) string {
	return strings.Repeat("━", n)
}

// PrintStepHeader prints a step header with separator.
func (o *PipelineOutput) PrintStepHeader(stepNum, totalSteps int, stepName string) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	Printf("\n%s%s Step %d/%d: %s %s%s\n", colorPrimary, rule(3), stepNum, totalSteps, stepName, rule(40), colorReset)
}

// PrintPhaseHeader prints the header of a phase that runs outside the
// numbered steps, such as warming build caches.
func (o *PipelineOutput) PrintPhaseHeader(name string) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	Printf("\n%s%s %s %s%s\n", colorPrimary, rule(3), name, rule(40), colorReset)
}

// PrintRunning prints a running status for a service.
func (o *PipelineOutput) PrintRunning(serviceName, stepName string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.serviceState[serviceName] = "running"
	if IsQuiet() || IsJSON() {
		return
	}
	padded := o.padName(serviceName)
	Printf("  %s%s%s %s %s%s%s\n",
		colorWarning, symbolRunning, colorReset,
		padded,
		colorMuted, stepName, colorReset)
}

// PrintSuccess prints a success status for a service.
func (o *PipelineOutput) PrintSuccess(serviceName string, duration time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.serviceState[serviceName] = "success"
	if IsQuiet() || IsJSON() {
		return
	}
	padded := o.padName(serviceName)
	Printf("  %s%s%s %s %s(%s)%s\n",
		colorSuccess, symbolSuccess, colorReset,
		padded,
		colorMuted, FormatDuration(duration), colorReset)
}

// PrintFailure prints a failure status for a service.
func (o *PipelineOutput) PrintFailure(serviceName string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.serviceState[serviceName] = "failed"
	if IsQuiet() || IsJSON() {
		return
	}
	padded := o.padName(serviceName)
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	Printf("  %s%s%s %s %sfailed: %s%s\n",
		colorError, symbolFailure, colorReset,
		padded,
		colorError, errMsg, colorReset)
}

// PrintSkipped prints a skipped status for a service.
func (o *PipelineOutput) PrintSkipped(serviceName, reason string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.serviceState[serviceName] = "skipped"
	if IsQuiet() || IsJSON() {
		return
	}
	padded := o.padName(serviceName)
	Printf("  %s%s%s %s %s(%s)%s\n",
		colorMuted, symbolSkipped, colorReset,
		padded,
		colorMuted, reason, colorReset)
}

// PrintDryRun prints a dry-run preview for a service.
func (o *PipelineOutput) PrintDryRun(serviceName, stepName string, command any) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	padded := o.padName(serviceName)
	cmdStr := FormatCommand(command)
	Printf("  %s%s%s %s %s%s%s\n",
		colorInfo, symbolDryRun, colorReset,
		padded,
		colorMuted, stepName, colorReset)
	if cmdStr != "" {
		Printf("      %s→ %s%s\n", colorMuted, cmdStr, colorReset)
	}
}

// PrintWaveHeader prints a wave sub-header within a step.
func (o *PipelineOutput) PrintWaveHeader(waveNum, totalWaves int) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	Printf("  %sWave %d/%d:%s\n", colorMuted, waveNum, totalWaves, colorReset)
}

// PrintSkippedDependency prints a service skipped because a dependency
// failed or was itself skipped; why is "failed" or "was skipped".
func (o *PipelineOutput) PrintSkippedDependency(serviceName, dependency, why string) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.serviceState[serviceName] = "skipped"
	if IsQuiet() || IsJSON() {
		return
	}
	padded := o.padName(serviceName)
	Printf("  %s%s%s %s %s(dependency %s %s)%s\n",
		colorWarning, symbolSkipped, colorReset,
		padded,
		colorMuted, dependency, why, colorReset)
}

// PrintInfo prints an info message.
func (o *PipelineOutput) PrintInfo(message string) {
	if IsQuiet() || IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	Printf("  %s%s%s\n", colorMuted, message, colorReset)
}

// JSONResult represents the JSON output format.
type JSONResult struct {
	Success      bool           `json:"success"`
	TotalTime    string         `json:"total_time"`
	SuccessCount int            `json:"success_count"`
	FailedCount  int            `json:"failed_count"`
	SkippedCount int            `json:"skipped_count"`
	Results      []JSONTaskInfo `json:"results"`
	// Dependencies excluded from the run — present so automation can detect a
	// partial deploy instead of reading success_count and assuming a full one.
	UnbuiltDeps []UnbuiltDependency `json:"unbuilt_dependencies,omitempty"`
}

// JSONTaskInfo represents a single task result in JSON format.
type JSONTaskInfo struct {
	Service  string `json:"service"`
	Step     string `json:"step"`
	Success  bool   `json:"success"`
	Skipped  bool   `json:"skipped,omitempty"`
	Duration string `json:"duration"`
	Error    string `json:"error,omitempty"`
}

// PrintComplete prints the completion summary.
func (o *PipelineOutput) PrintComplete(results []types.TaskResult) {
	o.mu.Lock()
	defer o.mu.Unlock()

	// Each service's outcome: failed if any step failed, else skipped if it
	// didn't run its remaining steps (a dependency failed, --fail-fast),
	// else succeeded.
	const (
		statusOK = iota
		statusSkipped
		statusFailed
	)
	serviceStatus := make(map[string]int)
	var totalDuration time.Duration

	for _, r := range results {
		totalDuration += r.Duration
		status := statusOK
		switch {
		case r.Skipped:
			status = statusSkipped
		case !r.Success:
			status = statusFailed
		default:
		}
		serviceStatus[r.ServiceName] = max(serviceStatus[r.ServiceName], status)
	}

	successCount := 0
	var failedServices, skippedServices []string
	for name, status := range serviceStatus {
		switch status {
		case statusFailed:
			failedServices = append(failedServices, name)
		case statusSkipped:
			skippedServices = append(skippedServices, name)
		default:
			successCount++
		}
	}
	slices.Sort(failedServices)
	slices.Sort(skippedServices)
	failedCount := len(failedServices)
	skippedCount := len(skippedServices)
	totalCount := successCount + failedCount + skippedCount

	// JSON mode: output structured JSON
	if IsJSON() {
		jsonResults := make([]JSONTaskInfo, len(results))
		for i, r := range results {
			errStr := ""
			if r.Error != nil {
				errStr = r.Error.Error()
			}
			jsonResults[i] = JSONTaskInfo{
				Service:  r.ServiceName,
				Step:     r.StepName,
				Success:  r.Success,
				Skipped:  r.Skipped,
				Duration: FormatDuration(r.Duration),
				Error:    errStr,
			}
		}
		jsonOutput := JSONResult{
			Success:      failedCount == 0 && skippedCount == 0,
			TotalTime:    FormatDuration(totalDuration),
			SuccessCount: successCount,
			FailedCount:  failedCount,
			SkippedCount: skippedCount,
			Results:      jsonResults,
			UnbuiltDeps:  o.unbuiltDeps,
		}
		data, _ := json.MarshalIndent(jsonOutput, "", "  ")
		fmt.Println(string(data))
		return
	}

	// Quiet mode: just print a summary line
	if IsQuiet() {
		if len(o.unbuiltDeps) > 0 {
			Printf("SKIPPED: %d dependenc%s not part of this run (not built): %s\n",
				len(o.unbuiltDeps), plural(len(o.unbuiltDeps), "y", "ies"), o.unbuiltDepList())
		}

		switch {
		case failedCount == 0 && skippedCount == 0:
			Printf("OK: %d/%d services completed in %s\n",
				successCount, totalCount, FormatDuration(totalDuration))
		case failedCount == 0:
			Printf("INCOMPLETE: %d/%d services skipped (%s)\n",
				skippedCount, totalCount, strings.Join(skippedServices, ", "))
		default:
			Printf("FAILED: %d/%d services failed (%s)", failedCount, totalCount, strings.Join(failedServices, ", "))
			if skippedCount > 0 {
				Printf(", %d skipped (%s)", skippedCount, strings.Join(skippedServices, ", "))
			}
			Println()
		}
		return
	}

	// Normal/verbose mode: print full summary
	Println()
	Printf("%s%s Complete %s%s\n", colorPrimary, rule(3), rule(40), colorReset)

	if failedCount == 0 && skippedCount == 0 {
		Printf("  %s%s%s %d/%d services completed successfully\n",
			colorSuccess, symbolSuccess, colorReset,
			successCount, totalCount)
	} else {
		symbol, color := symbolFailure, colorError
		if failedCount == 0 {
			symbol, color = symbolWarning, colorWarning
		}
		Printf("  %s%s%s %d/%d services completed, %d failed, %d skipped\n",
			color, symbol, colorReset,
			successCount, totalCount, failedCount, skippedCount)
		if failedCount > 0 {
			Printf("     Failed:  %s\n", strings.Join(failedServices, ", "))
		}
		if skippedCount > 0 {
			Printf("     Skipped: %s\n", strings.Join(skippedServices, ", "))
		}
	}

	if len(o.unbuiltDeps) > 0 {
		Printf("  %s%s%s %d dependenc%s NOT built or updated (not part of this run):\n",
			colorWarning, symbolWarning, colorReset,
			len(o.unbuiltDeps), plural(len(o.unbuiltDeps), "y", "ies"))

		for _, d := range o.unbuiltDeps {
			Printf("     %s → %s\n", d.Service, d.Dependency)
		}

		Println("     Include them explicitly if you expected a fresh build.")
	}

	Printf("     Total time: %s\n", FormatDuration(totalDuration))
	Println()
}

// PrintDryRunComplete prints the summary of a dry run: what would run. A dry
// run executes nothing, so the deploy summary ("0/0 services completed
// successfully", "Total time: 0ms") read like a deploy that found nothing to
// do.
func (o *PipelineOutput) PrintDryRunComplete(services, steps int) {
	if IsJSON() {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()

	summary := fmt.Sprintf("%d service%s, %d step%s would run",
		services, plural(services, "", "s"), steps, plural(steps, "", "s"))

	if IsQuiet() {
		Printf("DRY RUN: %s\n", summary)
		return
	}

	Println()
	Printf("%s%s Complete %s%s\n", colorPrimary, rule(3), rule(40), colorReset)
	Printf("  %s%s%s Dry run: %s\n", colorInfo, symbolDryRun, colorReset, summary)

	if len(o.unbuiltDeps) > 0 {
		Printf("  %s%s%s %d dependenc%s would NOT be built or updated (not part of this run):\n",
			colorWarning, symbolWarning, colorReset,
			len(o.unbuiltDeps), plural(len(o.unbuiltDeps), "y", "ies"))

		for _, d := range o.unbuiltDeps {
			Printf("     %s → %s\n", d.Service, d.Dependency)
		}
	}
	Println()
}

// plural picks a suffix for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}

	return many
}

// unbuiltDepList renders the skipped dependencies for single-line output.
func (o *PipelineOutput) unbuiltDepList() string {
	names := make([]string, 0, len(o.unbuiltDeps))
	for _, d := range o.unbuiltDeps {
		names = append(names, d.Dependency)
	}

	return strings.Join(names, ", ")
}

// padName pads a service name for alignment.
func (o *PipelineOutput) padName(name string) string {
	if o.MaxNameLen == 0 {
		o.MaxNameLen = 20
	}
	if len(name) >= o.MaxNameLen {
		return name
	}
	return name + strings.Repeat(" ", o.MaxNameLen-len(name))
}

// FormatDuration formats a duration nicely.
func FormatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fm", d.Minutes())
}

// FormatCommand formats a command for display.
func FormatCommand(cmd any) string {
	if cmd == nil {
		return ""
	}
	switch v := cmd.(type) {
	case string:
		return v
	case []string:
		return strings.Join(v, " ")
	case []any:
		parts := make([]string, len(v))
		for i, p := range v {
			parts[i] = fmt.Sprintf("%v", p)
		}
		return strings.Join(parts, " ")
	default:
		return fmt.Sprintf("%v", cmd)
	}
}
