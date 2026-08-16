// Package script reads a pipetting protocol script and turns it into the
// statement list the compiler works from.
//
// A script is line oriented. Blank lines and anything after a # are ignored.
// Keywords are case insensitive. The deck is laid out first, then the starting
// liquid is declared, then the steps:
//
//	PLATE  src 96  SLOT 1
//	PLATE  dst 384 SLOT 2
//	TROUGH buf     SLOT 6
//	TIPS   tb      SLOT 9
//	TIPPOLICY per-source
//	FILL src A1..H1 120 OF sample
//	FILL buf A1 9000 OF buffer
//	TRANSFER 20 FROM src A1..H1 TO dst A1..H1
//	DILUTE 2 STAGES 6 VOLUME 30 FROM src A1 ALONG dst A3..F3 WITH buf A1
//	MIX dst A1..H1 3 TIMES 15
package script

import (
	"fmt"
	"strconv"
	"strings"

	"aliquot/internal/labware"
)

// Policy says when the workstation puts on a fresh tip.
type Policy string

const (
	// PerAspirate takes a fresh tip for every aspirate.
	PerAspirate Policy = "per-aspirate"
	// PerSource keeps a tip while the source well stays the same.
	PerSource Policy = "per-source"
	// Reuse keeps one tip for the whole run.
	Reuse Policy = "reuse"
)

// Policies lists the tip policies in a stable order.
func Policies() []Policy { return []Policy{PerAspirate, PerSource, Reuse} }

// PolicyFromWord maps the word used in a script to a tip policy.
func PolicyFromWord(word string) (Policy, bool) {
	for _, p := range Policies() {
		if strings.EqualFold(string(p), word) {
			return p, true
		}
	}
	return "", false
}

// Placement is one piece of labware put on a deck slot.
type Placement struct {
	ID   string
	Kind labware.Kind
	Slot int
	Line int
}

// Fill declares the liquid a run starts with.
type Fill struct {
	Item     string
	Range    labware.Range
	Wells    []labware.Well
	VolumeUL float64
	Reagent  string
	Line     int
}

// StepKind names the kind of a protocol step.
type StepKind string

const (
	// Transfer moves liquid from one well run to another.
	Transfer StepKind = "transfer"
	// Dilute lays down a serial dilution along a run of wells.
	Dilute StepKind = "dilute"
	// Mix pipettes up and down inside a well run.
	Mix StepKind = "mix"
)

// Step is one statement of the protocol body.
type Step struct {
	Kind     StepKind
	Line     int
	VolumeUL float64

	FromItem  string
	FromRange labware.Range
	FromWells []labware.Well

	ToItem  string
	ToRange labware.Range
	ToWells []labware.Well

	Factor    float64
	Stages    int
	WithItem  string
	WithRange labware.Range
	WithWells []labware.Well

	Cycles int
}

// Protocol is a parsed script.
type Protocol struct {
	Name       string
	Placements []Placement
	Fills      []Fill
	Steps      []Step
	Policy     Policy
}

// Placement looks up a placement by labware name.
func (p *Protocol) Placement(id string) (Placement, bool) {
	for _, pl := range p.Placements {
		if pl.ID == id {
			return pl, true
		}
	}
	return Placement{}, false
}

// Geometry looks up the geometry of a named piece of labware.
func (p *Protocol) Geometry(id string) (labware.Geometry, bool) {
	pl, ok := p.Placement(id)
	if !ok {
		return labware.Geometry{}, false
	}
	return labware.Of(pl.Kind)
}

// Error is a parse error that knows which line it came from.
type Error struct {
	Line int
	Text string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Text) }

type parser struct {
	proto *Protocol
	geo   map[string]labware.Geometry
	line  int
}

func (ps *parser) fail(format string, args ...any) error {
	return &Error{Line: ps.line, Text: fmt.Sprintf(format, args...)}
}

