// Package worklist renders a compiled plan for the two audiences that read it:
// the workstation, which wants one atomic move per line, and the technician who
// signs the run off, who wants the deck, the volumes and the checker's findings
// in plain words.
package worklist

import (
	"fmt"
	"sort"
	"strings"

	"aliquot/internal/check"
	"aliquot/internal/deck"
	"aliquot/internal/labware"
	"aliquot/internal/plan"
	"aliquot/internal/script"
)

// Emit writes the machine worklist, one atomic move per line.
func Emit(pl *plan.Plan, d *deck.Deck) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# worklist for %s, %d moves, %d tips\n", pl.Protocol.Name, len(pl.Steps), pl.Tips)
	fmt.Fprintf(&b, "#%4s %-4s %3s %-8s %-5s %8s %-14s %s\n",
		"no", "act", "tip", "labware", "well", "ul", "reagent", "note")
	for _, step := range pl.Steps {
		well := "-"
		if step.Item != "" {
			well = step.Well.String()
		}
		volume := ""
		if step.VolumeUL > 0 {
			volume = fmt.Sprintf("%.1f", step.VolumeUL)
		}
		note := step.Note
		if step.Action == plan.PickTip {
			if box, tipWell, ok := d.TipWell(step.Tip); ok {
				note = fmt.Sprintf("from %s %s", box, tipWell)
			} else {
				note = "no box holds this tip"
			}
		}
		fmt.Fprintf(&b, "%5d %-4s %3d %-8s %-5s %8s %-14s %s\n",
			step.Index, step.Action, step.Tip, dash(step.Item), well, volume, dash(step.Reagent), note)
	}
	return b.String()
}

// Summary describes the run the way a setup sheet does.
func Summary(pl *plan.Plan, d *deck.Deck) string {
	var b strings.Builder
	fmt.Fprintf(&b, "protocol      %s\n", pl.Protocol.Name)
	fmt.Fprintf(&b, "tip policy    %s\n", pl.Protocol.Policy)
	fmt.Fprintf(&b, "statements    %d\n", len(pl.Protocol.Steps))
	fmt.Fprintf(&b, "moves         %d\n", len(pl.Steps))
	fmt.Fprintf(&b, "aspirates     %d\n", pl.Aspirates)
	fmt.Fprintf(&b, "tips needed   %d of %d on the deck\n", pl.Tips, d.TipCapacity())
	fmt.Fprintf(&b, "labware       %s\n", strings.Join(d.Names(), ", "))
	for _, line := range d.Describe() {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	return b.String()
}

// Declared echoes the protocol back as the compiler understood it, which is how
// an author checks that a range means what they thought it meant.
func Declared(p *script.Protocol) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s declares %d statements\n", p.Name, len(p.Steps))
	for _, step := range p.Steps {
		switch step.Kind {
		case script.Transfer:
			fmt.Fprintf(&b, "line %3d  transfer %.1f ul  from %s %s  to %s %s\n",
				step.Line, step.VolumeUL,
				step.FromItem, format(p, step.FromItem, step.FromWells),
				step.ToItem, format(p, step.ToItem, step.ToWells))
		case script.Dilute:
			fmt.Fprintf(&b, "line %3d  dilute 1:%g in %d stages of %.1f ul  from %s %s  along %s %s  with %s %s\n",
				step.Line, step.Factor, step.Stages, step.VolumeUL,
				step.FromItem, format(p, step.FromItem, step.FromWells),
				step.ToItem, format(p, step.ToItem, step.ToWells),
				step.WithItem, format(p, step.WithItem, step.WithWells))
		case script.Mix:
			fmt.Fprintf(&b, "line %3d  mix %s %s  %d times %.1f ul\n",
				step.Line, step.ToItem, format(p, step.ToItem, step.ToWells), step.Cycles, step.VolumeUL)
		}
	}
	return b.String()
}

func format(p *script.Protocol, item string, wells []labware.Well) string {
	geo, ok := p.Geometry(item)
	if !ok {
		return fmt.Sprintf("%d wells", len(wells))
	}
	return geo.Format(wells)
}

