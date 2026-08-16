package check

import (
	"strings"
	"testing"

	"aliquot/internal/deck"
	"aliquot/internal/plan"
	"aliquot/internal/script"
)

func validate(t *testing.T, text string) (Report, *plan.Plan) {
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
	return Validate(pl, d), pl
}

func rules(report Report) map[string]int {
	out := make(map[string]int)
	for _, f := range report.Findings {
		out[f.Rule]++
	}
	return out
}

func message(report Report, rule string) string {
	for _, f := range report.Findings {
		if f.Rule == rule {
			return f.Message
		}
	}
	return ""
}

func TestCleanRun(t *testing.T) {
	report, pl := validate(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY per-aspirate
FILL src A1..H1 120 OF sample
TRANSFER 20 FROM src A1..H1 TO dst A1..H1
`)
	if !report.OK() {
		t.Fatalf("a plain plate copy should be clean, got %+v", report.Findings)
	}
	if report.Worst() != "clean" {
		t.Fatalf("the verdict is %s", report.Worst())
	}
	if report.Errors() != 0 || report.Warnings() != 0 {
		t.Fatalf("%d errors and %d warnings", report.Errors(), report.Warnings())
	}
	if len(report.Fired()) != 0 {
		t.Fatalf("rules fired: %v", report.Fired())
	}
	if report.Steps != len(pl.Steps) || report.Tips != pl.Tips || report.Aspirates != pl.Aspirates {
		t.Fatalf("the report does not match the plan: %+v", report)
	}
	if report.TipCapacity != 96 {
		t.Fatalf("the deck holds %d tips", report.TipCapacity)
	}
	if len(report.Boxes) != 1 {
		t.Fatalf("%d tip boxes", len(report.Boxes))
	}
	box := report.Boxes[0]
	if box.ID != "tb" || box.Slot != 9 || box.Used != pl.Tips || box.Of != deck.TipsPerBox {
		t.Fatalf("the tip box is %+v", box)
	}
}

func TestOverflow(t *testing.T) {
	report, _ := validate(t, `PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 60 FROM buf A1 TO dst A1
TRANSFER 60 FROM buf A1 TO dst A1
`)
	if rules(report)["overflow"] != 1 {
		t.Fatalf("120 ul in a 384 well should overflow, got %+v", report.Findings)
	}
	got := message(report, "overflow")
	for _, want := range []string{"dst A1", "120.0", "110", "384 well plate"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the overflow message %q says nothing about %q", got, want)
		}
	}
	if report.Errors() == 0 || report.Worst() != Error {
		t.Fatalf("an overflow is an error, verdict %s", report.Worst())
	}
}

func TestDrawnPastEmpty(t *testing.T) {
	report, _ := validate(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY per-aspirate
FILL src A1 100 OF sample
TRANSFER 250 FROM src A1 TO dst A1
`)
	if rules(report)["empty"] != 1 {
		t.Fatalf("drawing 250 out of 100 should be reported, got %+v", report.Findings)
	}
	got := message(report, "empty")
	if !strings.Contains(got, "src A1") || !strings.Contains(got, "150.0") {
		t.Fatalf("the message is %q", got)
	}
	// A well drawn past empty is not also reported for dead volume.
	if rules(report)["dead-volume"] != 0 {
		t.Fatalf("an empty well should not also be a dead volume finding: %+v", report.Findings)
	}
}

func TestDeadVolume(t *testing.T) {
	report, _ := validate(t, `PLATE dst 96 SLOT 1
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 1900 OF buffer
TRANSFER 50 FROM buf A1 TO dst A1..H1
TRANSFER 50 FROM buf A1 TO dst A1..H2
`)
	if rules(report)["dead-volume"] != 1 {
		t.Fatalf("a trough drawn to 700 ul should be a dead volume warning, got %+v", report.Findings)
	}
	got := message(report, "dead-volume")
	for _, want := range []string{"buf A1", "700.0", "800", "trough"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the dead volume message %q says nothing about %q", got, want)
		}
	}
	if report.Warnings() != 1 || report.Errors() != 0 {
		t.Fatalf("%d warnings and %d errors", report.Warnings(), report.Errors())
	}
	if report.Worst() != Warning {
		t.Fatalf("the verdict is %s", report.Worst())
	}
	if report.OK() {
		t.Fatal("a warning is still a finding")
	}
}

