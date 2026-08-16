package deck

import (
	"strings"
	"testing"

	"aliquot/internal/labware"
)

func TestSlotGeometry(t *testing.T) {
	if Row(1) != 1 || Row(4) != 1 || Row(5) != 2 || Row(9) != 3 || Row(12) != 3 {
		t.Fatal("the deck is three rows of four")
	}
	if Column(1) != 1 || Column(4) != 4 || Column(5) != 1 || Column(11) != 3 {
		t.Fatal("slot columns are wrong")
	}
	if TipRowFirst() != 9 {
		t.Fatalf("the back row starts at slot %d", TipRowFirst())
	}
	// Inside a row the neighbour to the right is the next slot.
	for slot, want := range map[int]int{1: 2, 2: 3, 3: 4, 5: 6, 6: 7, 7: 8, 9: 10, 10: 11} {
		got, ok := RightOf(slot)
		if !ok || got != want {
			t.Fatalf("RightOf(%d)=%d,%v want %d", slot, got, ok, want)
		}
	}
	for _, slot := range []int{0, -1, 13, 99} {
		if _, ok := RightOf(slot); ok {
			t.Fatalf("slot %d is not on the deck, it has no neighbour", slot)
		}
	}
}

func TestPlaceHappyPath(t *testing.T) {
	d := New()
	if err := d.Place("src", labware.Plate96, 1); err != nil {
		t.Fatalf("place src: %v", err)
	}
	if err := d.Place("dst", labware.Plate384, 2); err != nil {
		t.Fatalf("place dst: %v", err)
	}
	if err := d.Place("tb", labware.TipBox, 9); err != nil {
		t.Fatalf("place tips: %v", err)
	}
	if !d.Has("src") || d.Has("nope") {
		t.Fatal("Has does not agree with what was placed")
	}
	src, ok := d.Item("src")
	if !ok || src.Slot != 1 || src.Geometry.Kind != labware.Plate96 {
		t.Fatalf("src is %+v", src)
	}
	if at, ok := d.At(2); !ok || at.ID != "dst" {
		t.Fatalf("slot 2 carries %+v", at)
	}
	if _, ok := d.At(7); ok {
		t.Fatal("slot 7 is empty")
	}
	items := d.Items()
	if len(items) != 3 || items[0].Slot != 1 || items[2].Slot != 9 {
		t.Fatalf("Items is %+v", items)
	}
	if got := strings.Join(d.Names(), ","); got != "src,dst,tb" {
		t.Fatalf("Names is %q", got)
	}
	if got := d.TipCapacity(); got != 96 {
		t.Fatalf("one tip box holds %d tips", got)
	}
}

func TestPlaceRejectsBadSlots(t *testing.T) {
	d := New()
	if err := d.Place("", labware.Plate96, 1); err == nil {
		t.Fatal("labware needs a name")
	}
	if err := d.Place("a", labware.Kind("plate1536"), 1); err == nil {
		t.Fatal("an unknown kind cannot be placed")
	}
	for _, slot := range []int{0, -3, 13, 40} {
		if err := d.Place("a", labware.Plate96, slot); err == nil {
			t.Fatalf("slot %d does not exist", slot)
		}
	}
	if err := d.Place("a", labware.Plate96, WasteSlot); err == nil {
		t.Fatal("the waste chute carries no labware")
	}
	if err := d.Place("a", labware.Plate96, 1); err != nil {
		t.Fatalf("place a: %v", err)
	}
	if err := d.Place("a", labware.Plate96, 2); err == nil {
		t.Fatal("one name cannot be on the deck twice")
	}
	err := d.Place("b", labware.Plate96, 1)
	if err == nil || !strings.Contains(err.Error(), "already carries a") {
		t.Fatalf("placing on an occupied slot gave %v", err)
	}
}

func TestTipBoxesLiveOnTheBackRow(t *testing.T) {
	for _, slot := range []int{1, 2, 5, 8} {
		d := New()
		err := d.Place("tb", labware.TipBox, slot)
		if err == nil {
			t.Fatalf("a tip box should not stand on slot %d", slot)
		}
		if !strings.Contains(err.Error(), "back row") {
			t.Fatalf("slot %d gave %v", slot, err)
		}
	}
	for _, slot := range []int{9, 10, 11} {
		d := New()
		if err := d.Place("tb", labware.TipBox, slot); err != nil {
			t.Fatalf("a tip box belongs on slot %d: %v", slot, err)
		}
	}
}

