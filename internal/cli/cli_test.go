package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestUsage(t *testing.T) {
	code, _, errOut := run()
	if code != ExitFailed {
		t.Fatalf("no command exits %d", code)
	}
	if !strings.Contains(errOut, "usage: aliquot") {
		t.Fatalf("the usage was not printed: %q", errOut)
	}
	code, out, _ := run("help")
	if code != ExitOK || !strings.Contains(out, "exit codes") {
		t.Fatalf("help exits %d and prints %q", code, out)
	}
	for _, flag := range []string{"-h", "--help"} {
		if code, _, _ := run(flag); code != ExitOK {
			t.Fatalf("%s exits %d", flag, code)
		}
	}
	code, _, errOut = run("frobnicate")
	if code != ExitFailed || !strings.Contains(errOut, "is not a command") {
		t.Fatalf("an unknown command exits %d with %q", code, errOut)
	}
}

func TestProtocolsCommand(t *testing.T) {
	code, out, _ := run("protocols")
	if code != ExitOK {
		t.Fatalf("protocols exits %d", code)
	}
	for _, p := range Builtins() {
		if !strings.Contains(out, p.Name) {
			t.Fatalf("the list is missing %s:\n%s", p.Name, out)
		}
		if !strings.Contains(out, p.About) {
			t.Fatalf("the list does not describe %s:\n%s", p.Name, out)
		}
	}
	if len(Builtins()) < 5 {
		t.Fatalf("only %d example protocols ship with the tool", len(Builtins()))
	}
	if _, ok := Builtin("nope"); ok {
		t.Fatal("nope is not a built-in protocol")
	}
}

func TestBuiltinProtocolsParseAndCompile(t *testing.T) {
	// Every example either compiles or is refused with a clear reason: the
	// examples double as the fixtures the validator is exercised against.
	for _, p := range Builtins() {
		p := p
		t.Run(p.Name, func(t *testing.T) {
			code, out, errOut := run("declared", "-protocol", p.Name)
			switch code {
			case ExitOK:
				if !strings.Contains(out, "declares") {
					t.Fatalf("%s compiled but printed %q", p.Name, out)
				}
			case ExitFailed:
				if !strings.HasPrefix(errOut, "aliquot: ") {
					t.Fatalf("%s was refused with %q", p.Name, errOut)
				}
			default:
				t.Fatalf("%s exits %d", p.Name, code)
			}
		})
	}
}

func TestShowAndDeck(t *testing.T) {
	code, out, _ := run("show", "-protocol", "plate-copy")
	if code != ExitOK || !strings.Contains(out, "TRANSFER 20 FROM src A1..H1 TO dst A1..H1") {
		t.Fatalf("show exits %d and prints:\n%s", code, out)
	}
	code, out, _ = run("deck", "-protocol", "plate-copy")
	if code != ExitOK {
		t.Fatalf("deck exits %d", code)
	}
	for _, want := range []string{"row 1", "src(96)", "tb(tips)", "waste", "slot  9"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the deck drawing has no %q:\n%s", want, out)
		}
	}
}

func TestCompileAndCheckPlateCopy(t *testing.T) {
	code, out, _ := run("compile", "-protocol", "plate-copy")
	if code != ExitOK {
		t.Fatalf("compile exits %d", code)
	}
	if !strings.Contains(out, "# worklist for plate-copy, 32 moves, 8 tips") {
		t.Fatalf("the worklist header is %q", strings.SplitN(out, "\n", 2)[0])
	}
	code, out, _ = run("check", "-protocol", "plate-copy")
	if code != ExitOK {
		t.Fatalf("check exits %d:\n%s", code, out)
	}
	if !strings.Contains(out, "verdict clean") {
		t.Fatalf("plate-copy should be clean:\n%s", out)
	}
}

func TestCheckReportsFindings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "overflow.aliquot")
	body := `PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 60 FROM buf A1 TO dst A1
TRANSFER 60 FROM buf A1 TO dst A1
`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	code, out, _ := run("check", "-file", path)
	if code != ExitFindings {
		t.Fatalf("a protocol with findings exits %d:\n%s", code, out)
	}
	if !strings.Contains(out, "overflow") {
		t.Fatalf("the overflow was not reported:\n%s", out)
	}
}

