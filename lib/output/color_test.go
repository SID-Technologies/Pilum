package output

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sid-technologies/pilum/lib/types"

	"github.com/stretchr/testify/require"
)

func TestColorAllowed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		mode     ColorMode
		env      map[string]string
		terminal bool
		want     bool
	}{
		{"terminal", ColorAuto, nil, true, true},
		{"not a terminal", ColorAuto, nil, false, false},
		{"NO_COLOR", ColorAuto, map[string]string{"NO_COLOR": "1"}, true, false},
		{"NO_COLOR any value", ColorAuto, map[string]string{"NO_COLOR": "false"}, true, false},
		{"empty NO_COLOR is unset", ColorAuto, map[string]string{"NO_COLOR": ""}, true, true},
		{"TERM=dumb", ColorAuto, map[string]string{"TERM": "dumb"}, true, false},
		{"FORCE_COLOR", ColorAuto, map[string]string{"FORCE_COLOR": "1"}, false, true},
		{"FORCE_COLOR=0", ColorAuto, map[string]string{"FORCE_COLOR": "0"}, false, false},
		{"CLICOLOR_FORCE", ColorAuto, map[string]string{"CLICOLOR_FORCE": "1"}, false, true},
		{"FORCE_COLOR beats TERM=dumb", ColorAuto, map[string]string{"FORCE_COLOR": "1", "TERM": "dumb"}, false, true},
		{"NO_COLOR beats FORCE_COLOR", ColorAuto, map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, true, false},
		{"--no-color", ColorNever, nil, true, false},
		{"--no-color beats FORCE_COLOR", ColorNever, map[string]string{"FORCE_COLOR": "1"}, true, false},
		{"always", ColorAlways, map[string]string{"NO_COLOR": "1"}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tt.env[k] }
			require.Equal(t, tt.want, colorAllowed(tt.mode, getenv, tt.terminal))
		})
	}
}

func TestStripColorKeepsCursorCodes(t *testing.T) {
	t.Parallel()

	in := "\x1b[2A\r\x1b[J\x1b[2K  " + SuccessColor + "✓" + Reset + " api " + Muted + "(1s)" + Reset + "\n"
	require.Equal(t, "\x1b[2A\r\x1b[J\x1b[2K  ✓ api (1s)\n", StripColor(in))
}

// A writer that isn't a terminal file (a buffer) gets no color in auto mode.
func TestWriteToNonFileStripsColor(t *testing.T) {
	setColorMode(t, ColorAuto)
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")

	var b bytes.Buffer
	write(&b, ErrorColor+"boom"+Reset)
	require.Equal(t, "boom", b.String())
}

// With color off, the message helpers print plain text.
func TestMessagesWithoutColor(t *testing.T) {
	cases := []struct {
		name string
		mode ColorMode
		env  string
	}{
		{"piped output", ColorAuto, ""},
		{"NO_COLOR", ColorAuto, "1"},
		{"--no-color", ColorNever, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			setColorMode(t, c.mode)
			setMode(t, ModeNormal)
			t.Setenv("NO_COLOR", c.env)
			t.Setenv("FORCE_COLOR", "")
			t.Setenv("CLICOLOR_FORCE", "")

			out := captureStdoutStderr(t, func() {
				Success("deployed %s", "api")
				Error("failed %s", "api")
				ErrorWithDetail("failed", "detail")
				Warning("careful")
				Info("note")
				Header("header")
				Dimmed("dim")
			})
			require.NotContains(t, out, "\x1b")
			require.Contains(t, out, "✓ deployed api")
			require.Contains(t, out, "✗ failed api")
			require.Contains(t, out, "⚠ careful")
		})
	}
}

// ColorAlways keeps the colors, so the test above isn't passing vacuously.
func TestMessagesWithColorForced(t *testing.T) {
	setColorMode(t, ColorAlways)
	setMode(t, ModeNormal)

	out := captureStdoutStderr(t, func() { Success("deployed") })
	require.Contains(t, out, SuccessColor+SymbolSuccess+" deployed"+Reset)
}

func TestPipelineOutputWithoutColor(t *testing.T) {
	setColorMode(t, ColorAuto)
	setMode(t, ModeNormal)
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")

	out := captureStdoutStderr(t, func() {
		o := NewPipelineOutput()
		o.PrintHeader("Deploying")
		o.PrintStepHeader(1, 2, "build")
		o.PrintRunning("api", "build")
		o.PrintSuccess("api", time.Second)
		o.PrintFailure("web", errors.New("boom"))
		o.PrintSkipped("db", "cached")
		o.PrintDryRun("api", "deploy", "gcloud run deploy")
		o.PrintComplete([]types.TaskResult{
			{ServiceName: "api", StepName: "build", Success: true, Duration: time.Second},
		})
	})
	require.NotContains(t, out, "\x1b")
	require.Contains(t, out, "━━━ Step 1/2: build")
	require.Contains(t, out, "1/1 services completed successfully")
}