func TestTroughOverhang(t *testing.T) {
	// A trough covers the slot to its right as well.
	d := New()
	if err := d.Place("buf", labware.Trough, 5); err != nil {
		t.Fatalf("place trough: %v", err)
	}
	if owner, ok := d.Overhang(6); !ok || owner != "buf" {
		t.Fatalf("slot 6 should be covered by buf, got %q,%v", owner, ok)
	}
	err := d.Place("dst", labware.Plate96, 6)
	if err == nil || !strings.Contains(err.Error(), "overhang") {
		t.Fatalf("slot 6 is under the trough, got %v", err)
	}
	if err := d.Place("dst", labware.Plate96, 7); err != nil {
		t.Fatalf("slot 7 is free: %v", err)
	}

	// The slot a trough needs must be free when the trough goes down.
	d2 := New()
	if err := d2.Place("dst", labware.Plate96, 2); err != nil {
		t.Fatalf("place plate: %v", err)
	}
	err = d2.Place("buf", labware.Trough, 1)
	if err == nil || !strings.Contains(err.Error(), "needs slot 2 free") {
		t.Fatalf("a trough at slot 1 needs slot 2, got %v", err)
	}

	// Two troughs cannot share an overhang.
	d3 := New()
	if err := d3.Place("one", labware.Trough, 1); err != nil {
		t.Fatalf("place first trough: %v", err)
	}
	err = d3.Place("two", labware.Trough, 2)
	if err == nil || !strings.Contains(err.Error(), "overhang") {
		t.Fatalf("slot 2 is under the first trough, got %v", err)
	}
	if err := d3.Place("three", labware.Trough, 5); err != nil {
		t.Fatalf("a trough on the next row is fine: %v", err)
	}
	describe := strings.Join(d3.Describe(), "\n")
	if !strings.Contains(describe, "overhangs slot 2") {
		t.Fatalf("the setup sheet does not mention the overhang:\n%s", describe)
	}
}

func TestTipNumbering(t *testing.T) {
	d := New()
	if err := d.Place("first", labware.TipBox, 9); err != nil {
		t.Fatalf("place first box: %v", err)
	}
	if err := d.Place("second", labware.TipBox, 10); err != nil {
		t.Fatalf("place second box: %v", err)
	}
	if got := d.TipCapacity(); got != 192 {
		t.Fatalf("two boxes hold %d tips", got)
	}
	boxes := d.TipBoxes()
	if len(boxes) != 2 || boxes[0].ID != "first" || boxes[1].ID != "second" {
		t.Fatalf("the boxes are worked through as %+v", boxes)
	}
	for tip, want := range map[int]string{1: "first", 96: "first", 97: "second", 192: "second"} {
		box := d.TipBoxOf(tip)
		if box == nil || box.ID != want {
			t.Fatalf("tip %d comes from %v, want %s", tip, box, want)
		}
	}
	for _, tip := range []int{0, -1, 193, 500} {
		if box := d.TipBoxOf(tip); box != nil {
			t.Fatalf("tip %d should have no box, got %s", tip, box.ID)
		}
	}
	for tip, want := range map[int]string{1: "A1", 2: "B1", 9: "A2", 96: "H12", 97: "A1"} {
		_, well, ok := d.TipWell(tip)
		if !ok || well.String() != want {
			t.Fatalf("tip %d sits at %s,%v want %s", tip, well, ok, want)
		}
	}
	if _, _, ok := d.TipWell(193); ok {
		t.Fatal("tip 193 is beyond the deck")
	}
}

func TestRender(t *testing.T) {
	d := New()
	_ = d.Place("src", labware.Plate96, 1)
	_ = d.Place("buf", labware.Trough, 5)
	_ = d.Place("tb", labware.TipBox, 9)
	drawn := d.Render()
	for _, want := range []string{"row 1", "row 2", "row 3", "src(96)", "buf(trough)", "^buf", "waste", "1 boxes, 96 tips"} {
		if !strings.Contains(drawn, want) {
			t.Fatalf("the deck drawing has no %q:\n%s", want, drawn)
		}
	}
	sheet := strings.Join(d.Describe(), "\n")
	if !strings.Contains(sheet, "96 well plate") || !strings.Contains(sheet, "8 channel trough") {
		t.Fatalf("the setup sheet is:\n%s", sheet)
	}
}
