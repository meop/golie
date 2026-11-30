// Package ui is the single sink for all console output and prompts. It uses
// deferred separators: Break requests a blank line, but the blank is only
// emitted immediately before the next real output. This makes blank-line
// placement robust — a Break before an iteration that prints nothing leaves no
// stray blank, consecutive Breaks never stack into a double blank, and a Break
// with nothing after it produces no trailing blank. Both output and prompt
// reads flow through here so the deferred separator is honored across the
// output/input seam (e.g. a menu's read prompt).
//
// A tool sets the run-wide state from its flags once, before any output:
// SetVerbose (-v), SetNonInteractive (--non-interactive), SetAssumeYes (--yes,
// which Confirm then answers itself), SetPreview (--dry-run, which Gate and
// PreviewStop stop at) and SetNames (--long-names, --short-names, after which
// Out, Warn and Pass are silent so a script reads nothing but the names Names
// writes; Fail, Table and the prompts are not). Gate is the preview table and
// the question under it, and Failures is the table a mutating command closes
// with.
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
	// mu guards the separator state and writes so non-prompt output emitted from
	// parallel workers (e.g. download progress) cannot interleave or race the
	// deferred-separator check. Held only around the output portion of a read,
	// never across the blocking stdin read itself.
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

// SetVerbose turns Verbose's lines on (-v).
func SetVerbose(v bool) { verbose = v }

// SetAssumeYes makes Confirm answer yes itself (--yes).
func SetAssumeYes(v bool) { assumeYes = v }

// SetPreview marks the run a preview (--dry-run): Gate and PreviewStop stop
// at the point a change would start.
func SetPreview(v bool) { preview = v }

// NamesMode is how a command asked for names alone.
type NamesMode int

