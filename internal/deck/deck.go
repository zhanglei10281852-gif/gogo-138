// Package deck models the working surface of the pipetting workstation: twelve
// numbered slots in three rows of four, what may stand on each of them, and the
// tips they hold.
//
// The slots are numbered left to right, front row first:
//
//	1  2  3  4
//	5  6  7  8
//	9 10 11 12
//
// Slot 12 is the tip disposal chute and carries no labware. Tip boxes only
// reach the back row. A trough is wider than one slot and covers the slot to
// its right as well, so it can only stand where there is a free slot beside it
// in the same row.
package deck

import (
	"fmt"
	"sort"
	"strings"

	"aliquot/internal/labware"
)

// Deck layout constants.
const (
	// Slots is the number of slots on the deck.
	Slots = 12
	// SlotsPerRow is how many slots stand side by side in one row.
	SlotsPerRow = 4
	// WasteSlot is the tip disposal chute and holds no labware.
	WasteSlot = 12
	// TipsPerBox is how many tips one box holds.
	TipsPerBox = 96
)

// Item is one piece of labware standing on the deck.
type Item struct {
	ID       string
	Slot     int
	Geometry labware.Geometry
}

// Deck is a populated working surface.
type Deck struct {
	items  []Item
	bySlot map[int]string
	byID   map[string]int
	shadow map[int]string
}

// New returns an empty deck.
func New() *Deck {
	return &Deck{
		bySlot: make(map[int]string),
		byID:   make(map[string]int),
		shadow: make(map[int]string),
	}
}

// Row is the deck row a slot belongs to, counting from one at the front.
func Row(slot int) int { return (slot-1)/SlotsPerRow + 1 }

// Column is the position of a slot within its row, counting from one.
func Column(slot int) int { return (slot-1)%SlotsPerRow + 1 }

// RightOf is the slot immediately to the right of a slot in the same row. The
// rightmost slot of a row has no neighbour to its right: the deck ends there.
func RightOf(slot int) (int, bool) {
	if slot < 1 || slot > Slots {
		return 0, false
	}
	if slot%SlotsPerRow == 0 {
		return 0, false
	}
	return slot + 1, true
}

// TipRowFirst is the first slot of the back row, where tip boxes live.
func TipRowFirst() int { return Slots - SlotsPerRow + 1 }

// Place stands a piece of labware on a slot and enforces the layout rules.
func (d *Deck) Place(id string, kind labware.Kind, slot int) error {
	if id == "" {
		return fmt.Errorf("labware needs a name")
	}
	geo, ok := labware.Of(kind)
	if !ok {
		return fmt.Errorf("%s is not a kind of labware this deck knows", kind)
	}
	if slot < 1 || slot > Slots {
		return fmt.Errorf("slot %d does not exist, the deck has slots 1 to %d", slot, Slots)
	}
	if slot == WasteSlot {
		return fmt.Errorf("slot %d is the tip disposal chute and carries no labware", WasteSlot)
	}
	if _, taken := d.byID[id]; taken {
		return fmt.Errorf("labware %s is already on the deck", id)
	}
	if other, taken := d.bySlot[slot]; taken {
		return fmt.Errorf("slot %d already carries %s", slot, other)
	}
	if other, covered := d.shadow[slot]; covered {
		return fmt.Errorf("slot %d is covered by the overhang of trough %s", slot, other)
	}
	if kind == labware.TipBox && slot < TipRowFirst() {
		return fmt.Errorf("tip box %s must stand on the back row (slots %d to %d), not slot %d",
			id, TipRowFirst(), Slots-1, slot)
	}
	overhang := 0
	if kind == labware.Trough {
		right, ok := RightOf(slot)
		if !ok {
			return fmt.Errorf("trough %s at slot %d overhangs the right edge of the deck", id, slot)
		}
		if other, taken := d.bySlot[right]; taken {
			return fmt.Errorf("trough %s at slot %d needs slot %d free for its overhang, but %s stands there",
				id, slot, right, other)
		}
		if other, covered := d.shadow[right]; covered {
			return fmt.Errorf("trough %s at slot %d needs slot %d free for its overhang, but trough %s already covers it",
				id, slot, right, other)
		}
		if right == WasteSlot {
			return fmt.Errorf("trough %s at slot %d would hang over the tip disposal chute", id, slot)
		}
		overhang = right
	}

	d.items = append(d.items, Item{ID: id, Slot: slot, Geometry: geo})
	d.byID[id] = len(d.items) - 1
	d.bySlot[slot] = id
	if overhang != 0 {
		d.shadow[overhang] = id
	}
	return nil
}

