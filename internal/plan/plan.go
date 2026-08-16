// Package plan turns a parsed protocol into the atomic moves the workstation
// actually performs: pick a tip, aspirate, dispense, mix, drop the tip.
//
// The compiler is where the machine limits live. A tip holds 200 microlitres,
// so a larger transfer is split into equal aspirates. One aspirate may feed up
// to eight destinations, and the head walks those destinations as a serpentine
// so it never crosses the plate empty. The compiler also keeps a running model
// of how much liquid and which reagents sit in every well, which is what the
// checker reads afterwards.
package plan

import (
	"fmt"
	"math"
	"sort"

	"aliquot/internal/deck"
	"aliquot/internal/labware"
	"aliquot/internal/script"
)

// Machine limits.
const (
	// TipCapacityUL is the working volume of one tip in microlitres.
	TipCapacityUL = 200.0
	// MaxDispenses is how many destinations one aspirate may feed.
	MaxDispenses = 8
)

// Action names an atomic move.
type Action string

const (
	// PickTip puts a fresh tip on the head.
	PickTip Action = "tip"
	// Aspirate draws liquid out of a well.
	Aspirate Action = "asp"
	// Dispense pushes liquid into a well.
	Dispense Action = "dsp"
	// MixCycle pipettes up and down inside a well.
	MixCycle Action = "mix"
	// DropTip throws the tip down the chute.
	DropTip Action = "drop"
)

// Step is one atomic move of the compiled worklist.
type Step struct {
	Index    int
	Tip      int
	Action   Action
	Item     string
	Well     labware.Well
	VolumeUL float64
	Reagent  string
	Line     int
	Note     string
}

// Liquid is the modelled content of one well.
type Liquid struct {
	VolumeUL float64
	Peak     float64
	Low      float64
	Drawn    bool
	Reagents []string
}

// TipUse records everything one tip touched, so carryover can be judged.
type TipUse struct {
	Tip       int
	Aspirates int
	Reagents  []string
	FirstLine int
}

// Stage is one row of the serial dilution report.
type Stage struct {
	Line       int
	Item       string
	Well       labware.Well
	DiluentUL  float64
	CarriedUL  float64
	Factor     float64
	Cumulative float64
}

// Plan is a compiled protocol.
type Plan struct {
	Protocol  *script.Protocol
	Steps     []Step
	Tips      int
	Aspirates int
	Levels    map[string]map[labware.Well]*Liquid
	TipUses   []TipUse
	Stages    []Stage
}

// Geometry looks up the geometry of a named piece of labware.
func (pl *Plan) Geometry(item string) (labware.Geometry, bool) {
	return pl.Protocol.Geometry(item)
}