const (
	// NamesOff is a run that prints its usual output.
	NamesOff NamesMode = iota
	// NamesLong is one name per line (--long-names).
	NamesLong
	// NamesShort is every name on one line, space-separated (--short-names).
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

// SetNames sets whether the run is for names alone. That output is for a
// script to read, so nothing but names may be in it: Out, Warn and Pass go
// silent, not even the line saying there are none, which a script would
// otherwise have to recognise by its wording. Fail still prints, and so do
// a table and a prompt, which no names-only command shows.
func SetNames(mode NamesMode) { names = mode }

// NamesOnly reports whether the run was asked for names alone.
func NamesOnly() bool { return names != NamesOff }

// Names writes the names in the format SetNames asked for, and nothing at all
// when there are none: an empty result is empty output. It writes nothing
// when the run was not asked for names.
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

// Verbose writes a line to stderr under -v: what a tool does on its own, such
// as checking and syncing what it vendors, which is otherwise silent.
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

// interactiveOverride records that input was redirected by a caller (tests),
// where prompts are expected to work off the substituted reader.
var interactiveOverride bool

// forcedNonInteractive records that a caller (--non-interactive) has said
// nobody's there to answer, regardless of what stdin looks like — a TTY check
// alone can't tell "a human is running this" from "a script is running this
// from inside its own interactive shell," which is exactly the case for a
// tool that shells out to it as one step of a larger, non-interactive plan.
var forcedNonInteractive bool

// SetNonInteractive forces Interactive to report false, overriding the TTY
// check. Meant for a caller that knows nobody can answer a prompt even though
// stdin happens to be a terminal (inherited from an interactive parent).
func SetNonInteractive(v bool) { forcedNonInteractive = v }

// Interactive reports whether there is someone to answer a prompt. Without it a
// menu read hits EOF, and ReadSingle's empty-input default would pick item 1 —
// choosing on the user's behalf in a script. A char-device test is not enough:
// /dev/null is one, so a redirect from it would read as a terminal.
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

// StepEnd closes the step a prompt opened. The lines an answer lets through
// follow it with no blank (see Prompt), so a loop that prompts per item calls
// StepEnd as it moves to the next one: when anything was read since the last
// call, the next item's output starts after a blank instead of running on
// under the previous answer's. Without a read in between it does nothing, so
// items that never prompt stay one block.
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

// Break requests a blank line before the next output. It is deferred and
// idempotent: it does nothing until real output follows, and repeated calls
// collapse to a single blank.
func Break() {
	mu.Lock()
	defer mu.Unlock()
	if started {
		pending = true
	}
}

// w-prefixed helpers write to out, ignoring write errors (stdout writes do not
// meaningfully fail, and the original stdout-based code ignored them too).
func wln(args ...any)               { _, _ = fmt.Fprintln(out, args...) }
func wf(format string, args ...any) { _, _ = fmt.Fprintf(out, format, args...) }
func ws(s string)                   { _, _ = fmt.Fprint(out, s) }

// flush emits a deferred blank if one is pending. Callers must hold mu.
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

// ReadSecret reads a single line without echoing it to the terminal — for a
// token or password, where relying on the caller to send a clean EOF (as a
// raw stdin pipe requires) is exactly the kind of thing that hangs when they
// don't. Falls back to a plain line read when input has been redirected
// (tests): a substituted reader isn't a real terminal, so there's nothing for
// a raw-mode password read to attach to.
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

// ReadSingle reads a single-item selection. Empty input selects item 1;
// entering 0 or any input that is not a single positive integer returns
// ErrSkip. The whole line must parse — "2 5" is rejected as garbage, not
// salvaged to 2 — matching parseMultiSelect's whole-line validation so every
// prompt swallows unrecognized input to the same safe default.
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

// Prompt runs an interactive prompt as the start of a step: exactly one blank
// line before it, from a deferred Break, so a prompt at the very start of
// output has none and a pending blank is never doubled. The answer and the
// output it lets through are the same step, so nothing follows it: that output
// starts on the line right below the answer, as it does under Confirm. The
// selection menus (asset/config) run through here, so the blank before them
// lives in exactly one place. body performs the prompt's prints and reads,
// including any multi-step reads.
func Prompt[T any](body func() (T, error)) (T, error) {
	Break()
	return body()
}

// Menu prints a selection menu: the header (prefixed with "<label>: " when label
// is non-empty so the prompt names its package) followed by each pre-formatted
// item as a numbered line. It is meant to be called at the top of a Prompt body.
// Every menu is a prompt, so it brings its one blank line, which a menu shown
// again inside the same Prompt (a "show more") needs and the first one shares
// with Prompt's.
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

// Confirm prints "msg [[y]/n]: " with exactly one blank line before it and
// none after, and returns true for empty, "y", or "yes". It is the bail point
// of a gate: whatever follows (the operation's progress lines, or `add`'s shim
// creation) is the work the user just opted into, the same step as the answer,
// so it starts on the line right below it, as after any Prompt.
//
// With SetAssumeYes it answers yes without showing the line: the work starts a
// new step after a blank, the confirm line's, or with no confirm line, its own.
//
// With nobody to answer (see Interactive) it says so and returns false: a read
// there hits EOF, and an empty answer is yes, so it would otherwise confirm on a
// script's behalf. --yes is how a script says yes, and never reaches here.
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
	// The work a yes lets through is this step, not the next one, so the
	// answer does not end it for StepEnd.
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

// PreviewStop is the place a preview stops. In a preview (SetPreview) it says
// PreviewMsg, a step of its own, and returns true; otherwise it does nothing
// and returns false.
func PreviewStop() bool {
	if !preview {
		return false
	}
	Break()
	Out("%s", PreviewMsg)
	return true
}

// Gate renders the "here's what I'm going to do" table and then, unless this is
// a preview, asks confirmMsg. It returns true only when the user opts in: a
// preview and a declined prompt both return false, which tells the caller to
// stop. It is the one gate every mutating command shows before doing work.
func Gate(headers []string, rows [][]string, colColors []func(string) string, confirmMsg string) bool {
	Table(headers, rows, colColors)
	if PreviewStop() {
		return false
	}
	return Confirm(confirmMsg)
}

// Failure is one item that did not make it into a mutating command's success
// count, paired with why, so the reason is still on screen when the run ends
// rather than wherever its inline line scrolled to.
type Failure struct {
	Name   string
	Reason string
}

// Failures closes a mutating command with what failed and why: a "✗ N <noun>(s)
// failed" line and a name/reason table under it, instead of a Fail line at
// each failure, so the reason is not printed twice. noun is singular
// ("package", "component"). It is a step of its own, so it asks for its blank
// before it, none when nothing has printed yet, and none after.
//
// order is the names as the user typed them, which the rows keep. A failure
// ranks at the first entry of order equal to its name, and, when base is not
// nil, at the first whose base is its name's base ("rg@15" typed as "rg"), and
// after every entry when neither; ties keep the order given. base is how a tool
// says what a name is the same package as, so what a pin looks like is the
// tool's. With no order (a run over everything installed) the rows are by name.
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
