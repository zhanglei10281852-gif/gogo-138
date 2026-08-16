package plan

import (
	"fmt"
	"math"
	"testing"

	"aliquot/internal/labware"
)

// TestSerialDilutionHitsItsFactor checks the arithmetic a dilution series is
// built on. A stage is filled with diluent, the carried volume is added to it,
// the stage is blended and the same carried volume moves on, so the stage
// dilutes by (diluent + carried) / carried. To hit a factor f with a carried
// volume v the diluent has to be v times f minus one, and the whole series ends
// at f to the power of the number of stages. Everything downstream - the
// reported factor, the well volumes and how much the trough gives up - follows
// from that one number.
func TestSerialDilutionHitsItsFactor(t *testing.T) {
	cases := []struct {
		factor  float64
		stages  int
		volume  float64
		diluent float64
		final   float64
	}{
		{factor: 2, stages: 6, volume: 50, diluent: 50, final: 64},
		{factor: 2, stages: 4, volume: 30, diluent: 30, final: 16},
		{factor: 4, stages: 4, volume: 30, diluent: 90, final: 256},
		{factor: 10, stages: 3, volume: 20, diluent: 180, final: 1000},
		{factor: 2.5, stages: 3, volume: 40, diluent: 60, final: 15.625},
	}

	for _, tc := range cases {
		text := buildDilution(tc.factor, tc.stages, tc.volume)
		pl, _ := compile(t, text)

		if len(pl.Stages) != tc.stages {
			t.Fatalf("1:%g in %d stages produced %d stages", tc.factor, tc.stages, len(pl.Stages))
		}
		expected := 1.0
		for index, stage := range pl.Stages {
			if math.Abs(stage.DiluentUL-tc.diluent) > 0.05 {
				t.Fatalf("1:%g carrying %g ul needs %g ul of diluent per stage, stage %d takes %g",
					tc.factor, tc.volume, tc.diluent, index+1, stage.DiluentUL)
			}
			if math.Abs(stage.CarriedUL-tc.volume) > 0.05 {
				t.Fatalf("stage %d carries %g ul, want %g", index+1, stage.CarriedUL, tc.volume)
			}
			if math.Abs(stage.Factor-tc.factor) > 0.01 {
				t.Fatalf("stage %d dilutes by %g, want %g", index+1, stage.Factor, tc.factor)
			}
			expected *= tc.factor
			if math.Abs(stage.Cumulative-expected) > 0.05 {
				t.Fatalf("after stage %d the series is 1:%g, want 1:%g",
					index+1, stage.Cumulative, expected)
			}
		}
		if last := pl.Stages[len(pl.Stages)-1].Cumulative; math.Abs(last-tc.final) > 0.05 {
			t.Fatalf("1:%g in %d stages ends at 1:%g, want 1:%g", tc.factor, tc.stages, last, tc.final)
		}

		// A stage well holds the diluent plus the carried volume at its fullest,
		// and keeps the diluent's worth once the next stage has been served.
		full := tc.diluent + tc.volume
		for index, stage := range pl.Stages {
			liquid, ok := pl.Level(stage.Item, stage.Well)
			if !ok {
				t.Fatalf("stage %d well %s has no level", index+1, stage.Well)
			}
			if math.Abs(liquid.Peak-full) > 0.05 {
				t.Fatalf("stage %d well %s peaks at %g ul, want %g", index+1, stage.Well, liquid.Peak, full)
			}
			want := tc.diluent
			if index == len(pl.Stages)-1 {
				want = full
			}
			if math.Abs(liquid.VolumeUL-want) > 0.05 {
				t.Fatalf("stage %d well %s is left with %g ul, want %g",
					index+1, stage.Well, liquid.VolumeUL, want)
			}
		}

		// The trough gives up exactly the diluent the stages need.
		trough, ok := pl.Level("buf", labware.Well{Row: 0, Col: 1})
		if !ok {
			t.Fatal("the trough has no level")
		}
		used := 9000 - trough.VolumeUL
		wantUsed := tc.diluent * float64(tc.stages)
		if math.Abs(used-wantUsed) > 0.05 {
			t.Fatalf("1:%g in %d stages drew %g ul of diluent, want %g",
				tc.factor, tc.stages, used, wantUsed)
		}
	}
}

func buildDilution(factor float64, stages int, volume float64) string {
	plate, _ := labware.Of(labware.Plate96)
	end, ok := plate.WellAt(stages - 1)
	if !ok {
		panic("a 96 well plate cannot hold that many stages in one column")
	}
	return fmt.Sprintf(`PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TROUGH buf SLOT 5
TIPS tb SLOT 9
TIPPOLICY per-source
FILL src A1 2000 OF standard
FILL buf A1 9000 OF diluent
DILUTE %g STAGES %d VOLUME %g FROM src A1 ALONG dst A1..%s WITH buf A1
`, factor, stages, volume, end)
}
