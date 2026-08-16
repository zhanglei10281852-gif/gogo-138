package plan

import (
	"math"
	"strings"
	"testing"

	"aliquot/internal/deck"
	"aliquot/internal/labware"
	"aliquot/internal/script"
)

func compile(t *testing.T, text string) (*Plan, *deck.Deck) {
	t.Helper()
	proto, err := script.Parse("test", text)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, err := Layout(proto)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}
	pl, err := Compile(proto, d)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return pl, d
}

func TestSplit(t *testing.T) {
	cases := []struct {
		total float64
		parts int
	}{
		{20, 1}, {200, 1}, {201, 2}, {400, 2}, {450, 3}, {1000, 5}, {1001, 6},
	}
	for _, tc := range cases {
		got := Split(tc.total)
		if len(got) != tc.parts {
			t.Fatalf("Split(%g) made %d parts: %v", tc.total, len(got), got)
		}
		sum := 0.0
		for _, part := range got {
			if part <= 0 {
				t.Fatalf("Split(%g) made a part of %g", tc.total, part)
			}
			if part > TipCapacityUL+0.05 {
				t.Fatalf("Split(%g) made a part of %g, more than a tip holds", tc.total, part)
			}
			sum += part
		}
		if math.Abs(sum-tc.total) > 0.05 {
			t.Fatalf("Split(%g) adds up to %g", tc.total, sum)
		}
	}
	if Split(0) != nil || Split(-5) != nil {
		t.Fatal("there is nothing to split in a volume of zero or less")
	}
}

func TestGroupSize(t *testing.T) {
	for volume, want := range map[float64]int{20: 8, 25: 8, 50: 4, 70: 2, 100: 2, 150: 1, 250: 0} {
		if got := GroupSize(volume); got != want {
			t.Fatalf("GroupSize(%g)=%d want %d", volume, got, want)
		}
	}
	if GroupSize(0) != 0 {
		t.Fatal("a volume of zero feeds nothing")
	}
}

func TestLayout(t *testing.T) {
	proto, err := script.Parse("x", `PLATE src 96 SLOT 1
TIPS tb SLOT 9
FILL src A1 100 OF s
MIX src A1 1 TIMES 10
`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, err := Layout(proto)
	if err != nil {
		t.Fatalf("layout: %v", err)
	}
	if !d.Has("src") || !d.Has("tb") {
		t.Fatal("the deck is missing labware the protocol declared")
	}

	// A deck without a tip box cannot run anything.
	noTips, err := script.Parse("x", "PLATE src 96 SLOT 1\nFILL src A1 100 OF s\nMIX src A1 1 TIMES 10\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := Layout(noTips); err == nil || !strings.Contains(err.Error(), "no tip box") {
		t.Fatalf("a deck with no tip box gave %v", err)
	}

	// A layout the deck refuses is reported with the line it came from.
	clash, err := script.Parse("x", "PLATE src 96 SLOT 1\nPLATE dst 96 SLOT 1\nTIPS tb SLOT 9\nFILL src A1 1 OF s\nMIX src A1 1 TIMES 1\n")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, err := Layout(clash); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("two plates on slot 1 gave %v", err)
	}
}

