package script

import (
	"strings"
	"testing"

	"aliquot/internal/labware"
)

const full = `# a protocol that uses every command
PLATE  src 96  SLOT 1
PLATE  dst 384 SLOT 2
TROUGH buf     SLOT 5
TIPS   tb      SLOT 9
TIPPOLICY per-source
FILL src A1..H1 150 OF sample
FILL buf A1 9000 OF buffer
TRANSFER 25 FROM buf A1 TO dst A1..H1
DILUTE 2 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A3..D3 WITH buf A1
MIX dst A1..H1 3 TIMES 20
`

func TestParseFullProtocol(t *testing.T) {
	p, err := Parse("full", full)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Name != "full" {
		t.Fatalf("the protocol is named %q", p.Name)
	}
	if p.Policy != PerSource {
		t.Fatalf("the tip policy is %s", p.Policy)
	}
	if len(p.Placements) != 4 {
		t.Fatalf("%d placements: %+v", len(p.Placements), p.Placements)
	}
	if pl, ok := p.Placement("dst"); !ok || pl.Kind != labware.Plate384 || pl.Slot != 2 {
		t.Fatalf("dst is %+v", pl)
	}
	if geo, ok := p.Geometry("buf"); !ok || geo.Kind != labware.Trough {
		t.Fatalf("buf geometry is %+v", geo)
	}
	if _, ok := p.Geometry("missing"); ok {
		t.Fatal("missing labware has no geometry")
	}

	if len(p.Fills) != 2 {
		t.Fatalf("%d fills", len(p.Fills))
	}
	if p.Fills[0].Reagent != "sample" || len(p.Fills[0].Wells) != 8 || p.Fills[0].VolumeUL != 150 {
		t.Fatalf("the first fill is %+v", p.Fills[0])
	}

	if len(p.Steps) != 3 {
		t.Fatalf("%d steps", len(p.Steps))
	}
	transfer := p.Steps[0]
	if transfer.Kind != Transfer || transfer.VolumeUL != 25 {
		t.Fatalf("the transfer is %+v", transfer)
	}
	if transfer.FromItem != "buf" || len(transfer.FromWells) != 1 {
		t.Fatalf("the transfer source is %s %v", transfer.FromItem, transfer.FromWells)
	}
	if transfer.ToItem != "dst" || len(transfer.ToWells) != 8 {
		t.Fatalf("the transfer destination is %s %v", transfer.ToItem, transfer.ToWells)
	}
	if transfer.Line != 9 {
		t.Fatalf("the transfer is on line %d", transfer.Line)
	}

	dilute := p.Steps[1]
	if dilute.Kind != Dilute || dilute.Factor != 2 || dilute.Stages != 4 || dilute.VolumeUL != 30 {
		t.Fatalf("the dilution is %+v", dilute)
	}
	if len(dilute.ToWells) != 4 || len(dilute.WithWells) != 1 {
		t.Fatalf("the dilution runs along %v with %v", dilute.ToWells, dilute.WithWells)
	}

	mix := p.Steps[2]
	if mix.Kind != Mix || mix.Cycles != 3 || mix.VolumeUL != 20 || len(mix.ToWells) != 8 {
		t.Fatalf("the mix is %+v", mix)
	}
}

func TestPolicies(t *testing.T) {
	if len(Policies()) != 3 {
		t.Fatalf("there are %d tip policies", len(Policies()))
	}
	for _, word := range []string{"per-aspirate", "PER-SOURCE", "reuse"} {
		if _, ok := PolicyFromWord(word); !ok {
			t.Fatalf("%q should be a tip policy", word)
		}
	}
	if _, ok := PolicyFromWord("never"); ok {
		t.Fatal("never is not a tip policy")
	}
	// The default is a fresh tip every time.
	p, err := Parse("x", "PLATE dst 96 SLOT 1\nTIPS tb SLOT 9\nFILL dst A1 10 OF r\nMIX dst A1 1 TIMES 5\n")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.Policy != PerAspirate {
		t.Fatalf("the default policy is %s", p.Policy)
	}
}

func TestCommentsAndBlankLines(t *testing.T) {
	text := "\n# nothing here\n   \nPLATE dst 96 SLOT 1 # trailing\nTIPS tb SLOT 9\n\nFILL dst A1 10 OF r\nMIX dst A1 1 TIMES 5\n"
	p, err := Parse("x", text)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(p.Placements) != 2 || len(p.Steps) != 1 {
		t.Fatalf("comments confused the parser: %+v", p)
	}
	if p.Placements[0].Line != 4 {
		t.Fatalf("the plate is reported on line %d", p.Placements[0].Line)
	}
}

