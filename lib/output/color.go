package output

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"sync/atomic"
)

// ColorMode overrides the automatic color decision.
type ColorMode int32

const (
	// ColorAuto colors a stream only when it is a terminal and the
	// environment allows it (see colorAllowed).
	ColorAuto ColorMode = iota
	// ColorNever never colors (--no-color, PILUM_NO_COLOR).
	ColorNever
	// ColorAlways colors even when the output isn't a terminal.
	ColorAlways
)

// currentColorMode holds the global color override, like currentMode.
var currentColorMode atomic.Int32

// SetColorMode sets the global color override.
func SetColorMode(mode ColorMode) {
	currentColorMode.Store(int32(mode))
}

// GetColorMode returns the global color override.
func GetColorMode() ColorMode {
	return ColorMode(currentColorMode.Load())
}

// ColorEnabled reports whether output to stdout carries ANSI colors.
func ColorEnabled() bool {
	return colorEnabledFor(os.Stdout)
}

// colorEnabledFor reports whether output to w carries ANSI colors. Only a
// terminal *os.File counts as a terminal; any other writer is not one.
func colorEnabledFor(w io.Writer) bool {
	f, ok := w.(*os.File)
	return colorAllowed(GetColorMode(), os.Getenv, ok && isTerminal(f))
}

// colorAllowed is the color decision. In order: the override (--no-color),
// NO_COLOR (https://no-color.org: set and non-empty), FORCE_COLOR or
// CLICOLOR_FORCE (force on), TERM=dumb, and finally whether the stream is a
// terminal.
func colorAllowed(mode ColorMode, getenv func(string) string, terminal bool) bool {
	if mode == ColorNever {
		return false
	}
	if mode == ColorAlways {
		return true
	}

	if getenv("NO_COLOR") != "" {
		return false
	}
	if envForcesColor(getenv) {
		return true
	}
	if getenv("TERM") == "dumb" {
		return false
	}

	return terminal
}

// envForcesColor reports whether FORCE_COLOR or CLICOLOR_FORCE asks for color.
func envForcesColor(getenv func(string) string) bool {
	for _, name := range []string{"FORCE_COLOR", "CLICOLOR_FORCE"} {
		v := getenv(name)
		if v != "" && v != "0" && v != "false" {
			return true
		}
	}

	return false
}

// isTerminal reports whether f is a character device (a terminal).
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// canAnimate reports whether stdout can take cursor-movement redraws: a
// terminal that isn't TERM=dumb. Colors don't matter; NO_COLOR on a
// terminal still animates, just without color.
func canAnimate() bool {
	return isTerminal(os.Stdout) && os.Getenv("TERM") != "dumb"
}

// sgr matches ANSI SGR (color and style) sequences. Cursor movement and line
// clearing are left alone: the live spinner needs them on a NO_COLOR terminal.
var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// StripColor removes ANSI color and style sequences from s.
func StripColor(s string) string {
	return sgr.ReplaceAllString(s, "")
}

// write writes s to w, without color codes when w doesn't get color. Every
// print in this package ends here, so the color constants can be used freely.
func write(w io.Writer, s string) {
	if !colorEnabledFor(w) {
		s = StripColor(s)
	}
	_, _ = io.WriteString(w, s)
}

// Printf prints to stdout like fmt.Printf, dropping colors when stdout
// doesn't get them, and above a live spinner block.
func Printf(format string, args ...any) {
	emit(os.Stdout, fmt.Sprintf(format, args...))
}

// Println prints to stdout like fmt.Println, dropping colors when stdout
// doesn't get them, and above a live spinner block.
func Println(args ...any) {
	emit(os.Stdout, fmt.Sprintln(args...))
}

// Print prints to stdout like fmt.Print, dropping colors when stdout doesn't
// get them, and above a live spinner block.
func Print(args ...any) {
	emit(os.Stdout, fmt.Sprint(args...))
}