func TestFileHandling(t *testing.T) {
	code, _, errOut := run("check", "-file", filepath.Join(t.TempDir(), "missing.aliquot"))
	if code != ExitFailed || !strings.Contains(errOut, "cannot read") {
		t.Fatalf("a missing file exits %d with %q", code, errOut)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "broken.aliquot")
	if err := os.WriteFile(path, []byte("WASH src A1\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	code, _, errOut = run("check", "-file", path)
	if code != ExitFailed || !strings.Contains(errOut, "line 1") {
		t.Fatalf("a broken file exits %d with %q", code, errOut)
	}

	code, _, errOut = run("check", "-protocol", "nope")
	if code != ExitFailed || !strings.Contains(errOut, "not a built-in protocol") {
		t.Fatalf("an unknown protocol exits %d with %q", code, errOut)
	}
}

func TestLevelsMapAndReagents(t *testing.T) {
	code, out, _ := run("levels", "-protocol", "plate-copy")
	if code != ExitOK || !strings.Contains(out, "src (96 well plate)") {
		t.Fatalf("levels exits %d and prints:\n%s", code, out)
	}

	code, out, _ = run("map", "-protocol", "plate-copy", "-labware", "dst")
	if code != ExitOK || !strings.Contains(out, "dst (96 well plate)") {
		t.Fatalf("map exits %d and prints:\n%s", code, out)
	}
	if !strings.Contains(out, "20.0") {
		t.Fatalf("the map does not show the transferred volume:\n%s", out)
	}

	// Without -labware the first labware is drawn.
	code, out, _ = run("map", "-protocol", "plate-copy")
	if code != ExitOK || !strings.Contains(out, "dst") {
		t.Fatalf("map with no labware exits %d and prints:\n%s", code, out)
	}

	code, _, errOut := run("map", "-protocol", "plate-copy", "-labware", "nope")
	if code != ExitFailed || !strings.Contains(errOut, "not labware in this protocol") {
		t.Fatalf("an unknown labware exits %d with %q", code, errOut)
	}

	code, out, _ = run("reagents", "-protocol", "plate-copy")
	if code != ExitOK || !strings.Contains(out, "sample") {
		t.Fatalf("reagents exits %d and prints:\n%s", code, out)
	}
}

func TestSummaryAndTips(t *testing.T) {
	code, out, _ := run("summary", "-protocol", "normalise")
	if code != ExitOK {
		t.Fatalf("summary exits %d", code)
	}
	for _, want := range []string{"protocol      normalise", "tip policy    per-source", "8 channel trough"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the summary has no %q:\n%s", want, out)
		}
	}

	code, out, _ = run("tips", "-protocol", "normalise")
	if code != ExitOK || !strings.Contains(out, "deck holds 96") {
		t.Fatalf("tips exits %d and prints:\n%s", code, out)
	}
}

func TestDiluteCommand(t *testing.T) {
	code, out, _ := run("dilute", "-protocol", "serial-dilution")
	if code != ExitOK {
		t.Fatalf("dilute exits %d:\n%s", code, out)
	}
	if !strings.Contains(out, "cumulative") {
		t.Fatalf("the dilution table has no header:\n%s", out)
	}
	rows := strings.Count(strings.TrimRight(out, "\n"), "\n")
	if rows != 6 {
		t.Fatalf("a six stage series printed %d rows:\n%s", rows, out)
	}

	code, out, _ = run("dilute", "-protocol", "plate-copy")
	if code != ExitFindings || !strings.Contains(out, "no serial dilution") {
		t.Fatalf("dilute on a plate copy exits %d and prints %q", code, out)
	}
}

func TestBadFlag(t *testing.T) {
	code, _, _ := run("check", "-nonsense")
	if code != ExitFailed {
		t.Fatalf("an unknown flag exits %d", code)
	}
}