func TestCarryover(t *testing.T) {
	report, _ := validate(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY reuse
FILL src A1 200 OF alpha
FILL src A2 200 OF beta
TRANSFER 20 FROM src A1 TO dst A1
TRANSFER 20 FROM src A2 TO dst A2
`)
	if rules(report)["carryover"] != 1 {
		t.Fatalf("one tip carrying two reagents should be reported, got %+v", report.Findings)
	}
	got := message(report, "carryover")
	for _, want := range []string{"tip 1", "alpha", "beta"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the carryover message %q says nothing about %q", got, want)
		}
	}

	// A fresh tip per source carries nothing over.
	clean, _ := validate(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY per-source
FILL src A1 200 OF alpha
FILL src A2 200 OF beta
TRANSFER 20 FROM src A1 TO dst A1
TRANSFER 20 FROM src A2 TO dst A2
`)
	if rules(clean)["carryover"] != 0 {
		t.Fatalf("a fresh tip per source should carry nothing over, got %+v", clean.Findings)
	}
}

func TestMixVolume(t *testing.T) {
	report, _ := validate(t, `PLATE dst 96 SLOT 1
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM buf A1 TO dst A1
MIX dst A1 2 TIMES 80
`)
	if rules(report)["mix-volume"] != 1 {
		t.Fatalf("mixing 80 ul in a well holding 20 should be reported, got %+v", report.Findings)
	}
	got := message(report, "mix-volume")
	for _, want := range []string{"80.0", "dst A1", "20.0"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the mix message %q says nothing about %q", got, want)
		}
	}
	for _, f := range report.Findings {
		if f.Rule == "mix-volume" && f.Line == 0 {
			t.Fatal("a mix finding should name the line it came from")
		}
	}
}

func TestFindingsAreOrderedByRule(t *testing.T) {
	report, _ := validate(t, `PLATE src 96 SLOT 1
PLATE dst 384 SLOT 2
TIPS tb SLOT 9
TIPPOLICY reuse
FILL src A1 100 OF alpha
FILL src A2 100 OF beta
TRANSFER 70 FROM src A1 TO dst A1
TRANSFER 70 FROM src A2 TO dst A1
`)
	fired := report.Fired()
	if len(fired) < 2 {
		t.Fatalf("this run should trip several rules, got %v (%+v)", fired, report.Findings)
	}
	order := make(map[string]int)
	for i, rule := range Rules() {
		order[rule] = i
	}
	last := -1
	for _, f := range report.Findings {
		if order[f.Rule] < last {
			t.Fatalf("findings are out of rule order: %+v", report.Findings)
		}
		last = order[f.Rule]
	}
	if len(Rules()) != 6 {
		t.Fatalf("there are %d rules", len(Rules()))
	}
}

func TestWellMap(t *testing.T) {
	_, pl := validate(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
FILL src A1..C1 100 OF sample
TRANSFER 20 FROM src A1..C1 TO dst A1..C1
`)
	drawn := WellMap(pl, "dst")
	if !strings.Contains(drawn, "96 well plate") {
		t.Fatalf("the map has no header:\n%s", drawn)
	}
	lines := strings.Split(strings.TrimRight(drawn, "\n"), "\n")
	// header, column numbers and eight rows
	if len(lines) != 10 {
		t.Fatalf("the map has %d lines:\n%s", len(lines), drawn)
	}
	if !strings.Contains(lines[2], "20.0") {
		t.Fatalf("row A should show 20.0:\n%s", lines[2])
	}
	if !strings.Contains(lines[5], ".") {
		t.Fatalf("row D should be untouched:\n%s", lines[5])
	}
	if got := WellMap(pl, "nope"); !strings.Contains(got, "not in the protocol") {
		t.Fatalf("an unknown labware map is %q", got)
	}
}
