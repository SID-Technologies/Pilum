package output

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Spinner frames - a nice smooth animation.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// liveSpinner is the spinner block currently animating, if any. Output
// functions print above it instead of into it (see emit).
var liveSpinner atomic.Pointer[SpinnerManager]

// SpinnerManager manages multiple spinners for concurrent tasks.
//
// The live block is redrawn by moving the cursor up over it, so the manager
// must know exactly how many terminal rows it occupies. Two rules keep that
// count true: every spinner line is exactly one row (errors are flattened and
// lines are cut to the terminal width, since a wrapped or multi-line row makes
// every later frame drift down and repeat), and anything else printed while
// the block is live goes above it via printAbove.
type SpinnerManager struct {
	mu       sync.Mutex
	spinners map[string]*serviceSpinner
	order    []string // preserve insertion order
	stop     chan struct{}
	stopped  bool
	wg       sync.WaitGroup
	// static disables the animation: stdout isn't a terminal (a pipe, a CI
	// log), or output is verbose, quiet or JSON. Each spinner then prints
	// one line when it completes, and no cursor movement is ever written.
	static bool
	drawn  int // terminal rows the live block currently occupies
}

type serviceSpinner struct {
	name     string
	stepName string
	frame    int
	done     bool
	success  bool
	err      error
	duration time.Duration
	note     string // shown after the duration of a success, e.g. "already cached"
}

// NewSpinnerManager creates a new spinner manager. It animates only on an
// interactive terminal in normal mode.
func NewSpinnerManager() *SpinnerManager {
	animate := canAnimate() && !isCI() && GetMode() == ModeNormal
	return newSpinnerManager(animate)
}

// newSpinnerManager creates a spinner manager that animates or not, so tests
// can choose without a terminal.
func newSpinnerManager(animate bool) *SpinnerManager {
	return &SpinnerManager{
		spinners: make(map[string]*serviceSpinner),
		stop:     make(chan struct{}),
		static:   !animate,
	}
}

// Start begins the spinner animation loop.
func (sm *SpinnerManager) Start() {
	if sm.static {
		return
	}

	liveSpinner.Store(sm)

	sm.wg.Add(1)
	go func() {
		defer sm.wg.Done()
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-sm.stop:
				return
			case <-ticker.C:
				sm.render()
			}
		}
	}()
}

// Stop halts the spinner animation. The block stays live (output still goes
// above it) until RenderFinal draws the final state.
func (sm *SpinnerManager) Stop() {
	sm.mu.Lock()
	if sm.stopped {
		sm.mu.Unlock()
		return
	}
	sm.stopped = true
	sm.mu.Unlock()

	close(sm.stop)
	sm.wg.Wait()
}

// AddSpinner adds a new spinner for a service.
func (sm *SpinnerManager) AddSpinner(serviceName, stepName string, maxNameLen int) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	padded := serviceName
	if len(serviceName) < maxNameLen {
		padded = serviceName + fmt.Sprintf("%*s", maxNameLen-len(serviceName), "")
	}

	s := &serviceSpinner{name: padded, stepName: stepName}
	sm.spinners[serviceName] = s
	sm.order = append(sm.order, serviceName)

	// Without animation each spinner prints once, when it completes.
	if sm.static {
		return
	}

	write(os.Stdout, sm.line(s, false, terminalColumns()))
	sm.drawn++
}

// Complete marks a spinner as complete.
func (sm *SpinnerManager) Complete(serviceName string, success bool, duration time.Duration, err error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if s, ok := sm.spinners[serviceName]; ok {
		s.done = true
		s.success = success
		s.duration = duration
		s.err = err
		sm.printStatic(s)
	}
}

// CompleteWithNote marks a spinner as succeeded, with a note after its duration.
func (sm *SpinnerManager) CompleteWithNote(serviceName string, duration time.Duration, note string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if s, ok := sm.spinners[serviceName]; ok {
		s.done = true
		s.success = true
		s.duration = duration
		s.note = note
		sm.printStatic(s)
	}
}

// printStatic prints a completed spinner's one line when not animating. In
// JSON mode stdout carries only the JSON document, so nothing is printed.
// The full error is fine here: nothing is redrawn over it. Callers hold sm.mu.
func (sm *SpinnerManager) printStatic(s *serviceSpinner) {
	if !sm.static || IsJSON() || (IsQuiet() && s.success) {
		return
	}
	write(os.Stdout, staticLine(s))
}

// staticLine renders a spinner's state as a plain log line.
func staticLine(s *serviceSpinner) string {
	switch {
	case s.done && s.success:
		return fmt.Sprintf("  %s%s%s %s %s%s%s\n",
			colorSuccess, symbolSuccess, colorReset,
			s.name,
			colorMuted, s.doneText(), colorReset)
	case s.done:
		errMsg := ""
		if s.err != nil {
			errMsg = s.err.Error()
		}
		// Indent continuation lines so a multi-line error stays under its service.
		errMsg = strings.ReplaceAll(strings.TrimRight(errMsg, "\n"), "\n", "\n    ")
		return fmt.Sprintf("  %s%s%s %s %sfailed: %s%s\n",
			colorError, symbolFailure, colorReset,
			s.name,
			colorError, errMsg, colorReset)
	default:
		return fmt.Sprintf("  %s%s%s %s %s(interrupted)%s\n",
			colorWarning, symbolRunning, colorReset,
			s.name,
			colorMuted, colorReset)
	}
}