// Without a terminal the spinner never animates: one plain line per service
// as it completes, and no cursor movement.
func TestStaticSpinnerPrintsOneLinePerService(t *testing.T) {
	setColorMode(t, ColorAuto)
	setMode(t, ModeNormal)
	t.Setenv("FORCE_COLOR", "")
	t.Setenv("CLICOLOR_FORCE", "")

	out := captureStdoutStderr(t, func() {
		sm := newSpinnerManager(false)
		sm.AddSpinner("api", "deploy", 4)
		sm.AddSpinner("web", "deploy", 4)
		sm.AddSpinner("db", "deploy", 4)
		sm.Start()
		sm.Complete("api", true, time.Second, nil)
		time.Sleep(200 * time.Millisecond) // two animation ticks, were it animating
		sm.Complete("web", false, time.Second, errors.New("boom"))
		sm.CompleteWithNote("db", time.Second, "already cached")
		sm.Stop()
		sm.RenderFinal()
	})

	require.NotContains(t, out, "\x1b")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	require.Equal(t, []string{
		"  ✓ api  (1.0s)",
		"  ✗ web  failed: boom",
		"  ✓ db   (1.0s, already cached)",
	}, lines)
}

// Forced color on a pipe still never gets cursor movement from the spinner.
func TestStaticSpinnerWithColorHasNoCursorCodes(t *testing.T) {
	setColorMode(t, ColorAlways)
	setMode(t, ModeNormal)

	out := captureStdoutStderr(t, func() {
		sm := newSpinnerManager(false)
		sm.AddSpinner("api", "deploy", 3)
		sm.AddSpinner("web", "deploy", 3)
		sm.Start()
		sm.Complete("api", true, time.Second, nil)
		sm.Stop()
		sm.RenderFinal()
	})
	require.Contains(t, out, SuccessColor)
	require.Equal(t, 2, strings.Count(out, "\n"), "one line each: api done, web interrupted")
	require.Contains(t, out, "(interrupted)")
	require.Empty(t, ansi.FindAllString(StripColor(out), -1), "no cursor codes")
}

func TestStaticSpinnerPrintsNothingInJSONMode(t *testing.T) {
	setColorMode(t, ColorAuto)
	setMode(t, ModeJSON)

	out := captureStdoutStderr(t, func() {
		sm := newSpinnerManager(false)
		sm.AddSpinner("api", "deploy", 3)
		sm.AddSpinner("web", "deploy", 3)
		sm.Start()
		sm.Complete("api", true, time.Second, nil)
		sm.Stop()
		sm.RenderFinal()
	})
	require.Empty(t, out)
}

// On a terminal the spinner animates as before: colored rows, redrawn with
// cursor movement.
func TestAnimatedSpinnerUnchanged(t *testing.T) {
	setColorMode(t, ColorAlways)
	setMode(t, ModeNormal)

	out := captureStdoutStderr(t, func() {
		sm := newSpinnerManager(true)
		sm.AddSpinner("api", "deploy", 3)
		sm.AddSpinner("web", "deploy", 3)
		sm.Start()
		time.Sleep(200 * time.Millisecond)
		sm.Complete("api", true, time.Second, nil)
		sm.Complete("web", true, time.Second, nil)
		sm.Stop()
		sm.RenderFinal()
	})
	require.Contains(t, out, "\x1b[2K  "+colorWarning+spinnerFrames[0]+colorReset+" api "+colorMuted+"deploy"+colorReset)
	require.Contains(t, out, "\x1b[2A\r\x1b[J", "redraws move up over the block")
	require.Contains(t, out, colorSuccess+symbolSuccess+colorReset+" web")
}

// NO_COLOR on a terminal drops colors but keeps the animation.
func TestAnimatedSpinnerWithoutColorKeepsCursorCodes(t *testing.T) {
	setColorMode(t, ColorNever)
	setMode(t, ModeNormal)

	out := captureStdoutStderr(t, func() {
		sm := newSpinnerManager(true)
		sm.AddSpinner("api", "deploy", 3)
		sm.Start()
		time.Sleep(200 * time.Millisecond)
		sm.Complete("api", true, time.Second, nil)
		sm.Stop()
		sm.RenderFinal()
	})
	require.Equal(t, out, StripColor(out), "no color codes")
	require.Contains(t, out, "\x1b[1A\r\x1b[J")
	require.Contains(t, out, "✓ api (1.0s)")
}

func setColorMode(t *testing.T, mode ColorMode) {
	t.Helper()
	prev := GetColorMode()
	SetColorMode(mode)
	t.Cleanup(func() { SetColorMode(prev) })
}

func setMode(t *testing.T, mode Mode) {
	t.Helper()
	prev := GetMode()
	SetMode(mode)
	t.Cleanup(func() { SetMode(prev) })
}

// captureStdoutStderr runs fn with stdout and stderr sent to one pipe (not a
// terminal) and returns what was written.
func captureStdoutStderr(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	require.NoError(t, err)
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	defer func() { os.Stdout, os.Stderr = origOut, origErr }()

	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()

	fn()
	require.NoError(t, w.Close())

	return string(<-done)
}
