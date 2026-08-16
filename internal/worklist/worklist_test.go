package worklist

import (
	"strings"
	"testing"

	"aliquot/internal/check"
	"aliquot/internal/deck"
	"aliquot/internal/plan"
	"aliquot/internal/script"
)

func build(t *testing.T, text string) (*script.Protocol, *plan.Plan, *deck.Deck) {
	t.Helper()
	proto, err := script.Parse("test", text)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, err := plan.Layout(proto)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}
	pl, err := plan.Compile(proto, d)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return proto, pl, d
}

const copyScript = `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY per-aspirate
FILL src A1..C1 120 OF sample
TRANSFER 20 FROM src A1..C1 TO dst A1..C1
`

func TestEmit(t *testing.T) {
	_, pl, d := build(t, copyScript)
	out := Emit(pl, d)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	// two header lines plus one line per move
	if len(lines) != 2+len(pl.Steps) {
		t.Fatalf("the worklist has %d lines for %d moves", len(lines), len(pl.Steps))
	}
	if !strings.HasPrefix(lines[0], "# worklist for test") {
		t.Fatalf("the first line is %q", lines[0])
	}
	if !strings.Contains(out, "from tb A1") {
		t.Fatalf("the worklist does not say where the first tip comes from:\n%s", out)
	}
	for _, want := range []string{" asp ", " dsp ", " tip ", " drop "} {
		if !strings.Contains(out, want) {
			t.Fatalf("the worklist has no %q line:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "sample") {
		t.Fatalf("the worklist does not name the reagent:\n%s", out)
	}
	if strings.Contains(out, "no box holds") {
		t.Fatalf("every tip should have a box:\n%s", out)
	}
}

func TestSummary(t *testing.T) {
	_, pl, d := build(t, copyScript)
	out := Summary(pl, d)
	for _, want := range []string{
		"protocol      test", "tip policy    per-aspirate", "statements    1",
		"aspirates     3", "tips needed   3 of 96", "src, dst, tb",
		"slot  1", "96 well plate", "96 tip box",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the summary has no %q:\n%s", want, out)
		}
	}
}

func TestDeclared(t *testing.T) {
	proto, _, _ := build(t, `PLATE src 96 SLOT 1
PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL src A1 300 OF standard
FILL buf A1 9000 OF diluent
TRANSFER 25 FROM buf A1 TO dst A1..H2
DILUTE 2 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A5..D5 WITH buf A1
MIX dst A1..H1 2 TIMES 15
`)
	out := Declared(proto)
	if !strings.Contains(out, "declares 3 statements") {
		t.Fatalf("the echo does not count the statements:\n%s", out)
	}
	for _, want := range []string{
		"transfer 25.0 ul  from buf A1  to dst A1..H2",
		"dilute 1:2 in 4 stages of 30.0 ul  from src A1  along dst A5..D5  with buf A1",
		"mix dst A1..H1  2 times 15.0 ul",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("the echo has no %q:\n%s", want, out)
		}
	}
}

func TestLevels(t *testing.T) {
	_, pl, _ := build(t, copyScript)
	out := Levels(pl)
	if !strings.Contains(out, "src (96 well plate)") || !strings.Contains(out, "dst (96 well plate)") {
		t.Fatalf("the levels do not name the labware:\n%s", out)
	}
	if !strings.Contains(out, "100.0 ul") {
		t.Fatalf("src should be left with 100 ul:\n%s", out)
	}
	if !strings.Contains(out, "20.0 ul") {
		t.Fatalf("dst should hold 20 ul:\n%s", out)
	}
	// A well nobody drew from has no low water mark.
	if !strings.Contains(out, "low       -") {
		t.Fatalf("destination wells should have no low water mark:\n%s", out)
	}
}

func TestTips(t *testing.T) {
	_, pl, d := build(t, copyScript)
	report := check.Validate(pl, d)
	out := Tips(pl, report)
	if !strings.Contains(out, "tips needed 3, deck holds 96") {
		t.Fatalf("the tip report starts %q", firstLine(out))
	}
	if !strings.Contains(out, "tb       slot  9    3 of  96 tips") {
		t.Fatalf("the tip report does not describe the box:\n%s", out)
	}
	if !strings.Contains(out, "sample") {
		t.Fatalf("the tip report does not say what the tips carried:\n%s", out)
	}
}

func TestDilutions(t *testing.T) {
	_, pl, _ := build(t, copyScript)
	if got := Dilutions(pl); !strings.Contains(got, "no serial dilution") {
		t.Fatalf("a plate copy lays no series, got %q", got)
	}

	_, series, _ := build(t, `PLATE src 96 SLOT 1
PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL src A1 300 OF standard
FILL buf A1 9000 OF diluent
DILUTE 2 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A1..D1 WITH buf A1
`)
	out := Dilutions(series)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 5 {
		t.Fatalf("a four stage series should give a header and four rows:\n%s", out)
	}
	if !strings.Contains(lines[0], "cumulative") {
		t.Fatalf("the header is %q", lines[0])
	}
	for i, line := range lines[1:] {
		if !strings.Contains(line, "dst") {
			t.Fatalf("row %d is %q", i, line)
		}
	}
}

func TestFindings(t *testing.T) {
	_, pl, d := build(t, copyScript)
	clean := check.Validate(pl, d)
	out := Findings(clean)
	if !strings.Contains(out, "verdict clean") || !strings.Contains(out, "no findings") {
		t.Fatalf("a clean report reads:\n%s", out)
	}

	_, bad, badDeck := build(t, `PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 60 FROM buf A1 TO dst A1
TRANSFER 60 FROM buf A1 TO dst A1
`)
	report := check.Validate(bad, badDeck)
	out = Findings(report)
	if !strings.Contains(out, "verdict error") {
		t.Fatalf("an overflowing report reads:\n%s", out)
	}
	if !strings.Contains(out, "rules overflow") {
		t.Fatalf("the report does not name the rule:\n%s", out)
	}
	if !strings.Contains(out, "error   overflow") {
		t.Fatalf("the finding line is missing:\n%s", out)
	}
}

func TestReagents(t *testing.T) {
	_, pl, _ := build(t, copyScript)
	out := Reagents(pl)
	if !strings.Contains(out, "sample") {
		t.Fatalf("the reagent list is:\n%s", out)
	}
	if !strings.Contains(out, "src in 3 wells") || !strings.Contains(out, "dst in 3 wells") {
		t.Fatalf("the reagent spread is wrong:\n%s", out)
	}

	_, quiet, _ := build(t, `PLATE dst 96 SLOT 1
TIPS tb SLOT 9
MIX dst A1 1 TIMES 5
`)
	if got := Reagents(quiet); !strings.Contains(got, "names no reagents") {
		t.Fatalf("a protocol with no fills gives %q", got)
	}
}

func firstLine(text string) string {
	if cut := strings.IndexByte(text, '\n'); cut >= 0 {
		return text[:cut]
	}
	return text
}