// doneText is a succeeded spinner's text: its duration and any note.
func (s *serviceSpinner) doneText() string {
	if s.note == "" {
		return "(" + FormatDuration(s.duration) + ")"
	}
	return "(" + FormatDuration(s.duration) + ", " + s.note + ")"
}

// render redraws the live block with the next animation frame.
func (sm *SpinnerManager) render() {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if len(sm.order) == 0 {
		return
	}
	for _, s := range sm.spinners {
		if !s.done {
			s.frame = (s.frame + 1) % len(spinnerFrames)
		}
	}
	write(os.Stdout, sm.clearSeq()+sm.frame(false))
	sm.drawn = len(sm.order)
}

// printAbove writes s above the live block: clear the block, print s, redraw.
func (sm *SpinnerManager) printAbove(w io.Writer, s string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	write(os.Stdout, sm.clearSeq())
	write(w, s)
	write(os.Stdout, sm.frame(false))
	sm.drawn = len(sm.order)
}

// RenderFinal prints the final state of all spinners (for when animation stops).
func (sm *SpinnerManager) RenderFinal() {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if len(sm.order) == 0 {
		liveSpinner.CompareAndSwap(sm, nil)
		return
	}

	// Without animation, completed spinners already printed their line; only
	// the ones that never finished are left to report.
	if sm.static {
		for _, key := range sm.order {
			s := sm.spinners[key]
			if !s.done && !IsJSON() {
				write(os.Stdout, staticLine(s))
			}
		}
		return
	}

	write(os.Stdout, sm.clearSeq()+sm.frame(true))
	sm.drawn = 0 // final lines stay on screen; nothing will move over them
	liveSpinner.CompareAndSwap(sm, nil)
}

// Clear removes all spinners.
func (sm *SpinnerManager) Clear() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.spinners = make(map[string]*serviceSpinner)
	sm.order = nil
	sm.drawn = 0
	liveSpinner.CompareAndSwap(sm, nil)
}

// clearSeq moves the cursor to the top of the live block and clears from
// there to the end of the screen. Callers hold sm.mu.
func (sm *SpinnerManager) clearSeq() string {
	if sm.drawn == 0 {
		return ""
	}
	return fmt.Sprintf("\033[%dA\r\033[J", sm.drawn)
}

// frame renders every spinner as one row each. final marks unfinished
// spinners as interrupted. Callers hold sm.mu.
func (sm *SpinnerManager) frame(final bool) string {
	width := terminalColumns()
	var b strings.Builder
	for _, key := range sm.order {
		b.WriteString(sm.line(sm.spinners[key], final, width))
	}
	return b.String()
}

// line renders one spinner as exactly one terminal row.
func (*SpinnerManager) line(s *serviceSpinner, final bool, width int) string {
	var symbolColor, symbol, textColor, text string
	switch {
	case s.done && s.success:
		symbolColor, symbol = colorSuccess, symbolSuccess
		textColor, text = colorMuted, s.doneText()
	case s.done:
		errMsg := ""
		if s.err != nil {
			errMsg = s.err.Error()
		}
		symbolColor, symbol = colorError, symbolFailure
		textColor, text = colorError, "failed: "+errMsg
	case final:
		symbolColor, symbol = colorWarning, symbolRunning
		textColor, text = colorMuted, "(interrupted)"
	default:
		symbolColor, symbol = colorWarning, spinnerFrames[s.frame]
		textColor, text = colorMuted, s.stepName
	}

	// Visible layout: "  " + symbol + " " + name + " " + text. Keep one column
	// spare so the cursor never lands on the wrap boundary.
	budget := width - 1 - (2 + 1 + 1 + len([]rune(s.name)) + 1)
	text = fitOneRow(text, budget)

	return fmt.Sprintf("\033[2K  %s%s%s %s %s%s%s\n",
		symbolColor, symbol, colorReset, s.name, textColor, text, colorReset)
}

// fitOneRow flattens s to a single line and cuts it to at most budget runes.
func fitOneRow(s string, budget int) string {
	s = strings.Join(strings.Fields(s), " ")
	if budget <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= budget {
		return s
	}
	if budget == 1 {
		return "…"
	}
	return string(r[:budget-1]) + "…"
}

// terminalColumns is stdout's width, falling back to $COLUMNS, then 80.
func terminalColumns() int {
	if w := terminalWidth(); w > 0 {
		return w
	}
	if w, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && w > 0 {
		return w
	}
	return 80
}

// emit writes s to w, or above the live spinner block when one is animating,
// so messages printed mid-step (errors, warnings, debug) don't land inside
// the block and throw off its redraw.
func emit(w io.Writer, s string) {
	if sm := liveSpinner.Load(); sm != nil {
		sm.printAbove(w, s)
		return
	}
	write(w, s)
}