// Parse reads a protocol script.
func Parse(name, text string) (*Protocol, error) {
	ps := &parser{
		proto: &Protocol{Name: name, Policy: PerAspirate},
		geo:   make(map[string]labware.Geometry),
	}
	for number, raw := range strings.Split(text, "\n") {
		ps.line = number + 1
		line := raw
		if cut := strings.IndexByte(line, '#'); cut >= 0 {
			line = line[:cut]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if err := ps.statement(fields); err != nil {
			return nil, err
		}
	}
	if len(ps.proto.Placements) == 0 {
		return nil, &Error{Line: 0, Text: "the protocol puts nothing on the deck"}
	}
	if len(ps.proto.Steps) == 0 {
		return nil, &Error{Line: 0, Text: "the protocol has no steps"}
	}
	return ps.proto, nil
}

func (ps *parser) statement(fields []string) error {
	switch strings.ToUpper(fields[0]) {
	case "PLATE":
		return ps.plate(fields)
	case "TROUGH":
		return ps.simplePlacement(fields, labware.Trough)
	case "TIPS":
		return ps.simplePlacement(fields, labware.TipBox)
	case "TIPPOLICY":
		return ps.tipPolicy(fields)
	case "FILL":
		return ps.fill(fields)
	case "TRANSFER":
		return ps.transfer(fields)
	case "DILUTE":
		return ps.dilute(fields)
	case "MIX":
		return ps.mix(fields)
	}
	return ps.fail("%q is not a protocol command", fields[0])
}

func (ps *parser) plate(fields []string) error {
	// PLATE <id> <format> SLOT <n>
	if len(fields) != 5 || !strings.EqualFold(fields[3], "SLOT") {
		return ps.fail("PLATE needs a name, a format and SLOT with a slot number")
	}
	kind, ok := labware.KindFromWord(fields[2])
	if !ok {
		return ps.fail("%q is not a plate format, use 96, 384 or 24", fields[2])
	}
	if kind == labware.Trough || kind == labware.TipBox {
		return ps.fail("%q is not a plate, declare it with %s", fields[2], strings.ToUpper(string(kind)))
	}
	slot, err := ps.slot(fields[4])
	if err != nil {
		return err
	}
	return ps.place(fields[1], kind, slot)
}

func (ps *parser) simplePlacement(fields []string, kind labware.Kind) error {
	// TROUGH|TIPS <id> SLOT <n>
	if len(fields) != 4 || !strings.EqualFold(fields[2], "SLOT") {
		return ps.fail("%s needs a name and SLOT with a slot number", strings.ToUpper(fields[0]))
	}
	slot, err := ps.slot(fields[3])
	if err != nil {
		return err
	}
	return ps.place(fields[1], kind, slot)
}

func (ps *parser) place(id string, kind labware.Kind, slot int) error {
	if _, taken := ps.geo[id]; taken {
		return ps.fail("labware %s is declared twice", id)
	}
	geo, ok := labware.Of(kind)
	if !ok {
		return ps.fail("%s is not a kind of labware", kind)
	}
	ps.geo[id] = geo
	ps.proto.Placements = append(ps.proto.Placements, Placement{
		ID: id, Kind: kind, Slot: slot, Line: ps.line,
	})
	return nil
}

func (ps *parser) slot(word string) (int, error) {
	slot, err := strconv.Atoi(word)
	if err != nil {
		return 0, ps.fail("%q is not a slot number", word)
	}
	return slot, nil
}

func (ps *parser) tipPolicy(fields []string) error {
	if len(fields) != 2 {
		return ps.fail("TIPPOLICY needs one of %s", policyWords())
	}
	policy, ok := PolicyFromWord(fields[1])
	if !ok {
		return ps.fail("%q is not a tip policy, use one of %s", fields[1], policyWords())
	}
	ps.proto.Policy = policy
	return nil
}

func policyWords() string {
	parts := make([]string, 0, 3)
	for _, p := range Policies() {
		parts = append(parts, string(p))
	}
	return strings.Join(parts, ", ")
}

func (ps *parser) fill(fields []string) error {
	// FILL <id> <range> <volume> OF <reagent>
	if len(fields) != 6 || !strings.EqualFold(fields[4], "OF") {
		return ps.fail("FILL needs a labware name, a well range, a volume, OF and a reagent name")
	}
	wells, rng, err := ps.wells(fields[1], fields[2])
	if err != nil {
		return err
	}
	volume, err := ps.volume(fields[3])
	if err != nil {
		return err
	}
	if fields[5] == "" {
		return ps.fail("FILL needs a reagent name")
	}
	ps.proto.Fills = append(ps.proto.Fills, Fill{
		Item: fields[1], Range: rng, Wells: wells,
		VolumeUL: volume, Reagent: fields[5], Line: ps.line,
	})
	return nil
}

func (ps *parser) transfer(fields []string) error {
	// TRANSFER <volume> FROM <id> <range> TO <id> <range>
	if len(fields) != 8 || !strings.EqualFold(fields[2], "FROM") || !strings.EqualFold(fields[5], "TO") {
		return ps.fail("TRANSFER needs a volume, FROM with a labware name and range, and TO with a labware name and range")
	}
	volume, err := ps.volume(fields[1])
	if err != nil {
		return err
	}
	fromWells, fromRange, err := ps.wells(fields[3], fields[4])
	if err != nil {
		return err
	}
	toWells, toRange, err := ps.wells(fields[6], fields[7])
	if err != nil {
		return err
	}
	if len(fromWells) != 1 && len(fromWells) != len(toWells) {
		return ps.fail("a transfer needs either one source well or as many source wells as destinations, but %s has %d wells and %s has %d",
			fromRange, len(fromWells), toRange, len(toWells))
	}
	ps.proto.Steps = append(ps.proto.Steps, Step{
		Kind: Transfer, Line: ps.line, VolumeUL: volume,
		FromItem: fields[3], FromRange: fromRange, FromWells: fromWells,
		ToItem: fields[6], ToRange: toRange, ToWells: toWells,
	})
	return nil
}

func (ps *parser) dilute(fields []string) error {
	// DILUTE <factor> STAGES <n> VOLUME <v> FROM <id> <well> ALONG <id> <range> WITH <id> <well>
	if len(fields) != 15 ||
		!strings.EqualFold(fields[2], "STAGES") ||
		!strings.EqualFold(fields[4], "VOLUME") ||
		!strings.EqualFold(fields[6], "FROM") ||
		!strings.EqualFold(fields[9], "ALONG") ||
		!strings.EqualFold(fields[12], "WITH") {
		return ps.fail("DILUTE needs a factor, STAGES, VOLUME, FROM with a stock well, ALONG with a well range and WITH a diluent well")
	}
	factor, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return ps.fail("%q is not a dilution factor", fields[1])
	}
	if factor <= 1 {
		return ps.fail("a dilution factor of %g does not dilute anything, it must be greater than 1", factor)
	}
	stages, err := strconv.Atoi(fields[3])
	if err != nil {
		return ps.fail("%q is not a number of stages", fields[3])
	}
	if stages < 2 {
		return ps.fail("a serial dilution needs at least 2 stages, got %d", stages)
	}
	volume, err := ps.volume(fields[5])
	if err != nil {
		return err
	}
	fromWells, fromRange, err := ps.wells(fields[7], fields[8])
	if err != nil {
		return err
	}
	if len(fromWells) != 1 {
		return ps.fail("a dilution draws its stock from one well, but %s covers %d", fromRange, len(fromWells))
	}
	alongWells, alongRange, err := ps.wells(fields[10], fields[11])
	if err != nil {
		return err
	}
	if len(alongWells) != stages {
		return ps.fail("a %d stage dilution needs %d wells, but %s covers %d", stages, stages, alongRange, len(alongWells))
	}
	withWells, withRange, err := ps.wells(fields[13], fields[14])
	if err != nil {
		return err
	}
	if len(withWells) != 1 {
		return ps.fail("a dilution draws its diluent from one well, but %s covers %d", withRange, len(withWells))
	}
	ps.proto.Steps = append(ps.proto.Steps, Step{
		Kind: Dilute, Line: ps.line, VolumeUL: volume,
		Factor: factor, Stages: stages,
		FromItem: fields[7], FromRange: fromRange, FromWells: fromWells,
		ToItem: fields[10], ToRange: alongRange, ToWells: alongWells,
		WithItem: fields[13], WithRange: withRange, WithWells: withWells,
	})
	return nil
}

