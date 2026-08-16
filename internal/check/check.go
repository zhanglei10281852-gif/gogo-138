// Package check reads a compiled plan and reports everything that would go
// wrong on the bench: wells that overflow, sources drawn below the volume a tip
// can still reach, tips that carry one reagent into another, mixes larger than
// the liquid they stir, and runs that need more tips than the deck holds.
//
// Nothing here changes the plan. The checker only looks.
package check

import (
	"fmt"
	"sort"

	"aliquot/internal/deck"
	"aliquot/internal/labware"
	"aliquot/internal/plan"
)

// Severities.
const (
	// Error marks something that would ruin the run.
	Error = "error"
	// Warning marks something worth a second look.
	Warning = "warning"
)

// Finding is one thing the checker noticed.
type Finding struct {
	Rule     string
	Severity string
	Message  string
	Step     int
	Line     int
}

// BoxUse is how far into a tip box a run reaches.
type BoxUse struct {
	ID   string
	Slot int
	Used int
	Of   int
}

// Report is everything the checker found.
type Report struct {
	Findings    []Finding
	Steps       int
	Aspirates   int
	Tips        int
	TipCapacity int
	Boxes       []BoxUse
}

// Rules lists the rule names in the order they are applied.
func Rules() []string {
	return []string{"overflow", "empty", "dead-volume", "mix-volume", "carryover", "tips"}
}

// OK reports whether nothing at all was found.
func (r Report) OK() bool { return len(r.Findings) == 0 }

// Errors counts the findings that would ruin the run.
func (r Report) Errors() int { return r.count(Error) }

// Warnings counts the findings worth a second look.
func (r Report) Warnings() int { return r.count(Warning) }

func (r Report) count(severity string) int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == severity {
			n++
		}
	}
	return n
}

// Worst is the highest severity present, or "clean".
func (r Report) Worst() string {
	if r.Errors() > 0 {
		return Error
	}
	if r.Warnings() > 0 {
		return Warning
	}
	return "clean"
}

// Fired lists the rules that produced at least one finding.
func (r Report) Fired() []string {
	seen := make(map[string]bool)
	var out []string
	for _, rule := range Rules() {
		for _, f := range r.Findings {
			if f.Rule == rule && !seen[rule] {
				seen[rule] = true
				out = append(out, rule)
			}
		}
	}
	return out
}

// Validate applies every rule to a compiled plan.
func Validate(pl *plan.Plan, d *deck.Deck) Report {
	report := Report{
		Steps:       len(pl.Steps),
		Aspirates:   pl.Aspirates,
		Tips:        pl.Tips,
		TipCapacity: d.TipCapacity(),
	}
	report.Findings = append(report.Findings, volumeRules(pl)...)
	report.Findings = append(report.Findings, mixRule(pl)...)
	report.Findings = append(report.Findings, carryoverRule(pl)...)
	tipFindings, boxes := tipRule(pl, d)
	report.Findings = append(report.Findings, tipFindings...)
	report.Boxes = boxes
	sortFindings(report.Findings)
	return report
}

func volumeRules(pl *plan.Plan) []Finding {
	var out []Finding
	for _, item := range pl.Items() {
		geo, ok := pl.Geometry(item)
		if !ok {
			continue
		}
		for _, w := range pl.TouchedWells(item) {
			liquid, ok := pl.Level(item, w)
			if !ok {
				continue
			}
			if geo.Capacity > 0 && liquid.Peak > geo.Capacity+0.05 {
				out = append(out, Finding{
					Rule: "overflow", Severity: Error, Line: 0,
					Message: fmt.Sprintf("%s %s reaches %.1f ul, more than the %.0f ul a %s well holds",
						item, w, liquid.Peak, geo.Capacity, geo.Label),
				})
			}
			if !liquid.Drawn {
				continue
			}
			if liquid.Low < -0.05 {
				out = append(out, Finding{
					Rule: "empty", Severity: Error, Line: 0,
					Message: fmt.Sprintf("%s %s is drawn %.1f ul past empty", item, w, -liquid.Low),
				})
				continue
			}
			if geo.Dead > 0 && liquid.Low < geo.Dead-0.05 {
				out = append(out, Finding{
					Rule: "dead-volume", Severity: Warning, Line: 0,
					Message: fmt.Sprintf("%s %s falls to %.1f ul, below the %.0f ul a tip can still reach in a %s",
						item, w, liquid.Low, geo.Dead, geo.Label),
				})
			}
		}
	}
	return out
}

