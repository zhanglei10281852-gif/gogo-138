// Package labware describes the plates, troughs and tip boxes a pipetting
// workstation can carry, and the well addressing used to talk about them.
//
// Wells are named the way a bench scientist names them: a row letter followed
// by a one-based column number, so A1 is the top left well and H12 the bottom
// right well of a 96 well plate. Everything the machine does walks wells in
// column-major order (A1, B1, ... H1, A2, ...) because that is the order the
// eight-channel head travels in.
package labware

import (
	"fmt"
	"strconv"
	"strings"
)

// Kind names a piece of labware the workstation knows how to address.
type Kind string

const (
	// Plate96 is a standard shallow 96 well plate.
	Plate96 Kind = "plate96"
	// Plate384 is a 384 well plate.
	Plate384 Kind = "plate384"
	// Plate24 is a 24 well deep plate.
	Plate24 Kind = "plate24"
	// Trough is an eight channel reagent trough.
	Trough Kind = "trough"
	// TipBox is a box of 96 disposable tips.
	TipBox Kind = "tipbox"
)

// Geometry is the addressable shape and volume budget of one kind of labware.
type Geometry struct {
	Kind Kind
	Rows int
	Cols int
	// Capacity is the working volume of a single well in microlitres.
	Capacity float64
	// Dead is the volume in microlitres that cannot be drawn out of a well
	// because the tip can no longer reach the liquid.
	Dead float64
	// Label is how the labware is written on a setup sheet.
	Label string
}

var geometries = map[Kind]Geometry{
	Plate96:  {Kind: Plate96, Rows: 8, Cols: 12, Capacity: 300, Dead: 5, Label: "96 well plate"},
	Plate384: {Kind: Plate384, Rows: 16, Cols: 24, Capacity: 110, Dead: 3, Label: "384 well plate"},
	Plate24:  {Kind: Plate24, Rows: 4, Cols: 6, Capacity: 3000, Dead: 40, Label: "24 well deep plate"},
	Trough:   {Kind: Trough, Rows: 8, Cols: 1, Capacity: 12000, Dead: 800, Label: "8 channel trough"},
	TipBox:   {Kind: TipBox, Rows: 8, Cols: 12, Capacity: 0, Dead: 0, Label: "96 tip box"},
}

var kindOrder = []Kind{Plate96, Plate384, Plate24, Trough, TipBox}

// Kinds lists the supported labware kinds in a stable order.
func Kinds() []Kind {
	out := make([]Kind, len(kindOrder))
	copy(out, kindOrder)
	return out
}

// Of returns the geometry of a labware kind.
func Of(kind Kind) (Geometry, bool) {
	g, ok := geometries[kind]
	return g, ok
}

// KindFromWord maps the word used in a protocol script to a labware kind.
func KindFromWord(word string) (Kind, bool) {
	switch strings.ToLower(word) {
	case "96":
		return Plate96, true
	case "384":
		return Plate384, true
	case "24":
		return Plate24, true
	case "trough":
		return Trough, true
	case "tips", "tipbox":
		return TipBox, true
	}
	return "", false
}

// Well is a single addressable well: row zero is A, column one is the first
// column.
type Well struct {
	Row int
	Col int
}

// String renders the well the way it is written on a plate, such as B7.
func (w Well) String() string {
	if w.Row < 0 || w.Row > 25 {
		return fmt.Sprintf("?%d", w.Col)
	}
	return fmt.Sprintf("%c%d", 'A'+rune(w.Row), w.Col)
}

// ParseWell reads a well address such as A1 or P24.
func ParseWell(text string) (Well, error) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 2 {
		return Well{}, fmt.Errorf("%q is not a well address", text)
	}
	letter := trimmed[0]
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if letter < 'A' || letter > 'P' {
		return Well{}, fmt.Errorf("%q does not start with a row letter between A and P", text)
	}
	col, err := strconv.Atoi(trimmed[1:])
	if err != nil {
		return Well{}, fmt.Errorf("%q does not end with a column number", text)
	}
	if col < 1 {
		return Well{}, fmt.Errorf("%q has column %d, columns start at 1", text, col)
	}
	return Well{Row: int(letter - 'A'), Col: col}, nil
}

// Count is the number of wells in the labware.
func (g Geometry) Count() int { return g.Rows * g.Cols }

// Holds reports whether the well exists in this labware.
func (g Geometry) Holds(w Well) bool {
	return w.Row >= 0 && w.Row < g.Rows && w.Col >= 1 && w.Col <= g.Cols
}