// Items lists the labware the plan touched, ordered by name.
func (pl *Plan) Items() []string {
	out := make([]string, 0, len(pl.Levels))
	for item := range pl.Levels {
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

// TouchedWells lists the wells of a labware the plan modelled, in column-major
// order.
func (pl *Plan) TouchedWells(item string) []labware.Well {
	wells := pl.Levels[item]
	if wells == nil {
		return nil
	}
	geo, ok := pl.Geometry(item)
	out := make([]labware.Well, 0, len(wells))
	for w := range wells {
		out = append(out, w)
	}
	if !ok {
		sort.Slice(out, func(i, j int) bool {
			if out[i].Col != out[j].Col {
				return out[i].Col < out[j].Col
			}
			return out[i].Row < out[j].Row
		})
		return out
	}
	sort.Slice(out, func(i, j int) bool {
		a, _ := geo.Index(out[i])
		b, _ := geo.Index(out[j])
		return a < b
	})
	return out
}

// Level returns the modelled content of a well.
func (pl *Plan) Level(item string, w labware.Well) (Liquid, bool) {
	wells := pl.Levels[item]
	if wells == nil {
		return Liquid{}, false
	}
	liquid, ok := wells[w]
	if !ok {
		return Liquid{}, false
	}
	return *liquid, true
}

// Split divides a transfer volume into aspirates a single tip can carry, all of
// the same size except for the rounding left in the last one.
func Split(total float64) []float64 {
	if total <= 0 {
		return nil
	}
	count := int(math.Ceil(total / TipCapacityUL))
	if count < 1 {
		count = 1
	}
	each := round1(total / float64(count))
	out := make([]float64, count)
	carried := 0.0
	for i := 0; i < count-1; i++ {
		out[i] = each
		carried += each
	}
	out[count-1] = round1(total - carried)
	return out
}

// GroupSize is how many destinations one aspirate can feed at a given volume.
func GroupSize(volume float64) int {
	if volume <= 0 {
		return 0
	}
	fits := int(math.Floor(TipCapacityUL / volume))
	if fits > MaxDispenses {
		fits = MaxDispenses
	}
	return fits
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

type builder struct {
	pl     *Plan
	policy script.Policy
	tip    int
	source string
	held   string
	dirty  bool
	uses   map[int]*TipUse
}

// Layout stands every piece of labware the protocol declares on the deck, in
// the order the script declares it.
func Layout(p *script.Protocol) (*deck.Deck, error) {
	d := deck.New()
	for _, placement := range p.Placements {
		if err := d.Place(placement.ID, placement.Kind, placement.Slot); err != nil {
			return nil, fmt.Errorf("line %d: %v", placement.Line, err)
		}
	}
	if len(d.TipBoxes()) == 0 {
		return nil, fmt.Errorf("the deck carries no tip box")
	}
	return d, nil
}

// Compile turns a protocol into a worklist against a populated deck.
func Compile(p *script.Protocol, d *deck.Deck) (*Plan, error) {
	if p == nil {
		return nil, fmt.Errorf("there is no protocol to compile")
	}
	pl := &Plan{
		Protocol: p,
		Levels:   make(map[string]map[labware.Well]*Liquid),
	}
	b := &builder{pl: pl, policy: p.Policy, uses: make(map[int]*TipUse)}

	for _, fill := range p.Fills {
		for _, w := range fill.Wells {
			liquid := b.level(fill.Item, w)
			liquid.VolumeUL += fill.VolumeUL
			liquid.Peak = math.Max(liquid.Peak, liquid.VolumeUL)
			liquid.Reagents = addReagent(liquid.Reagents, fill.Reagent)
		}
	}

	for _, step := range p.Steps {
		if !d.Has(step.ToItem) {
			return nil, fmt.Errorf("line %d: %s is not on the deck", step.Line, step.ToItem)
		}
		switch step.Kind {
		case script.Transfer:
			if err := b.transfer(step, d); err != nil {
				return nil, err
			}
		case script.Dilute:
			if err := b.dilute(step, d); err != nil {
				return nil, err
			}
		case script.Mix:
			b.mix(step)
		default:
			return nil, fmt.Errorf("line %d: %s is not a step the compiler knows", step.Line, step.Kind)
		}
	}
	b.dropTip(0)

	pl.TipUses = make([]TipUse, 0, len(b.uses))
	for _, use := range b.uses {
		pl.TipUses = append(pl.TipUses, *use)
	}
	sort.Slice(pl.TipUses, func(i, j int) bool { return pl.TipUses[i].Tip < pl.TipUses[j].Tip })
	return pl, nil
}

func (b *builder) transfer(step script.Step, d *deck.Deck) error {
	if !d.Has(step.FromItem) {
		return fmt.Errorf("line %d: %s is not on the deck", step.Line, step.FromItem)
	}
	if len(step.FromWells) == 0 || len(step.ToWells) == 0 {
		return fmt.Errorf("line %d: a transfer needs a source and a destination", step.Line)
	}
	if len(step.FromWells) == 1 && GroupSize(step.VolumeUL) > 1 {
		b.spread(step.FromItem, step.FromWells[0], step.ToItem, step.ToWells, step.VolumeUL, step.Line, "")
		return nil
	}
	for i, dst := range step.ToWells {
		src := step.FromWells[i%len(step.FromWells)]
		for _, portion := range Split(step.VolumeUL) {
			b.mount(b.sourceKey(step.FromItem, src), step.Line)
			reagents := b.draw(step.FromItem, src, portion)
			b.emit(Aspirate, step.FromItem, src, portion, reagentLabel(reagents), step.Line, "")
			b.give(step.ToItem, dst, portion, reagents)
			b.emit(Dispense, step.ToItem, dst, portion, reagentLabel(reagents), step.Line, "")
		}
	}
	return nil
}

// spread feeds a run of destinations from a single source well. The
// destinations are cut into groups no larger than one aspirate can serve, and
// the head walks each group as a serpentine, so every other group is turned
// around before it is pipetted. Turning a group around must not disturb the run
// it came from: the run is read again after the liquid is laid down.
func (b *builder) spread(fromItem string, fromWell labware.Well, toItem string,
	targets []labware.Well, volume float64, line int, note string) {
	groups := labware.Batch(targets, GroupSize(volume))
	for index, group := range groups {
		if index%2 == 1 {
			labware.Reverse(group)
		}
		total := round1(volume * float64(len(group)))
		b.mount(b.sourceKey(fromItem, fromWell), line)
		reagents := b.draw(fromItem, fromWell, total)
		label := fmt.Sprintf("%d dispenses", len(group))
		if note != "" {
			label = note + ", " + label
		}
		b.emit(Aspirate, fromItem, fromWell, total, reagentLabel(reagents), line, label)
		for _, dst := range group {
			b.give(toItem, dst, volume, reagents)
			b.emit(Dispense, toItem, dst, volume, reagentLabel(reagents), line, note)
		}
	}
}

func (b *builder) dilute(step script.Step, d *deck.Deck) error {
	if !d.Has(step.FromItem) {
		return fmt.Errorf("line %d: %s is not on the deck", step.Line, step.FromItem)
	}
	if !d.Has(step.WithItem) {
		return fmt.Errorf("line %d: %s is not on the deck", step.Line, step.WithItem)
	}
	diluent := round1(step.VolumeUL * (step.Factor - 1))
	stock := step.FromWells[0]
	source := step.WithWells[0]

	// Lay the diluent down in every stage well first, grouped where a single
	// aspirate can serve several stages.
	if GroupSize(diluent) > 1 {
		b.spread(step.WithItem, source, step.ToItem, step.ToWells, diluent, step.Line, "diluent")
	} else {
		for _, dst := range step.ToWells {
			for _, portion := range Split(diluent) {
				b.mount(b.sourceKey(step.WithItem, source), step.Line)
				reagents := b.draw(step.WithItem, source, portion)
				b.emit(Aspirate, step.WithItem, source, portion, reagentLabel(reagents), step.Line, "diluent")
				b.give(step.ToItem, dst, portion, reagents)
				b.emit(Dispense, step.ToItem, dst, portion, reagentLabel(reagents), step.Line, "diluent")
			}
		}
	}

	// The stock goes into the first stage and is carried along the run. Each
	// stage is read from the run in order, so the run must still be in order.
	cumulative := 1.0
	for index, dst := range step.ToWells {
		fromItem, fromWell := step.FromItem, stock
		if index > 0 {
			fromItem, fromWell = step.ToItem, step.ToWells[index-1]
		}
		for _, portion := range Split(step.VolumeUL) {
			b.mount(b.sourceKey(fromItem, fromWell), step.Line)
			reagents := b.draw(fromItem, fromWell, portion)
			b.emit(Aspirate, fromItem, fromWell, portion, reagentLabel(reagents), step.Line, "carry")
			b.give(step.ToItem, dst, portion, reagents)
			b.emit(Dispense, step.ToItem, dst, portion, reagentLabel(reagents), step.Line, "carry")
		}
		b.emit(MixCycle, step.ToItem, dst, round1(step.VolumeUL/2), "", step.Line, "blend")
		factor := (diluent + step.VolumeUL) / step.VolumeUL
		cumulative *= factor
		b.pl.Stages = append(b.pl.Stages, Stage{
			Line: step.Line, Item: step.ToItem, Well: dst,
			DiluentUL: diluent, CarriedUL: step.VolumeUL,
			Factor: factor, Cumulative: cumulative,
		})
	}
	return nil
}

func (b *builder) mix(step script.Step) {
	for _, w := range step.ToWells {
		b.mount(b.sourceKey(step.ToItem, w), step.Line)
		liquid := b.level(step.ToItem, w)
		for cycle := 0; cycle < step.Cycles; cycle++ {
			note := fmt.Sprintf("cycle %d of %d", cycle+1, step.Cycles)
			b.emit(MixCycle, step.ToItem, w, step.VolumeUL, reagentLabel(liquid.Reagents), step.Line, note)
		}
		b.dirty = true
	}
}

func (b *builder) sourceKey(item string, w labware.Well) string {
	return item + " " + w.String()
}

func (b *builder) mount(source string, line int) {
	fresh := false
	switch b.policy {
	case script.PerAspirate:
		fresh = true
	case script.PerSource:
		fresh = b.tip == 0 || b.source != source || b.dirty
	case script.Reuse:
		fresh = b.tip == 0
	default:
		fresh = true
	}
	if !fresh {
		return
	}
	b.dropTip(line)
	b.tip = b.pl.Tips + 1
	b.pl.Tips = b.tip
	b.source = source
	b.dirty = false
	b.uses[b.tip] = &TipUse{Tip: b.tip, FirstLine: line}
	b.append(Step{Tip: b.tip, Action: PickTip, VolumeUL: 0, Line: line, Note: source})
}

func (b *builder) dropTip(line int) {
	if b.tip == 0 {
		return
	}
	b.append(Step{Tip: b.tip, Action: DropTip, Line: line, Note: "waste"})
	b.tip = 0
	b.source = ""
	b.held = ""
	b.dirty = false
}

func (b *builder) emit(action Action, item string, w labware.Well, volume float64, reagent string, line int, note string) {
	if action == Aspirate {
		b.pl.Aspirates++
		if use, ok := b.uses[b.tip]; ok {
			use.Aspirates++
			if reagent != "" {
				use.Reagents = addReagent(use.Reagents, reagent)
			}
		}
		b.held = reagent
	}
	b.append(Step{
		Tip: b.tip, Action: action, Item: item, Well: w,
		VolumeUL: volume, Reagent: reagent, Line: line, Note: note,
	})
}

func (b *builder) append(step Step) {
	step.Index = len(b.pl.Steps) + 1
	b.pl.Steps = append(b.pl.Steps, step)
}

func (b *builder) level(item string, w labware.Well) *Liquid {
	wells := b.pl.Levels[item]
	if wells == nil {
		wells = make(map[labware.Well]*Liquid)
		b.pl.Levels[item] = wells
	}
	liquid, ok := wells[w]
	if !ok {
		liquid = &Liquid{}
		wells[w] = liquid
	}
	return liquid
}

// draw takes liquid out of a well and remembers the lowest level the well ever
// reaches, which is what the dead-volume rule is judged against. Low only means
// anything once the well has actually been drawn from.
func (b *builder) draw(item string, w labware.Well, volume float64) []string {
	liquid := b.level(item, w)
	liquid.VolumeUL = round1(liquid.VolumeUL - volume)
	if !liquid.Drawn || liquid.VolumeUL < liquid.Low {
		liquid.Low = liquid.VolumeUL
	}
	liquid.Drawn = true
	out := make([]string, len(liquid.Reagents))
	copy(out, liquid.Reagents)
	return out
}

func (b *builder) give(item string, w labware.Well, volume float64, reagents []string) {
	liquid := b.level(item, w)
	liquid.VolumeUL = round1(liquid.VolumeUL + volume)
	if liquid.VolumeUL > liquid.Peak {
		liquid.Peak = liquid.VolumeUL
	}
	for _, r := range reagents {
		liquid.Reagents = addReagent(liquid.Reagents, r)
	}
	if len(reagents) > 0 && !onlyContains(liquid.Reagents, reagents) {
		b.dirty = true
	}
}

func addReagent(list []string, reagent string) []string {
	if reagent == "" {
		return list
	}
	for _, existing := range list {
		if existing == reagent {
			return list
		}
	}
	out := append(list, reagent)
	sort.Strings(out)
	return out
}

func onlyContains(list, allowed []string) bool {
	for _, item := range list {
		found := false
		for _, a := range allowed {
			if a == item {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func reagentLabel(reagents []string) string {
	if len(reagents) == 0 {
		return ""
	}
	if len(reagents) == 1 {
		return reagents[0]
	}
	out := reagents[0]
	for _, r := range reagents[1:] {
		out += "+" + r
	}
	return out
}