func mixRule(pl *plan.Plan) []Finding {
	var out []Finding
	for _, step := range pl.Steps {
		if step.Action != plan.MixCycle || step.Note == "blend" {
			continue
		}
		liquid, ok := pl.Level(step.Item, step.Well)
		if !ok {
			continue
		}
		if step.VolumeUL > liquid.Peak+0.05 {
			out = append(out, Finding{
				Rule: "mix-volume", Severity: Error, Step: step.Index, Line: step.Line,
				Message: fmt.Sprintf("mixing %.1f ul in %s %s, which never holds more than %.1f ul",
					step.VolumeUL, step.Item, step.Well, liquid.Peak),
			})
		}
	}
	return dedupe(out)
}

func carryoverRule(pl *plan.Plan) []Finding {
	var out []Finding
	for _, use := range pl.TipUses {
		if len(use.Reagents) < 2 {
			continue
		}
		out = append(out, Finding{
			Rule: "carryover", Severity: Error, Line: use.FirstLine,
			Message: fmt.Sprintf("tip %d carries %s, so one reagent is dragged into another",
				use.Tip, joinReagents(use.Reagents)),
		})
	}
	return out
}

func tipRule(pl *plan.Plan, d *deck.Deck) ([]Finding, []BoxUse) {
	var out []Finding
	used := make(map[string]int)
	for tip := 1; tip <= pl.Tips; tip++ {
		box := d.TipBoxOf(tip)
		if box == nil {
			out = append(out, Finding{
				Rule: "tips", Severity: Error, Line: 0,
				Message: fmt.Sprintf("the run needs %d tips but the deck holds %d, so tip %d has no box to come from",
					pl.Tips, d.TipCapacity(), tip),
			})
			break
		}
		used[box.ID]++
	}
	boxes := d.TipBoxes()
	usage := make([]BoxUse, 0, len(boxes))
	for _, box := range boxes {
		usage = append(usage, BoxUse{ID: box.ID, Slot: box.Slot, Used: used[box.ID], Of: deck.TipsPerBox})
	}
	return out, usage
}

func dedupe(findings []Finding) []Finding {
	seen := make(map[string]bool)
	out := make([]Finding, 0, len(findings))
	for _, f := range findings {
		key := f.Rule + "|" + f.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

func sortFindings(findings []Finding) {
	order := make(map[string]int, len(Rules()))
	for i, rule := range Rules() {
		order[rule] = i
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if order[findings[i].Rule] != order[findings[j].Rule] {
			return order[findings[i].Rule] < order[findings[j].Rule]
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Message < findings[j].Message
	})
}

func joinReagents(reagents []string) string {
	if len(reagents) == 0 {
		return "nothing"
	}
	out := reagents[0]
	for _, r := range reagents[1:] {
		out += " and " + r
	}
	return out
}

// WellMap renders the modelled liquid of one labware as a grid, which is how a
// technician checks a plan against the plate in front of them.
func WellMap(pl *plan.Plan, item string) string {
	geo, ok := pl.Geometry(item)
	if !ok {
		return fmt.Sprintf("%s is not in the protocol\n", item)
	}
	out := fmt.Sprintf("%s (%s)\n", item, geo.Label)
	header := "    "
	for col := 1; col <= geo.Cols; col++ {
		header += fmt.Sprintf("%7d", col)
	}
	out += header + "\n"
	for row := 0; row < geo.Rows; row++ {
		line := fmt.Sprintf("%c   ", 'A'+rune(row))
		for col := 1; col <= geo.Cols; col++ {
			liquid, ok := pl.Level(item, labware.Well{Row: row, Col: col})
			if !ok {
				line += fmt.Sprintf("%7s", ".")
				continue
			}
			line += fmt.Sprintf("%7.1f", liquid.VolumeUL)
		}
		out += line + "\n"
	}
	return out
}