// Index is the column-major position of a well, counting from zero.
func (g Geometry) Index(w Well) (int, bool) {
	if !g.Holds(w) {
		return 0, false
	}
	return (w.Col-1)*g.Rows + w.Row, true
}

// WellAt is the well at a column-major position.
func (g Geometry) WellAt(index int) (Well, bool) {
	if index < 0 || index >= g.Count() {
		return Well{}, false
	}
	return Well{Row: index % g.Rows, Col: index/g.Rows + 1}, true
}

// Wells lists every well in column-major order.
func (g Geometry) Wells() []Well {
	out := make([]Well, 0, g.Count())
	for i := 0; i < g.Count(); i++ {
		w, _ := g.WellAt(i)
		out = append(out, w)
	}
	return out
}

// Range is a run of wells written as one address or as two joined by two dots.
type Range struct {
	From Well
	To   Well
}

// ParseRange reads A1 or A1..H1.
func ParseRange(text string) (Range, error) {
	trimmed := strings.TrimSpace(text)
	if !strings.Contains(trimmed, "..") {
		w, err := ParseWell(trimmed)
		if err != nil {
			return Range{}, err
		}
		return Range{From: w, To: w}, nil
	}
	parts := strings.SplitN(trimmed, "..", 2)
	from, err := ParseWell(parts[0])
	if err != nil {
		return Range{}, err
	}
	to, err := ParseWell(parts[1])
	if err != nil {
		return Range{}, err
	}
	return Range{From: from, To: to}, nil
}

// String renders the range the way it is written in a script.
func (r Range) String() string {
	if r.From == r.To {
		return r.From.String()
	}
	return r.From.String() + ".." + r.To.String()
}

// Expand walks a range in column-major order and returns the wells it covers.
// A range may run backwards, which is how a script asks for a reverse pass.
func (g Geometry) Expand(r Range) ([]Well, error) {
	first, ok := g.Index(r.From)
	if !ok {
		return nil, fmt.Errorf("%s is outside a %s", r.From, g.Label)
	}
	last, ok := g.Index(r.To)
	if !ok {
		return nil, fmt.Errorf("%s is outside a %s", r.To, g.Label)
	}
	step := 1
	if last < first {
		step = -1
	}
	out := make([]Well, 0, 1+abs(last-first))
	for i := first; ; i += step {
		w, _ := g.WellAt(i)
		out = append(out, w)
		if i == last {
			break
		}
	}
	return out, nil
}

// Format renders a list of wells compactly: a consecutive run becomes A1..H1,
// anything else becomes a comma separated list.
func (g Geometry) Format(wells []Well) string {
	if len(wells) == 0 {
		return "-"
	}
	if len(wells) == 1 {
		return wells[0].String()
	}
	indices := make([]int, len(wells))
	for i, w := range wells {
		idx, ok := g.Index(w)
		if !ok {
			return joinWells(wells)
		}
		indices[i] = idx
	}
	step := indices[1] - indices[0]
	if step == 1 || step == -1 {
		run := true
		for i := 2; i < len(indices); i++ {
			if indices[i]-indices[i-1] != step {
				run = false
				break
			}
		}
		if run {
			return wells[0].String() + ".." + wells[len(wells)-1].String()
		}
	}
	return joinWells(wells)
}

func joinWells(wells []Well) string {
	parts := make([]string, len(wells))
	for i, w := range wells {
		parts[i] = w.String()
	}
	return strings.Join(parts, ",")
}

// Batch splits a run of wells into groups of at most size wells. Each group is
// a slice of its own, so a caller may reorder a group - the head travels a
// serpentine path and reverses every other group - without disturbing the run
// it was given.
func Batch(wells []Well, size int) [][]Well {
	if size <= 0 || len(wells) == 0 {
		return nil
	}
	out := make([][]Well, 0, (len(wells)+size-1)/size)
	for i := 0; i < len(wells); i += size {
		end := i + size
		if end > len(wells) {
			end = len(wells)
		}
		group := make([]Well, end-i)
		copy(group, wells[i:end])
		out = append(out, group)
	}
	return out
}

// Reverse turns a group of wells around in place.
func Reverse(wells []Well) {
	for i, j := 0, len(wells)-1; i < j; i, j = i+1, j-1 {
		wells[i], wells[j] = wells[j], wells[i]
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