// Levels lists the modelled liquid left in every well the run touched.
func Levels(pl *plan.Plan) string {
	var b strings.Builder
	for _, item := range pl.Items() {
		geo, ok := pl.Geometry(item)
		label := "unknown labware"
		if ok {
			label = geo.Label
		}
		fmt.Fprintf(&b, "%s (%s)\n", item, label)
		for _, w := range pl.TouchedWells(item) {
			liquid, ok := pl.Level(item, w)
			if !ok {
				continue
			}
			low := "      -"
			if liquid.Drawn {
				low = fmt.Sprintf("%7.1f", liquid.Low)
			}
			fmt.Fprintf(&b, "  %-4s %8.1f ul  peak %7.1f  low %s  %s\n",
				w, liquid.VolumeUL, liquid.Peak, low, dash(strings.Join(liquid.Reagents, "+")))
		}
	}
	return b.String()
}

// Tips lists how the run works through the tip boxes.
func Tips(pl *plan.Plan, report check.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tips needed %d, deck holds %d\n", report.Tips, report.TipCapacity)
	for _, box := range report.Boxes {
		fmt.Fprintf(&b, "  %-8s slot %2d  %3d of %3d tips\n", box.ID, box.Slot, box.Used, box.Of)
	}
	for _, use := range pl.TipUses {
		if len(use.Reagents) == 0 {
			continue
		}
		fmt.Fprintf(&b, "  tip %3d  line %3d  %d aspirates  %s\n",
			use.Tip, use.FirstLine, use.Aspirates, strings.Join(use.Reagents, "+"))
	}
	return b.String()
}

// Dilutions lists what a serial dilution actually achieves stage by stage.
func Dilutions(pl *plan.Plan) string {
	if len(pl.Stages) == 0 {
		return "the protocol lays down no serial dilution\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-4s %-8s %-5s %10s %10s %8s %12s\n",
		"line", "labware", "well", "diluent", "carried", "factor", "cumulative")
	for _, stage := range pl.Stages {
		fmt.Fprintf(&b, "%-4d %-8s %-5s %10.1f %10.1f %8.2f %12.1f\n",
			stage.Line, stage.Item, stage.Well.String(), stage.DiluentUL, stage.CarriedUL,
			stage.Factor, stage.Cumulative)
	}
	return b.String()
}

// Findings renders the checker's report.
func Findings(report check.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d moves, %d aspirates, %d tips, verdict %s\n",
		report.Steps, report.Aspirates, report.Tips, report.Worst())
	if report.OK() {
		fmt.Fprintf(&b, "no findings\n")
		return b.String()
	}
	fmt.Fprintf(&b, "%d errors, %d warnings, rules %s\n",
		report.Errors(), report.Warnings(), strings.Join(report.Fired(), ", "))
	for _, f := range report.Findings {
		where := ""
		if f.Line > 0 {
			where = fmt.Sprintf(" (line %d)", f.Line)
		}
		if f.Step > 0 {
			where = fmt.Sprintf(" (line %d, move %d)", f.Line, f.Step)
		}
		fmt.Fprintf(&b, "  %-7s %-11s %s%s\n", f.Severity, f.Rule, f.Message, where)
	}
	return b.String()
}

// Reagents lists which reagents end up in which labware.
func Reagents(pl *plan.Plan) string {
	spread := make(map[string]map[string]int)
	for _, item := range pl.Items() {
		for _, w := range pl.TouchedWells(item) {
			liquid, ok := pl.Level(item, w)
			if !ok {
				continue
			}
			for _, r := range liquid.Reagents {
				if spread[r] == nil {
					spread[r] = make(map[string]int)
				}
				spread[r][item]++
			}
		}
	}
	names := make([]string, 0, len(spread))
	for r := range spread {
		names = append(names, r)
	}
	sort.Strings(names)
	var b strings.Builder
	if len(names) == 0 {
		fmt.Fprintf(&b, "the protocol names no reagents\n")
		return b.String()
	}
	for _, r := range names {
		items := make([]string, 0, len(spread[r]))
		for item, count := range spread[r] {
			items = append(items, fmt.Sprintf("%s in %d wells", item, count))
		}
		sort.Strings(items)
		fmt.Fprintf(&b, "%-12s %s\n", r, strings.Join(items, ", "))
	}
	return b.String()
}

func dash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}