func TestOneToOneTransfer(t *testing.T) {
	pl, _ := compile(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY per-aspirate
FILL src A1..H1 120 OF sample
TRANSFER 20 FROM src A1..H1 TO dst A1..H1
`)
	if pl.Tips != 8 {
		t.Fatalf("a fresh tip per aspirate over 8 wells used %d tips", pl.Tips)
	}
	if pl.Aspirates != 8 {
		t.Fatalf("%d aspirates", pl.Aspirates)
	}
	// tip, asp, dsp, drop for each of the eight wells.
	if len(pl.Steps) != 32 {
		t.Fatalf("%d moves", len(pl.Steps))
	}
	counts := actionCounts(pl)
	if counts[PickTip] != 8 || counts[DropTip] != 8 || counts[Aspirate] != 8 || counts[Dispense] != 8 {
		t.Fatalf("the moves are %v", counts)
	}
	if pl.Steps[0].Action != PickTip || pl.Steps[len(pl.Steps)-1].Action != DropTip {
		t.Fatal("a run starts by picking a tip and ends by dropping one")
	}
	for i, step := range pl.Steps {
		if step.Index != i+1 {
			t.Fatalf("move %d is numbered %d", i, step.Index)
		}
		if step.Tip == 0 {
			t.Fatalf("move %d has no tip", step.Index)
		}
	}
	a1 := labware.Well{Row: 0, Col: 1}
	if liquid, ok := pl.Level("src", a1); !ok || liquid.VolumeUL != 100 {
		t.Fatalf("src A1 holds %+v", liquid)
	}
	if liquid, ok := pl.Level("dst", a1); !ok || liquid.VolumeUL != 20 {
		t.Fatalf("dst A1 holds %+v", liquid)
	}
	if liquid, _ := pl.Level("dst", a1); len(liquid.Reagents) != 1 || liquid.Reagents[0] != "sample" {
		t.Fatalf("dst A1 holds %v", liquid.Reagents)
	}
	if liquid, _ := pl.Level("src", a1); !liquid.Drawn || liquid.Low != 100 {
		t.Fatalf("src A1 low water mark is %+v", liquid)
	}
	if liquid, _ := pl.Level("dst", a1); liquid.Drawn {
		t.Fatal("dst A1 was never aspirated from")
	}
}

func TestMultiDispenseGroupsAndSerpentine(t *testing.T) {
	pl, _ := compile(t, `PLATE dst 96 SLOT 1
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM buf A1 TO dst A1..H2
`)
	// Sixteen destinations at 20 ul is two aspirates of eight dispenses.
	if pl.Aspirates != 2 {
		t.Fatalf("%d aspirates", pl.Aspirates)
	}
	if pl.Tips != 1 {
		t.Fatalf("one source and one reagent should need %d tip, used %d", 1, pl.Tips)
	}
	var aspirates []Step
	var dispensed []string
	for _, step := range pl.Steps {
		switch step.Action {
		case Aspirate:
			aspirates = append(aspirates, step)
		case Dispense:
			dispensed = append(dispensed, step.Well.String())
		}
	}
	for _, asp := range aspirates {
		if asp.VolumeUL != 160 {
			t.Fatalf("an aspirate feeding eight wells drew %g ul", asp.VolumeUL)
		}
		if asp.Note != "8 dispenses" {
			t.Fatalf("the aspirate note is %q", asp.Note)
		}
	}
	if len(dispensed) != 16 {
		t.Fatalf("%d dispenses", len(dispensed))
	}
	// The first group runs down column 1, the second group comes back up
	// column 2, because the head walks a serpentine.
	if dispensed[0] != "A1" || dispensed[7] != "H1" {
		t.Fatalf("the first group is %v", dispensed[:8])
	}
	if dispensed[8] != "H2" || dispensed[15] != "A2" {
		t.Fatalf("the second group is %v", dispensed[8:])
	}
	for _, well := range dispensed {
		w, err := labware.ParseWell(well)
		if err != nil {
			t.Fatalf("dispensed into %q: %v", well, err)
		}
		if liquid, ok := pl.Level("dst", w); !ok || liquid.VolumeUL != 20 {
			t.Fatalf("dst %s holds %+v", well, liquid)
		}
	}
	if liquid, ok := pl.Level("buf", labware.Well{Row: 0, Col: 1}); !ok || liquid.VolumeUL != 8680 {
		t.Fatalf("the trough holds %+v", liquid)
	}
}

func TestBigTransferIsSplit(t *testing.T) {
	pl, _ := compile(t, `PLATE dst 24 SLOT 3
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF media
TRANSFER 450 FROM buf A1 TO dst A1..D1
`)
	// 450 ul is three aspirates of 150 for each of four wells.
	if pl.Aspirates != 12 {
		t.Fatalf("%d aspirates", pl.Aspirates)
	}
	for _, step := range pl.Steps {
		if step.Action == Aspirate && step.VolumeUL != 150 {
			t.Fatalf("an aspirate drew %g ul, more than a tip holds", step.VolumeUL)
		}
	}
	if liquid, ok := pl.Level("dst", labware.Well{Row: 0, Col: 1}); !ok || liquid.VolumeUL != 450 {
		t.Fatalf("dst A1 holds %+v", liquid)
	}
}

func TestTipPolicies(t *testing.T) {
	body := `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY %s
FILL src A1..D1 200 OF sample
TRANSFER 20 FROM src A1..D1 TO dst A1..D1
`
	for policy, want := range map[string]int{"per-aspirate": 4, "per-source": 4, "reuse": 1} {
		pl, _ := compile(t, strings.Replace(body, "%s", policy, 1))
		if pl.Tips != want {
			t.Fatalf("%s used %d tips, want %d", policy, pl.Tips, want)
		}
	}

	// One source feeding many wells keeps its tip under per-source.
	pl, _ := compile(t, `PLATE dst 96 SLOT 1
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM buf A1 TO dst A1..H1
TRANSFER 20 FROM buf A1 TO dst A1..H2
`)
	if pl.Tips != 1 {
		t.Fatalf("the same source and reagent used %d tips", pl.Tips)
	}
}

func TestTipUses(t *testing.T) {
	pl, _ := compile(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
TIPPOLICY reuse
FILL src A1 200 OF alpha
FILL src A2 200 OF beta
TRANSFER 20 FROM src A1 TO dst A1
TRANSFER 20 FROM src A2 TO dst A2
`)
	if len(pl.TipUses) != 1 {
		t.Fatalf("%d tips were used", len(pl.TipUses))
	}
	use := pl.TipUses[0]
	if use.Tip != 1 || use.Aspirates != 2 {
		t.Fatalf("the tip is %+v", use)
	}
	if len(use.Reagents) != 2 || use.Reagents[0] != "alpha" || use.Reagents[1] != "beta" {
		t.Fatalf("the tip carried %v", use.Reagents)
	}
}

