// Package ui is the single sink for console output and prompts. Break requests
// a blank line that is written only before the next output, so a Break with
// nothing after it leaves no blank and Breaks never stack. Prompts read through
// here too, so a pending blank comes before a prompt as well.
//
// The Set functions hold run-wide state, set once before any output.
package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/mattn/go-isatty"
	"golang.org/x/term"
)

// ErrSkip signals the user declined a selection prompt.
var ErrSkip = errors.New("skipped")

var (
	out           io.Writer = os.Stdout
	errOut        io.Writer = os.Stderr
	verbose       bool
	assumeYes     bool
	preview       bool
	names         NamesMode
	in            = bufio.NewReader(os.Stdin)
	started       bool // anything emitted yet
	pending       bool // a separator was requested
	answered      bool // a prompt was read since the last StepEnd
	colorResolver func(role string) func(string) string
	// mu guards the separator state and writes, for output from parallel
	// workers. Never held across a blocking stdin read.
	mu sync.Mutex
)

// SetOutput redirects output and clears separator state (tests).
func SetOutput(w io.Writer) {
	out = w
	started = false
	pending = false
	answered = false
}

// SetErrOutput redirects Verbose's output (tests).
func SetErrOutput(w io.Writer) { errOut = w }

// SetVerbose turns Verbose's lines on.
func SetVerbose(v bool) { verbose = v }

// SetAssumeYes makes Confirm answer yes itself.
func SetAssumeYes(v bool) { assumeYes = v }

// SetPreview marks the run a preview: Gate and PreviewStop stop where a change
// would start.
func SetPreview(v bool) { preview = v }

// NamesMode is how a command asked for names alone.
type NamesMode int

const (
	// NamesOff is a run that prints its usual output.
	NamesOff NamesMode = iota
	// NamesLong is one name per line.
	NamesLong
	// NamesShort is every name on one line, space-separated.
	NamesShort
)

// NamesFlags is the mode two flags ask for, long when both are set.
func NamesFlags(long, short bool) NamesMode {
	switch {
	case long:
		return NamesLong
	case short:
		return NamesShort
	}
	return NamesOff
}

// SetNames sets whether the run is for names alone: Out, Warn and Pass go
// silent, even for an empty result, so the output holds nothing but names.
// Fail, Table and prompts still print.
func SetNames(mode NamesMode) { names = mode }

// NamesOnly reports whether the run was asked for names alone.
func NamesOnly() bool { return names != NamesOff }