func TestParseErrors(t *testing.T) {
	head := "PLATE src 96 SLOT 1\nPLATE dst 96 SLOT 2\nTROUGH buf SLOT 5\nTIPS tb SLOT 9\n"
	cases := []struct {
		name string
		text string
		want string
	}{
		{"unknown command", head + "WASH src A1\n", "not a protocol command"},
		{"plate arity", "PLATE src 96 1\n", "PLATE needs a name"},
		{"plate format", "PLATE src 1536 SLOT 1\n", "not a plate format"},
		{"plate is a trough", "PLATE buf trough SLOT 1\n", "not a plate"},
		{"bad slot", "PLATE src 96 SLOT front\n", "not a slot number"},
		{"trough arity", "TROUGH buf 5\n", "TROUGH needs a name"},
		{"duplicate labware", head + "PLATE src 96 SLOT 3\n", "declared twice"},
		{"policy word", head + "TIPPOLICY sometimes\n", "not a tip policy"},
		{"policy arity", head + "TIPPOLICY\n", "TIPPOLICY needs one of"},
		{"fill arity", head + "FILL src A1 100 sample\n", "FILL needs a labware name"},
		{"fill volume", head + "FILL src A1 0 OF sample\n", "must be greater than 0"},
		{"fill negative", head + "FILL src A1 -5 OF sample\n", "must be greater than 0"},
		{"fill not a volume", head + "FILL src A1 lots OF sample\n", "not a volume"},
		{"unknown labware", head + "FILL other A1 100 OF sample\n", "has not been put on the deck"},
		{"tip box liquid", head + "FILL tb A1 100 OF sample\n", "is a tip box"},
		{"well outside plate", head + "FILL src A13 100 OF sample\n", "outside a 96 well plate"},
		{"bad well", head + "FILL src zz 100 OF sample\n", "row letter between A and P"},
		{"short well", head + "FILL src B 100 OF sample\n", "not a well address"},
		{"zero column", head + "FILL src A0 100 OF sample\n", "columns start at 1"},
		{"transfer arity", head + "TRANSFER 20 FROM src A1 dst A1\n", "TRANSFER needs a volume"},
		{"transfer keyword", head + "TRANSFER 20 OUT src A1 TO dst A1\n", "TRANSFER needs a volume"},
		{"dilute arity", head + "DILUTE 2 STAGES 4 FROM src A1 ALONG dst A1..D1 WITH buf A1\n", "DILUTE needs a factor"},
		{"dilute factor", head + "DILUTE 1 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A1..D1 WITH buf A1\n", "does not dilute anything"},
		{"dilute factor word", head + "DILUTE half STAGES 4 VOLUME 30 FROM src A1 ALONG dst A1..D1 WITH buf A1\n", "not a dilution factor"},
		{"dilute stages", head + "DILUTE 2 STAGES 1 VOLUME 30 FROM src A1 ALONG dst A1 WITH buf A1\n", "at least 2 stages"},
		{"dilute stage count", head + "DILUTE 2 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A1..C1 WITH buf A1\n", "needs 4 wells"},
		{"dilute stock", head + "DILUTE 2 STAGES 4 VOLUME 30 FROM src A1..B1 ALONG dst A1..D1 WITH buf A1\n", "draws its stock from one well"},
		{"dilute diluent", head + "DILUTE 2 STAGES 4 VOLUME 30 FROM src A1 ALONG dst A1..D1 WITH buf A1..B1\n", "draws its diluent from one well"},
		{"mix arity", head + "MIX dst A1 3 20\n", "MIX needs a labware name"},
		{"mix cycles", head + "MIX dst A1 0 TIMES 20\n", "at least one cycle"},
		{"mix cycle word", head + "MIX dst A1 lots TIMES 20\n", "not a cycle count"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse("x", tc.text)
			if err == nil {
				t.Fatalf("%s should not parse", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s gave %q, want something about %q", tc.name, err, tc.want)
			}
			if !strings.HasPrefix(err.Error(), "line ") {
				t.Fatalf("%s gave %q, which does not say which line", tc.name, err)
			}
		})
	}
}

func TestEmptyProtocols(t *testing.T) {
	if _, err := Parse("x", "# only a comment\n"); err == nil {
		t.Fatal("a protocol that puts nothing on the deck should not parse")
	}
	_, err := Parse("x", "PLATE dst 96 SLOT 1\nTIPS tb SLOT 9\n")
	if err == nil || !strings.Contains(err.Error(), "no steps") {
		t.Fatalf("a protocol with no steps gave %v", err)
	}
}

func TestErrorReportsItsLine(t *testing.T) {
	var e *Error
	_, err := Parse("x", "PLATE src 96 SLOT 1\nTIPS tb SLOT 9\nFILL src A1 100 OF s\nWASH src A1\n")
	if err == nil {
		t.Fatal("WASH is not a command")
	}
	e, ok := err.(*Error)
	if !ok {
		t.Fatalf("the error is a %T", err)
	}
	if e.Line != 4 {
		t.Fatalf("the error is on line %d", e.Line)
	}
	if !strings.Contains(e.Error(), "line 4") {
		t.Fatalf("the error reads %q", e)
	}
}
