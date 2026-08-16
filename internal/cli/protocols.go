package cli

import "sort"

// Protocol is one of the example scripts shipped with the tool. They double as
// the fixtures the validator is exercised against.
type Protocol struct {
	Name  string
	About string
	Text  string
}

var builtins = map[string]Protocol{
	"plate-copy": {
		Name:  "plate-copy",
		About: "copy one column of a sample plate into a fresh plate",
		Text: `# copy column 1 of a sample plate into a fresh plate
PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS  tb     SLOT 9
TIPPOLICY per-aspirate
FILL src A1..H1 120 OF sample
TRANSFER 20 FROM src A1..H1 TO dst A1..H1
`,
	},
	"normalise": {
		Name:  "normalise",
		About: "buffer two 384 columns from a trough, then add sample and mix",
		Text: `# top up two 384 columns with buffer, then add sample
PLATE  src 96  SLOT 1
PLATE  dst 384 SLOT 2
TROUGH buf     SLOT 5
TIPS   tb      SLOT 9
TIPPOLICY per-source
FILL src A1..H1 150 OF sample
FILL buf A1 9000 OF buffer
TRANSFER 25 FROM buf A1 TO dst A1..H2
TRANSFER 15 FROM src A1..H1 TO dst A1..H1
MIX dst A1..H1 3 TIMES 20
`,
	},
	"serial-dilution": {
		Name:  "serial-dilution",
		About: "lay a 1:2 series across six wells of a 384 plate",
		Text: `# a 1:2 series in six stages, 50 ul carried each time
PLATE  src 96  SLOT 1
PLATE  dst 384 SLOT 2
TROUGH buf     SLOT 5
TIPS   tb      SLOT 9
TIPPOLICY per-source
FILL src A1 300 OF standard
FILL buf A1 9000 OF diluent
DILUTE 2 STAGES 6 VOLUME 50 FROM src A1 ALONG dst A1..F1 WITH buf A1
`,
	},
	"deep-fill": {
		Name:  "deep-fill",
		About: "fill a deep plate with more media than one tip can carry",
		Text: `# 450 ul per well, which no tip carries in one go
PLATE  dst 24 SLOT 3
TROUGH buf    SLOT 5
TIPS   tb     SLOT 9
TIPPOLICY per-source
FILL buf A1 9000 OF media
TRANSFER 450 FROM buf A1 TO dst A1..D1
`,
	},
	"deep-plate": {
		Name:  "deep-plate",
		About: "a whole plate with a fresh tip every time, which outruns one tip box",
		Text: `# a full 96 well copy plus a buffer top up, one tip per aspirate
PLATE  src 96 SLOT 1
PLATE  dst 96 SLOT 2
TROUGH buf    SLOT 5
TIPS   tb     SLOT 9
TIPPOLICY per-aspirate
FILL src A1..H12 120 OF sample
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM src A1..H12 TO dst A1..H12
TRANSFER 20 FROM buf A1 TO dst A1..H3
`,
	},
	"mismatched": {
		Name:  "mismatched",
		About: "three source wells aimed at eight destinations",
		Text: `# three sources cannot feed eight destinations
PLATE src 96 SLOT 1
PLATE dst 96 SLOT 2
TIPS  tb     SLOT 9
FILL src A1..C1 200 OF sample
TRANSFER 20 FROM src A1..C1 TO dst A1..H1
`,
	},
	"edge-trough": {
		Name:  "edge-trough",
		About: "a trough parked on the right edge of the front row",
		Text: `# a trough at slot 4 has nothing to its right
PLATE  dst 96 SLOT 1
TROUGH buf    SLOT 4
TIPS   tb     SLOT 9
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM buf A1 TO dst A1..H1
`,
	},
	"edge-clash": {
		Name:  "edge-clash",
		About: "a trough on the right edge of the middle row, with a tip box behind it",
		Text: `# a trough at slot 8 with a tip box at slot 9
PLATE  dst 96 SLOT 1
TROUGH buf    SLOT 8
TIPS   tb     SLOT 9
FILL buf A1 9000 OF buffer
TRANSFER 20 FROM buf A1 TO dst A1..H1
`,
	},
}

// Builtin looks up an example protocol by name.
func Builtin(name string) (Protocol, bool) {
	p, ok := builtins[name]
	return p, ok
}

// Builtins lists the example protocols by name.
func Builtins() []Protocol {
	names := make([]string, 0, len(builtins))
	for name := range builtins {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Protocol, 0, len(names))
	for _, name := range names {
		out = append(out, builtins[name])
	}
	return out
}