// Names writes the names in the format SetNames asked for: nothing when there
// are none, or when the run is not for names.
func Names(list []string) {
	if len(list) == 0 {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	switch names {
	case NamesLong:
		for _, n := range list {
			wln(n)
		}
	case NamesShort:
		wln(strings.Join(list, " "))
	}
}

// Verbose writes a line to stderr when SetVerbose is on.
func Verbose(format string, args ...any) {
	if !verbose {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	_, _ = fmt.Fprintf(errOut, format+"\n", args...)
}

// SetInput redirects the prompt reader (tests).
func SetInput(r io.Reader) {
	in = bufio.NewReader(r)
	interactiveOverride = true
}

// interactiveOverride makes a reader substituted by SetInput count as
// interactive.
var interactiveOverride bool

// forcedNonInteractive overrides the TTY check, which cannot tell a person
// from a script run inside an interactive shell.
var forcedNonInteractive bool

// SetNonInteractive forces Interactive to report false, for a terminal stdin
// nobody will answer.
func SetNonInteractive(v bool) { forcedNonInteractive = v }

// Interactive reports whether there is someone to answer a prompt. Without one
// a menu read hits EOF, and ReadSingle's empty default would pick item 1. A
// char-device test is not enough: /dev/null is one.
func Interactive() bool {
	if forcedNonInteractive {
		return false
	}
	if interactiveOverride {
		return true
	}
	fd := os.Stdin.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

// SetColorResolver installs the function mapping a role ("warn", "fail",
// "pass") to a colorizer, or nil to disable color for that role.
func SetColorResolver(fn func(role string) func(string) string) { colorResolver = fn }

// Reset clears separator state without changing the output target (tests).
func Reset() {
	started = false
	pending = false
}

// StepEnd asks for a blank when a prompt was answered since the last call, so
// a per-item loop's next item does not run on under the answer's output.
func StepEnd() {
	mu.Lock()
	a := answered
	answered = false
	mu.Unlock()
	if a {
		Break()
	}
}

// Bytes is a size as a person reads it: "812 B", "2.2 MB". Units step by 1024
// and are named KB, MB and so on, as file managers name them.
func Bytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// Break requests a blank line before the next output. Nothing prints unless
// output follows, and repeated calls collapse to one blank.
func Break() {
	mu.Lock()
	defer mu.Unlock()
	if started {
		pending = true
	}
}

// Writes to stdout do not meaningfully fail.
func wln(args ...any)               { _, _ = fmt.Fprintln(out, args...) }
func wf(format string, args ...any) { _, _ = fmt.Fprintf(out, format, args...) }
func ws(s string)                   { _, _ = fmt.Fprint(out, s) }

// Callers must hold mu.
func flush() {
	if pending {
		wln()
		pending = false
	}
}

func line(s string) {
	mu.Lock()
	defer mu.Unlock()
	flush()
	wln(s)
	started = true
}

// Out prints a plain, undecorated line, honoring any pending Break, unless the
// run is for names alone.
func Out(format string, args ...any) {
	if NamesOnly() {
		return
	}
	line(fmt.Sprintf(format, args...))
}

func decorated(role, prefix, format string, args ...any) {
	msg := prefix + fmt.Sprintf(format, args...)
	if colorResolver != nil {
		if fn := colorResolver(role); fn != nil {
			msg = fn(msg)
		}
	}
	line(msg)
}

// Color is s in the color the resolver gives role, or s as it is when there
// is none.
func Color(role, s string) string {
	if colorResolver != nil {
		if fn := colorResolver(role); fn != nil {
			return fn(s)
		}
	}
	return s
}

// Warn, Fail, and Pass print a role-prefixed, optionally colored line. Warn
// and Pass are silent in a run for names alone; Fail is never.
func Warn(format string, args ...any) {
	if NamesOnly() {
		return
	}
	decorated("warn", "‼ ", format, args...)
}

func Fail(format string, args ...any) { decorated("fail", "✗ ", format, args...) }

func Pass(format string, args ...any) {
	if NamesOnly() {
		return
	}
	decorated("pass", "✓ ", format, args...)
}

// ReadLine flushes any pending Break, prints prompt (no trailing newline), and
// returns the user's trimmed input line.
func ReadLine(prompt string) string {
	mu.Lock()
	flush()
	ws(prompt)
	started = true
	answered = true
	mu.Unlock()
	s, _ := in.ReadString('\n')
	return strings.TrimSpace(s)
}

// ReadSecret reads a line without echoing it. A reader substituted by SetInput
// is read plainly, having no terminal to put in raw mode.
func ReadSecret(prompt string) (string, error) {
	mu.Lock()
	flush()
	ws(prompt)
	started = true
	answered = true
	mu.Unlock()

	if interactiveOverride {
		s, _ := in.ReadString('\n')
		return strings.TrimSpace(s), nil
	}

	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	wln()
	return string(b), err
}

// ReadSingle reads a single-item selection. Empty input selects item 1; a line
// that is not one positive integer returns ErrSkip.
func ReadSingle(label string) (int, error) {
	s := ReadLine(label + " [empty=1] (0=skip): ")
	if s == "" {
		return 1, nil
	}
	idx, err := strconv.Atoi(s)
	if err != nil || idx <= 0 {
		return 0, ErrSkip
	}
	return idx, nil
}

// Prompt runs body, the prompt's prints and reads, as the start of a step: one
// blank line before it and none after.
func Prompt[T any](body func() (T, error)) (T, error) {
	Break()
	return body()
}

// Menu prints header, prefixed with "<label>: " when label is non-empty, and
// the items numbered from 1. It asks for its own blank, so a menu shown again
// inside one Prompt gets one too.
func Menu(label, header string, items []string) {
	Break()
	if label != "" {
		header = label + ": " + header
	}
	line(header)
	for i, item := range items {
		line(fmt.Sprintf("  %d) %s", i+1, item))
	}
}

// Confirm asks "msg [[y]/n]: " after one blank line and none after, and returns
// true for empty, "y" or "yes". With SetAssumeYes it answers yes without the
// line, the blank still asked for. With nobody to answer (see Interactive) it
// says so and returns false, since an empty answer is yes.
func Confirm(msg string) bool {
	Break()
	if assumeYes {
		return true
	}
	if !Interactive() {
		decorated("warn", "‼ ", "%s: no terminal to answer from, so no; --yes answers yes", msg)
		return false
	}
	s := strings.ToLower(ReadLine(msg + " [[y]/n]: "))
	// What a yes lets through is this step, so StepEnd does not count it.
	mu.Lock()
	answered = false
	mu.Unlock()
	return s == "" || s == "y" || s == "yes"
}

// Table renders a space-aligned table as a single block preceded by a Break.
// colColors, when non-nil, colorizes each column by index.
func Table(headers []string, rows [][]string, colColors []func(string) string) {
	mu.Lock()
	defer mu.Unlock()
	if started {
		pending = true
	}
	flush()

	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, row := range rows {
		for i := range headers {
			if i < len(row) && len(row[i]) > widths[i] {
				widths[i] = len(row[i])
			}
		}
	}

	prRaw := func(cells []string) {
		for i, cell := range cells {
			if i > 0 {
				ws(" ")
			}
			if i < len(cells)-1 {
				wf("%-*s", widths[i], cell)
			} else {
				ws(cell)
			}
		}
		wln()
	}

	prColored := func(cells []string) {
		for i, cell := range cells {
			if i > 0 {
				ws(" ")
			}
			var fn func(string) string
			if colColors != nil && i < len(colColors) {
				fn = colColors[i]
			}
			if i < len(cells)-1 {
				pad := max(widths[i]-len(cell), 0)
				if fn != nil {
					ws(fn(cell) + strings.Repeat(" ", pad))
				} else {
					wf("%-*s", widths[i], cell)
				}
			} else {
				if fn != nil {
					ws(fn(cell))
				} else {
					ws(cell)
				}
			}
		}
		wln()
	}

	dashes := make([]string, len(headers))
	for i, h := range headers {
		dashes[i] = strings.Repeat("-", len(h))
	}
	prRaw(headers)
	prRaw(dashes)
	for _, row := range rows {
		prColored(row)
	}
	started = true
}

// PreviewMsg is the line a preview ends on at every point it stops: a bare
// preview table followed by silence is indistinguishable from a hang.
const PreviewMsg = "dry run, no changes made"

// PreviewStop, in a preview, prints PreviewMsg as a step of its own and returns
// true; otherwise it returns false.
func PreviewStop() bool {
	if !preview {
		return false
	}
	Break()
	Out("%s", PreviewMsg)
	return true
}

// Gate shows the table and, unless this is a preview, asks confirmMsg. It
// returns true only when the user opts in.
func Gate(headers []string, rows [][]string, colColors []func(string) string, confirmMsg string) bool {
	Table(headers, rows, colColors)
	if PreviewStop() {
		return false
	}
	return Confirm(confirmMsg)
}

// Failure is an item a mutating command did not complete, and why.
type Failure struct {
	Name   string
	Reason string
}

// Failures prints "✗ N <noun>(s) failed" and a name/reason table, as a step of
// its own. noun is singular.
//
// Rows follow order, the names as typed: a failure ranks at the first entry
// equal to its name, else, when base is not nil, the first with its name's
// base, else after every entry. With no order the rows are by name.
func Failures(noun string, items []Failure, order []string, base func(string) string) {
	if len(items) == 0 {
		return
	}
	sorted := slices.Clone(items)
	if len(order) == 0 {
		slices.SortFunc(sorted, func(a, b Failure) int { return strings.Compare(a.Name, b.Name) })
	} else {
		slices.SortStableFunc(sorted, func(a, b Failure) int { return rank(order, base, a.Name) - rank(order, base, b.Name) })
	}
	Break()
	Fail("%d %s(s) failed", len(sorted), noun)
	rows := make([][]string, len(sorted))
	for i, it := range sorted {
		rows[i] = []string{it.Name, it.Reason}
	}
	Table([]string{"name", "reason"}, rows, nil)
}

func rank(order []string, base func(string) string, name string) int {
	if i := slices.Index(order, name); i >= 0 {
		return i
	}
	if base != nil {
		b := base(name)
		for i, o := range order {
			if base(o) == b {
				return i
			}
		}
	}
	return len(order)
}