func (ps *parser) mix(fields []string) error {
	// MIX <id> <range> <cycles> TIMES <volume>
	if len(fields) != 6 || !strings.EqualFold(fields[4], "TIMES") {
		return ps.fail("MIX needs a labware name, a well range, a cycle count, TIMES and a volume")
	}
	wells, rng, err := ps.wells(fields[1], fields[2])
	if err != nil {
		return err
	}
	cycles, err := strconv.Atoi(fields[3])
	if err != nil {
		return ps.fail("%q is not a cycle count", fields[3])
	}
	if cycles < 1 {
		return ps.fail("a mix needs at least one cycle, got %d", cycles)
	}
	volume, err := ps.volume(fields[5])
	if err != nil {
		return err
	}
	ps.proto.Steps = append(ps.proto.Steps, Step{
		Kind: Mix, Line: ps.line, VolumeUL: volume, Cycles: cycles,
		ToItem: fields[1], ToRange: rng, ToWells: wells,
	})
	return nil
}

func (ps *parser) volume(word string) (float64, error) {
	volume, err := strconv.ParseFloat(word, 64)
	if err != nil {
		return 0, ps.fail("%q is not a volume in microlitres", word)
	}
	if volume <= 0 {
		return 0, ps.fail("a volume of %g microlitres does nothing, it must be greater than 0", volume)
	}
	return volume, nil
}

func (ps *parser) wells(item, spec string) ([]labware.Well, labware.Range, error) {
	geo, ok := ps.geo[item]
	if !ok {
		return nil, labware.Range{}, ps.fail("labware %s has not been put on the deck", item)
	}
	if geo.Kind == labware.TipBox {
		return nil, labware.Range{}, ps.fail("%s is a tip box, liquid cannot be addressed in it", item)
	}
	rng, err := labware.ParseRange(spec)
	if err != nil {
		return nil, labware.Range{}, ps.fail("%v", err)
	}
	wells, err := geo.Expand(rng)
	if err != nil {
		return nil, labware.Range{}, ps.fail("%s: %v", item, err)
	}
	return wells, rng, nil
}