func TestDilute(t *testing.T) {
	pl, _ := compile(t, `PLATE src 96 SLOT 1
PLATE dst 384 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL src A1 300 OF standard
FILL buf A1 9000 OF diluent
DILUTE 2 STAGES 6 VOLUME 40 FROM src A1 ALONG dst A1..F1 WITH buf A1
`)
	if len(pl.Stages) != 6 {
		t.Fatalf("%d stages", len(pl.Stages))
	}
	previous := 0.0
	for i, stage := range pl.Stages {
		if stage.Item != "dst" {
			t.Fatalf("stage %d is in %s", i, stage.Item)
		}
		if stage.CarriedUL != 40 {
			t.Fatalf("stage %d carries %g ul", i, stage.CarriedUL)
		}
		if stage.DiluentUL <= 0 {
			t.Fatalf("stage %d takes %g ul of diluent", i, stage.DiluentUL)
		}
		if stage.Factor <= 1 {
			t.Fatalf("stage %d dilutes by %g, which is no dilution", i, stage.Factor)
		}
		if stage.Cumulative <= previous {
			t.Fatalf("stage %d is cumulatively %g after %g", i, stage.Cumulative, previous)
		}
		previous = stage.Cumulative
	}
	if pl.Stages[0].Well.String() != "A1" || pl.Stages[5].Well.String() != "F1" {
		t.Fatalf("the series runs %s to %s", pl.Stages[0].Well, pl.Stages[5].Well)
	}
	// The stock is only drawn once; every later stage comes from the well before it.
	stockDraws := 0
	for _, step := range pl.Steps {
		if step.Action == Aspirate && step.Item == "src" {
			stockDraws++
		}
	}
	if stockDraws != 1 {
		t.Fatalf("the stock was drawn %d times", stockDraws)
	}
	if liquid, ok := pl.Level("src", labware.Well{Row: 0, Col: 1}); !ok || liquid.VolumeUL != 260 {
		t.Fatalf("the stock well holds %+v", liquid)
	}
	// Every stage well is blended after it is filled.
	blends := 0
	for _, step := range pl.Steps {
		if step.Action == MixCycle && step.Note == "blend" {
			blends++
		}
	}
	if blends != 6 {
		t.Fatalf("%d stage wells were blended", blends)
	}
}

func TestMix(t *testing.T) {
	pl, _ := compile(t, `PLATE dst 96 SLOT 1
TIPS tb SLOT 9
TIPPOLICY per-source
FILL dst A1..D1 100 OF sample
MIX dst A1..D1 3 TIMES 40
`)
	cycles := 0
	for _, step := range pl.Steps {
		if step.Action == MixCycle {
			cycles++
			if step.VolumeUL != 40 {
				t.Fatalf("a mix cycle moved %g ul", step.VolumeUL)
			}
			if !strings.HasPrefix(step.Note, "cycle ") {
				t.Fatalf("a mix cycle is noted as %q", step.Note)
			}
		}
	}
	if cycles != 12 {
		t.Fatalf("%d mix cycles for four wells three times", cycles)
	}
	// Mixing does not change the volume.
	if liquid, ok := pl.Level("dst", labware.Well{Row: 0, Col: 1}); !ok || liquid.VolumeUL != 100 {
		t.Fatalf("dst A1 holds %+v after mixing", liquid)
	}
	if pl.Tips != 4 {
		t.Fatalf("mixing four wells used %d tips", pl.Tips)
	}
}

func TestCompileRejectsUnknownProtocol(t *testing.T) {
	if _, err := Compile(nil, deck.New()); err == nil {
		t.Fatal("there is nothing to compile")
	}
}

func TestItemsAndTouchedWells(t *testing.T) {
	pl, _ := compile(t, `PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS tb SLOT 9
FILL src A1..C1 100 OF sample
TRANSFER 20 FROM src A1..C1 TO dst A1..C1
`)
	items := pl.Items()
	if len(items) != 2 || items[0] != "dst" || items[1] != "src" {
		t.Fatalf("the plan touched %v", items)
	}
	wells := pl.TouchedWells("src")
	if len(wells) != 3 || wells[0].String() != "A1" || wells[2].String() != "C1" {
		t.Fatalf("the plan touched %v of src", wells)
	}
	if pl.TouchedWells("nope") != nil {
		t.Fatal("untouched labware has no wells")
	}
	if _, ok := pl.Level("nope", labware.Well{}); ok {
		t.Fatal("untouched labware has no levels")
	}
	if _, ok := pl.Level("src", labware.Well{Row: 7, Col: 12}); ok {
		t.Fatal("src H12 was never touched")
	}
	if _, ok := pl.Geometry("dst"); !ok {
		t.Fatal("dst should have a geometry")
	}
}

func actionCounts(pl *Plan) map[Action]int {
	out := make(map[Action]int)
	for _, step := range pl.Steps {
		out[step.Action]++
	}
	return out
}