// Item looks up a piece of labware by name.
func (d *Deck) Item(id string) (Item, bool) {
	idx, ok := d.byID[id]
	if !ok {
		return Item{}, false
	}
	return d.items[idx], true
}

// Has reports whether the deck carries labware of that name.
func (d *Deck) Has(id string) bool {
	_, ok := d.byID[id]
	return ok
}

// At looks up whatever stands on a slot.
func (d *Deck) At(slot int) (Item, bool) {
	id, ok := d.bySlot[slot]
	if !ok {
		return Item{}, false
	}
	return d.Item(id)
}

// Items lists the labware on the deck ordered by slot.
func (d *Deck) Items() []Item {
	out := make([]Item, len(d.items))
	copy(out, d.items)
	sort.Slice(out, func(i, j int) bool { return out[i].Slot < out[j].Slot })
	return out
}

// Names lists the labware names on the deck ordered by slot.
func (d *Deck) Names() []string {
	items := d.Items()
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

// TipBoxes lists the tip boxes ordered by slot, which is the order the head
// works through them.
func (d *Deck) TipBoxes() []Item {
	var out []Item
	for _, it := range d.Items() {
		if it.Geometry.Kind == labware.TipBox {
			out = append(out, it)
		}
	}
	return out
}

// TipCapacity is how many tips the deck holds in total.
func (d *Deck) TipCapacity() int { return TipsPerBox * len(d.TipBoxes()) }

// TipBoxOf returns the box a tip number comes from, counting tips from one and
// working through the boxes in slot order. It returns nil once the tip number
// runs past the tips the deck actually holds.
func (d *Deck) TipBoxOf(tip int) *Item {
	if tip < 1 {
		return nil
	}
	boxes := d.TipBoxes()
	index := (tip - 1) / TipsPerBox
	if index >= len(boxes) {
		return nil
	}
	box := boxes[index]
	return &box
}

// TipWell returns the box name and the well a tip number is picked from.
func (d *Deck) TipWell(tip int) (string, labware.Well, bool) {
	box := d.TipBoxOf(tip)
	if box == nil {
		return "", labware.Well{}, false
	}
	well, ok := box.Geometry.WellAt((tip - 1) % TipsPerBox)
	if !ok {
		return "", labware.Well{}, false
	}
	return box.ID, well, true
}

// Render draws the deck as it would be laid out on the bench.
func (d *Deck) Render() string {
	var b strings.Builder
	for row := Row(Slots); row >= 1; row-- {
		cells := make([]string, 0, SlotsPerRow)
		for col := 1; col <= SlotsPerRow; col++ {
			slot := (row-1)*SlotsPerRow + col
			cells = append(cells, fmt.Sprintf("%-18s", d.cell(slot)))
		}
		fmt.Fprintf(&b, "row %d | %s\n", row, strings.TrimRight(strings.Join(cells, ""), " "))
	}
	boxes := d.TipBoxes()
	fmt.Fprintf(&b, "tips  | %d boxes, %d tips\n", len(boxes), d.TipCapacity())
	return b.String()
}

func (d *Deck) cell(slot int) string {
	if slot == WasteSlot {
		return fmt.Sprintf("%2d waste", slot)
	}
	if it, ok := d.At(slot); ok {
		return fmt.Sprintf("%2d %s(%s)", slot, it.ID, shortKind(it.Geometry.Kind))
	}
	if other, covered := d.shadow[slot]; covered {
		return fmt.Sprintf("%2d ^%s", slot, other)
	}
	return fmt.Sprintf("%2d .", slot)
}

func shortKind(kind labware.Kind) string {
	switch kind {
	case labware.Plate96:
		return "96"
	case labware.Plate384:
		return "384"
	case labware.Plate24:
		return "24"
	case labware.Trough:
		return "trough"
	case labware.TipBox:
		return "tips"
	}
	return string(kind)
}

// Describe lists the deck as lines for a setup sheet.
func (d *Deck) Describe() []string {
	items := d.Items()
	out := make([]string, 0, len(items))
	for _, it := range items {
		line := fmt.Sprintf("slot %2d  %-8s %-18s %3d wells", it.Slot, it.ID, it.Geometry.Label, it.Geometry.Count())
		for slot, owner := range d.shadow {
			if owner == it.ID {
				line += fmt.Sprintf(", overhangs slot %d", slot)
			}
		}
		out = append(out, line)
	}
	return out
}

// Overhang reports which trough, if any, covers a slot with its overhang.
func (d *Deck) Overhang(slot int) (string, bool) {
	owner, ok := d.shadow[slot]
	return owner, ok
}
