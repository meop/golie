package ui

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

// capture redirects output to a buffer and input to the given string, resetting
// separator state, and returns the buffer.
func capture(t *testing.T, input string) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	SetOutput(buf)
	SetInput(strings.NewReader(input))
	SetColorResolver(nil)
	reset := func() {
		SetColorResolver(nil)
		SetNames(NamesOff)
		SetAssumeYes(false)
		SetPreview(false)
	}
	reset()
	t.Cleanup(reset)
	return buf
}

func TestReadSecret_UsesSubstitutedReaderWhenOverridden(t *testing.T) {
	capture(t, "sekret-token\n")

	got, err := ReadSecret("token: ")
	if err != nil {
		t.Fatal(err)
	}
	if got != "sekret-token" {
		t.Errorf("got %q, want %q", got, "sekret-token")
	}
}

func TestInteractive_ForcedNonInteractiveOverridesTestInputOverride(t *testing.T) {
	capture(t, "") // SetInput makes interactiveOverride true
	SetNonInteractive(true)
	t.Cleanup(func() { SetNonInteractive(false) })

	if Interactive() {
		t.Error("expected SetNonInteractive(true) to force Interactive() false even with input redirected")
	}
}

func TestInteractive_NotForcedLeavesTestInputOverrideAlone(t *testing.T) {
	capture(t, "")
	SetNonInteractive(false)
	t.Cleanup(func() { SetNonInteractive(false) })

	if !Interactive() {
		t.Error("expected the test input override to still report interactive when non-interactive isn't forced")
	}
}

func TestBreak_NoLeadingBlank(t *testing.T) {
	buf := capture(t, "")
	Break() // nothing emitted yet
	Out("first")
	if got := buf.String(); got != "first\n" {
		t.Errorf("got %q, want %q", got, "first\n")
	}
}

func TestBreak_SingleBlankBetweenBlocks(t *testing.T) {
	buf := capture(t, "")
	Out("a")
	Break()
	Out("b")
	if got := buf.String(); got != "a\n\nb\n" {
		t.Errorf("got %q, want %q", got, "a\n\nb\n")
	}
}

func TestBreak_Idempotent(t *testing.T) {
	buf := capture(t, "")
	Out("a")
	Break()
	Break()
	Break()
	Out("b")
	if got := buf.String(); got != "a\n\nb\n" {
		t.Errorf("consecutive Breaks must collapse: got %q, want %q", got, "a\n\nb\n")
	}
}

func TestBreak_NoTrailingBlank(t *testing.T) {
	buf := capture(t, "")
	Out("a")
	Break() // nothing follows
	if got := buf.String(); got != "a\n" {
		t.Errorf("got %q, want %q (no trailing blank)", got, "a\n")
	}
}

// TestBreak_LoopWithEmptyIteration reproduces the trap that made the old eager
// sep() fragile: a Break at the top of every iteration, where one iteration
// prints nothing, must not yield a double blank or a stray leading blank.
func TestBreak_LoopWithEmptyIteration(t *testing.T) {
	buf := capture(t, "")
	items := []string{"a", "", "b"} // middle iteration prints nothing
	for _, it := range items {
		Break()
		if it != "" {
			Out("%s", it)
		}
	}
	if got := buf.String(); got != "a\n\nb\n" {
		t.Errorf("got %q, want %q", got, "a\n\nb\n")
	}
}

// TestResolveLoop_BlankAfterPrompt exercises the deferred-Break primitives
// directly: the next package's block is a step of its own, so its Break
// yields the blank after the answer. Within one step the output after a
// prompt runs tight (see TestPrompt_BlankBeforeOnly).
func TestResolveLoop_BlankAfterPrompt(t *testing.T) {
	buf := capture(t, "1\n")
	// package 1: header, then a menu + read
	Break()
	Out("pkg1: repo -> x")
	Break()
	Out("choose asset(s):")
	Out("  1) a")
	_ = ReadLine("enter number: ")
	// package 2: header
	Break()
	Out("pkg2: repo -> y")

	// The "\n" after "enter number: " is the deferred Break flushing. On a real
	// terminal the user's echoed Enter terminates the prompt line and this "\n"
	// renders as the blank line separating it from the next package block.
	want := "pkg1: repo -> x\n\nchoose asset(s):\n  1) a\nenter number: \npkg2: repo -> y\n"
	if got := buf.String(); got != want {
		t.Errorf("missing blank before next package block:\n got %q\nwant %q", got, want)
	}
}

// TestPrompt_BlankBeforeOnly: exactly one blank before a prompt, and the
// output it lets through on the line right below the answer.
func TestPrompt_BlankBeforeOnly(t *testing.T) {
	buf := capture(t, "1\n")
	Out("before")
	_, _ = Prompt(func() (int, error) {
		Menu("", "choose x:", []string{"a", "b"})
		return ReadSingle("enter number")
	})
	Out("after")
	want := "before\n\nchoose x:\n  1) a\n  2) b\nenter number [empty=1] (0=skip): after\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestPrompt_NoBlankAtEdges(t *testing.T) {
	buf := capture(t, "\n")
	// The leading Break is a no-op with nothing emitted yet, and nothing
	// follows the answer, so a prompt alone produces no stray blank.
	_, _ = Prompt(func() (string, error) { return ReadLine("p: "), nil })
	if got := buf.String(); got != "p: " {
		t.Errorf("got %q, want %q", got, "p: ")
	}
}

// TestPrompt_OneBlankBeforeTheNext: a second prompt right after the first
// gets the one blank every prompt does, and never two.
func TestPrompt_OneBlankBeforeTheNext(t *testing.T) {
	buf := capture(t, "\n\n")
	Out("a")
	_, _ = Prompt(func() (string, error) { return ReadLine("p1: "), nil })
	_, _ = Prompt(func() (string, error) { return ReadLine("p2: "), nil })
	Out("b")
	// On a terminal the answer's own newline ends each prompt line, so the
	// "\n" before p2 is its one blank, and b runs tight under p2's answer.
	want := "a\n\np1: \np2: b\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestMenu_ShownAgainGetsItsOneBlank: a menu shown again inside one Prompt,
// as "show more" does, is a new prompt, so it gets the one blank every prompt
// does; the first menu shares Prompt's, so it is not doubled.
func TestMenu_ShownAgainGetsItsOneBlank(t *testing.T) {
	buf := capture(t, "3\n1\n")
	Out("before")
	_, _ = Prompt(func() (int, error) {
		Menu("uv", "choose bin(s)", []string{"uv", "uvx", "show more"})
		_, _ = ReadSingle("enter number")
		Menu("uv", "choose bin(s)", []string{"uv", "uvx", "uv-toolchain"})
		return ReadSingle("enter number")
	})
	Out("after")
	want := "before\n\nuv: choose bin(s)\n  1) uv\n  2) uvx\n  3) show more\nenter number [empty=1] (0=skip): " +
		"\nuv: choose bin(s)\n  1) uv\n  2) uvx\n  3) uv-toolchain\nenter number [empty=1] (0=skip): after\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestMenu_LabelAndNumbering(t *testing.T) {
	buf := capture(t, "")
	Menu("codex", "choose bin(s)", []string{"a", "b"})
	want := "codex: choose bin(s)\n  1) a\n  2) b\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestConfirm_FlushesPendingBreakBeforePrompt(t *testing.T) {
	buf := capture(t, "y\n")
	Out("a")
	if !Confirm("proceed") {
		t.Fatal("expected true for y")
	}
	if got := buf.String(); got != "a\n\nproceed [[y]/n]: " {
		t.Errorf("got %q", got)
	}
}

// TestConfirm_NoTrailingBlank asserts a confirm nests its follow-on output
// tight: a leading blank before the prompt, but none between the answer and the
// next line (the operation the user opted into).
func TestConfirm_NoTrailingBlank(t *testing.T) {
	buf := capture(t, "y\n")
	Out("a")
	Confirm("proceed")
	Out("running")
	if got := buf.String(); got != "a\n\nproceed [[y]/n]: running\n" {
		t.Errorf("got %q", got)
	}
}

func TestConfirm_Answers(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{{"\n", true}, {"y\n", true}, {"yes\n", true}, {"Y\n", true}, {"n\n", false}, {"no\n", false}} {
		capture(t, c.in)
		if got := Confirm("ok"); got != c.want {
			t.Errorf("Confirm(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// TestConfirm_NobodyToAnswer asserts a confirm with nobody there is no, whatever
// the read would have returned: an EOF reads as empty, and empty is yes.
func TestConfirm_NobodyToAnswer(t *testing.T) {
	buf := capture(t, "")
	SetNonInteractive(true)
	t.Cleanup(func() { SetNonInteractive(false) })
	if Confirm("remove 3 broken install(s)") {
		t.Fatal("Confirm with nobody to answer = true, want false")
	}
	if got := buf.String(); !strings.Contains(got, "no terminal to answer from") || strings.Contains(got, "[[y]/n]") {
		t.Errorf("got %q", got)
	}
}

func TestTable_SeparatedAsBlock(t *testing.T) {
	buf := capture(t, "")
	Out("before")
	Table([]string{"name", "n"}, [][]string{{"fzf", "1"}}, nil)
	want := "before\n\nname n\n---- -\nfzf  1\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestTable_NoLeadingBlankWhenFirst(t *testing.T) {
	buf := capture(t, "")
	Table([]string{"name"}, [][]string{{"fzf"}}, nil)
	if got := buf.String(); strings.HasPrefix(got, "\n") {
		t.Errorf("table as first output must not start with a blank: got %q", got)
	}
}

func TestReadSingle_Valid(t *testing.T) {
	capture(t, "2\n")
	idx, err := ReadSingle("pick one")
	if err != nil || idx != 2 {
		t.Errorf("got %d, %v; want 2, nil", idx, err)
	}
}

func TestReadSingle_Zero_Skips(t *testing.T) {
	capture(t, "0\n")
	if _, err := ReadSingle("pick one"); !errors.Is(err, ErrSkip) {
		t.Errorf("expected ErrSkip, got %v", err)
	}
}

func TestReadSingle_Invalid(t *testing.T) {
	capture(t, "abc\n")
	if _, err := ReadSingle("pick one"); !errors.Is(err, ErrSkip) {
		t.Errorf("expected ErrSkip for invalid input, got %v", err)
	}
}

func TestReadSingle_MultipleNumbers_Skips(t *testing.T) {
	// "2 5" is multi-select syntax in a single-select prompt: reject the whole
	// line rather than silently salvaging the leading 2.
	capture(t, "2 5\n")
	if _, err := ReadSingle("pick one"); !errors.Is(err, ErrSkip) {
		t.Errorf("expected ErrSkip for multi-number input, got %v", err)
	}
}

func TestReadSingle_TrailingGarbage_Skips(t *testing.T) {
	capture(t, "2x\n")
	if _, err := ReadSingle("pick one"); !errors.Is(err, ErrSkip) {
		t.Errorf("expected ErrSkip for trailing garbage, got %v", err)
	}
}

func TestReadSingle_Empty_SelectsFirst(t *testing.T) {
	capture(t, "\n")
	idx, err := ReadSingle("pick one")
	if err != nil || idx != 1 {
		t.Errorf("got %d, %v; want 1, nil", idx, err)
	}
}

func TestDecorated_UsesColorResolver(t *testing.T) {
	buf := capture(t, "")
	SetColorResolver(func(role string) func(string) string {
		if role == "warn" {
			return func(s string) string { return "<" + s + ">" }
		}
		return nil
	})
	Warn("hello %s", "world")
	if got := buf.String(); got != "<‼ hello world>\n" {
		t.Errorf("got %q", got)
	}
}

func TestVerbose_OnlyUnderVerboseAndOnlyToErrOutput(t *testing.T) {
	buf := capture(t, "")
	errBuf := &bytes.Buffer{}
	SetErrOutput(errBuf)
	t.Cleanup(func() { SetErrOutput(os.Stderr); SetVerbose(false) })

	Verbose("hidden")
	SetVerbose(true)
	Verbose("shown %d", 1)

	if errBuf.String() != "shown 1\n" {
		t.Errorf("err output = %q, want only the line written under verbose", errBuf.String())
	}
	if buf.Len() != 0 {
		t.Errorf("output = %q, want nothing on stdout", buf.String())
	}
}

func TestNames_LongOnePerLineShortOnOneLine(t *testing.T) {
	for _, c := range []struct {
		mode NamesMode
		want string
	}{{NamesLong, "fzf\njq@1.7\n"}, {NamesShort, "fzf jq@1.7\n"}} {
		buf := capture(t, "")
		SetNames(c.mode)
		Names([]string{"fzf", "jq@1.7"})
		if got := buf.String(); got != c.want {
			t.Errorf("mode %d: got %q, want %q", c.mode, got, c.want)
		}
	}
}

// TestNames_NothingIsNothing: an empty result is empty output, with no blank
// line standing for it.
func TestNames_NothingIsNothing(t *testing.T) {
	for _, mode := range []NamesMode{NamesLong, NamesShort, NamesOff} {
		buf := capture(t, "")
		SetNames(mode)
		Names(nil)
		if buf.Len() != 0 {
			t.Errorf("mode %d: got %q, want nothing", mode, buf.String())
		}
	}
}

func TestNames_OffWritesNothing(t *testing.T) {
	buf := capture(t, "")
	Names([]string{"fzf"})
	if buf.Len() != 0 || NamesOnly() {
		t.Errorf("got %q (NamesOnly %v), want nothing while names are off", buf.String(), NamesOnly())
	}
}

func TestNamesFlags(t *testing.T) {
	for _, c := range []struct {
		long, short bool
		want        NamesMode
	}{{false, false, NamesOff}, {true, false, NamesLong}, {false, true, NamesShort}, {true, true, NamesLong}} {
		if got := NamesFlags(c.long, c.short); got != c.want {
			t.Errorf("NamesFlags(%v, %v) = %d, want %d", c.long, c.short, got, c.want)
		}
	}
}

// TestNamesOnly_SilencesOutWarnPassNotFail: a script reading names reads nothing
// else, but a failure still says so.
func TestNamesOnly_SilencesOutWarnPassNotFail(t *testing.T) {
	buf := capture(t, "")
	SetNames(NamesLong)
	if !NamesOnly() {
		t.Fatal("NamesOnly() = false after SetNames(NamesLong)")
	}
	Out("plain")
	Warn("warned")
	Pass("passed")
	if buf.Len() != 0 {
		t.Fatalf("got %q, want nothing from Out, Warn and Pass", buf.String())
	}
	Fail("failed")
	Names([]string{"fzf"})
	if got := buf.String(); got != "✗ failed\nfzf\n" {
		t.Errorf("got %q", got)
	}
}

func TestNamesOnly_MenuAndConfirmStillAsk(t *testing.T) {
	buf := capture(t, "y\n")
	SetNames(NamesShort)
	Menu("", "pick", []string{"a"})
	Confirm("ok")
	if got := buf.String(); got != "pick\n  1) a\n\nok [[y]/n]: " {
		t.Errorf("got %q", got)
	}
}

// TestConfirm_AssumeYes: --yes answers without showing the line, and the work
// after it starts a new step after a blank.
func TestConfirm_AssumeYes(t *testing.T) {
	buf := capture(t, "")
	SetAssumeYes(true)
	Out("a")
	if !Confirm("proceed") {
		t.Fatal("Confirm under SetAssumeYes = false")
	}
	Out("running")
	Out("done")
	if got := buf.String(); got != "a\n\nrunning\ndone\n" {
		t.Errorf("got %q", got)
	}
}

func TestConfirm_AssumeYesAsFirstStepStartsNoBlank(t *testing.T) {
	buf := capture(t, "")
	SetAssumeYes(true)
	Confirm("proceed")
	Out("running")
	if got := buf.String(); got != "running\n" {
		t.Errorf("got %q", got)
	}
}

func TestConfirm_AssumeYesWithNobodyToAnswer(t *testing.T) {
	capture(t, "")
	SetAssumeYes(true)
	SetNonInteractive(true)
	t.Cleanup(func() { SetNonInteractive(false) })
	if !Confirm("proceed") {
		t.Error("--yes is how a script says yes: Confirm = false with nobody to answer")
	}
}

func TestPreviewStop(t *testing.T) {
	buf := capture(t, "")
	Out("a")
	if PreviewStop() || buf.String() != "a\n" {
		t.Fatalf("PreviewStop outside a preview = true or printed: %q", buf.String())
	}
	SetPreview(true)
	if !PreviewStop() {
		t.Fatal("PreviewStop in a preview = false")
	}
	if got := buf.String(); got != "a\n\n"+PreviewMsg+"\n" {
		t.Errorf("got %q", got)
	}
}

// TestGate_PreviewPrintsTheTableAndTheMessage locks in the fix for a dry run
// that rendered the preview table and then went silent, which looked like a
// hang. Gate is the one choke point every mutating command goes through.
func TestGate_PreviewPrintsTheTableAndTheMessage(t *testing.T) {
	buf := capture(t, "y\n")
	SetPreview(true)
	if Gate([]string{"name"}, [][]string{{"fzf"}}, nil, "install 1 package(s)") {
		t.Fatal("a preview must never opt in")
	}
	want := "name\n----\nfzf\n\n" + PreviewMsg + "\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestGate_ConfirmedAndDeclined(t *testing.T) {
	buf := capture(t, "y\n")
	if !Gate([]string{"name"}, [][]string{{"fzf"}}, nil, "install 1 package(s)") {
		t.Fatal("Gate declined on y")
	}
	if got, want := buf.String(), "name\n----\nfzf\n\ninstall 1 package(s) [[y]/n]: "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	capture(t, "n\n")
	if Gate([]string{"name"}, [][]string{{"fzf"}}, nil, "install 1 package(s)") {
		t.Error("Gate opted in on n")
	}
}

func TestGate_AssumeYesStartsTheWorkAfterABlank(t *testing.T) {
	buf := capture(t, "")
	SetAssumeYes(true)
	if !Gate([]string{"name"}, [][]string{{"fzf"}}, nil, "proceed?") {
		t.Fatal("Gate declined under SetAssumeYes")
	}
	Out("fzf: asset fetching [fzf.tar.gz]...")
	Out("fzf: bin found [fzf]")
	want := "name\n----\nfzf\n\nfzf: asset fetching [fzf.tar.gz]...\nfzf: bin found [fzf]\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFailures_NoOrderIsByName(t *testing.T) {
	buf := capture(t, "")
	Failures("package", []Failure{{"rg", "boom"}, {"fzf", "bad hash"}}, nil, nil)
	want := "✗ 2 package(s) failed\n\nname reason\n---- ------\nfzf  bad hash\nrg   boom\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFailures_KeepTheOrderGiven(t *testing.T) {
	buf := capture(t, "")
	Failures("asset", []Failure{{"fzf", "a"}, {"bat", "b"}, {"rg", "c"}}, []string{"rg", "fzf", "bat"}, nil)
	want := "✗ 3 asset(s) failed\n\nname reason\n---- ------\nrg   c\nfzf  a\nbat  b\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFailures_NamesNotInOrderComeAfterThemAsGiven(t *testing.T) {
	buf := capture(t, "")
	Failures("package", []Failure{{"zz", "1"}, {"fzf", "2"}, {"aa", "3"}}, []string{"fzf"}, nil)
	if got := buf.String(); !strings.HasSuffix(got, "fzf  2\nzz   1\naa   3\n") {
		t.Errorf("got %q", got)
	}
}

// TestFailures_BaseRanksAPinByItsPackage: "jq@1.7" typed as "jq" is where "jq"
// was typed, and ui does not know what makes the two the same.
func TestFailures_BaseRanksAPinByItsPackage(t *testing.T) {
	trim := func(s string) string { n, _, _ := strings.Cut(s, "@"); return n }
	items := []Failure{{"rg@15", "1"}, {"jq@1.7", "2"}, {"fzf", "3"}}
	order := []string{"fzf", "jq", "rg@15"}

	buf := capture(t, "")
	Failures("package", items, order, trim)
	if got := buf.String(); !strings.HasSuffix(got, "fzf    3\njq@1.7 2\nrg@15  1\n") {
		t.Errorf("with base: got %q", got)
	}

	buf = capture(t, "")
	Failures("package", items, order, nil)
	if got := buf.String(); !strings.HasSuffix(got, "fzf    3\nrg@15  1\njq@1.7 2\n") {
		t.Errorf("without base: got %q", got)
	}
}

func TestFailures_ExactNameWinsOverBase(t *testing.T) {
	trim := func(s string) string { n, _, _ := strings.Cut(s, "@"); return n }
	buf := capture(t, "")
	Failures("package", []Failure{{"jq", "1"}, {"jq@1.7", "2"}}, []string{"jq@1.7", "jq"}, trim)
	if got := buf.String(); !strings.HasSuffix(got, "jq@1.7 2\njq     1\n") {
		t.Errorf("got %q", got)
	}
}

func TestFailures_NothingFailedPrintsNothing(t *testing.T) {
	buf := capture(t, "")
	Failures("package", nil, []string{"fzf"}, nil)
	if buf.Len() != 0 {
		t.Errorf("got %q, want nothing", buf.String())
	}
}

func TestFailures_BlankBeforeItOnlyWhenSomethingPrinted(t *testing.T) {
	buf := capture(t, "")
	Out("work")
	Failures("package", []Failure{{"fzf", "x"}}, nil, nil)
	if got := buf.String(); !strings.HasPrefix(got, "work\n\n✗ 1 package(s) failed\n") {
		t.Errorf("got %q", got)
	}
}

// TestFailures_NoBlankOfItsOwnAfter: the step after it asks for its own blank,
// and a run that ends on the table ends without one.
func TestFailures_NoBlankOfItsOwnAfter(t *testing.T) {
	buf := capture(t, "")
	Failures("package", []Failure{{"deno", "file locked"}}, nil, nil)
	if got := buf.String(); strings.HasSuffix(got, "\n\n") {
		t.Errorf("got %q, unexpected trailing blank line", got)
	}
	Out("same step")
	Break()
	Out("next step")
	if got := buf.String(); !strings.HasSuffix(got, "file locked\nsame step\n\nnext step\n") {
		t.Errorf("got %q, want no blank after the table, and the next step's own before it", got)
	}
}

// TestStepEnd: the next item's output starts after a blank once a prompt was
// answered, runs tight when nothing was read, and a StepEnd never stacks.
func TestStepEnd(t *testing.T) {
	buf := capture(t, "\n")
	Out("a: found")
	StepEnd()
	Out("b: found")
	_, _ = Prompt(func() (string, error) { return ReadLine("b? "), nil })
	Out("b: done")
	StepEnd()
	StepEnd()
	Out("c: found")
	StepEnd()
	Out("d: found")
	want := "a: found\nb: found\n\nb? b: done\n\nc: found\nd: found\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// TestStepEnd_NotAfterConfirm: the work a confirm lets through runs right
// under its answer, as Confirm promises, even across a StepEnd.
func TestStepEnd_NotAfterConfirm(t *testing.T) {
	buf := capture(t, "\n")
	Out("a")
	_ = Confirm("go")
	StepEnd()
	Out("b")
	want := "a\n\ngo [[y]/n]: b\n"
	if got := buf.String(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestBytes(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 2267912: "2.2 MB", 91681912: "87.4 MB"} {
		if got := Bytes(n); got != want {
			t.Errorf("Bytes(%d) = %q, want %q", n, got, want)
		}
	}
}
