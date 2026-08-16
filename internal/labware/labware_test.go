package labware

import "testing"

func TestParseWell(t *testing.T) {
	cases := []struct {
		text string
		want Well
	}{
		{"A1", Well{Row: 0, Col: 1}},
		{"a1", Well{Row: 0, Col: 1}},
		{"H12", Well{Row: 7, Col: 12}},
		{"P24", Well{Row: 15, Col: 24}},
	}
	for _, tc := range cases {
		got, err := ParseWell(tc.text)
		if err != nil {
			t.Fatalf("ParseWell(%q): %v", tc.text, err)
		}
		if got != tc.want {
			t.Fatalf("ParseWell(%q)=%+v want %+v", tc.text, got, tc.want)
		}
		if round := got.String(); round != canonical(tc.text) {
			t.Fatalf("%q round trips to %q", tc.text, round)
		}
	}
	for _, bad := range []string{"", "A", "1", "A0", "Q1", "AA", "A-1", "A1.5"} {
		if _, err := ParseWell(bad); err == nil {
			t.Fatalf("ParseWell(%q) should fail", bad)
		}
	}
}

func canonical(text string) string {
	w, err := ParseWell(text)
	if err != nil {
		return text
	}
	return w.String()
}

func TestGeometryIndexing(t *testing.T) {
	plate, ok := Of(Plate96)
	if !ok {
		t.Fatal("a 96 well plate should be a known geometry")
	}
	if plate.Rows != 8 || plate.Cols != 12 || plate.Count() != 96 {
		t.Fatalf("96 well plate is %dx%d = %d", plate.Rows, plate.Cols, plate.Count())
	}
	// Column-major: A1 is 0, H1 is 7, A2 is 8.
	for _, tc := range []struct {
		well  string
		index int
	}{{"A1", 0}, {"B1", 1}, {"H1", 7}, {"A2", 8}, {"H12", 95}} {
		w, _ := ParseWell(tc.well)
		got, ok := plate.Index(w)
		if !ok || got != tc.index {
			t.Fatalf("Index(%s)=%d,%v want %d", tc.well, got, ok, tc.index)
		}
		back, ok := plate.WellAt(tc.index)
		if !ok || back != w {
			t.Fatalf("WellAt(%d)=%s want %s", tc.index, back, tc.well)
		}
	}
	if _, ok := plate.WellAt(96); ok {
		t.Fatal("a 96 well plate has no well 96")
	}
	outside, _ := ParseWell("I1")
	if plate.Holds(outside) {
		t.Fatal("a 96 well plate has no row I")
	}
	if _, ok := plate.Index(outside); ok {
		t.Fatal("Index should refuse a well the plate does not have")
	}
	if got := len(plate.Wells()); got != 96 {
		t.Fatalf("Wells() gave %d wells", got)
	}
	if first := plate.Wells()[0].String(); first != "A1" {
		t.Fatalf("the first well is %s", first)
	}
}

func TestGeometriesAreConsistent(t *testing.T) {
	for _, kind := range Kinds() {
		geo, ok := Of(kind)
		if !ok {
			t.Fatalf("%s has no geometry", kind)
		}
		if geo.Kind != kind {
			t.Fatalf("%s reports kind %s", kind, geo.Kind)
		}
		if geo.Rows < 1 || geo.Cols < 1 {
			t.Fatalf("%s is %dx%d", kind, geo.Rows, geo.Cols)
		}
		if geo.Label == "" {
			t.Fatalf("%s has no label", kind)
		}
		if geo.Dead > geo.Capacity && geo.Capacity > 0 {
			t.Fatalf("%s cannot have %g ul dead in a %g ul well", kind, geo.Dead, geo.Capacity)
		}
		wells := geo.Wells()
		if len(wells) != geo.Count() {
			t.Fatalf("%s lists %d of %d wells", kind, len(wells), geo.Count())
		}
	}
	if _, ok := Of(Kind("plate1536")); ok {
		t.Fatal("an unknown kind should have no geometry")
	}
}

func TestKindFromWord(t *testing.T) {
	for word, want := range map[string]Kind{
		"96": Plate96, "384": Plate384, "24": Plate24,
		"trough": Trough, "TROUGH": Trough, "tips": TipBox, "tipbox": TipBox,
	} {
		got, ok := KindFromWord(word)
		if !ok || got != want {
			t.Fatalf("KindFromWord(%q)=%s,%v want %s", word, got, ok, want)
		}
	}
	if _, ok := KindFromWord("1536"); ok {
		t.Fatal("1536 is not a format this tool knows")
	}
}

func TestParseRangeAndExpand(t *testing.T) {
	plate, _ := Of(Plate96)

	single, err := ParseRange("C4")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	if single.From != single.To || single.String() != "C4" {
		t.Fatalf("a single well range is %+v (%s)", single, single)
	}
	wells, err := plate.Expand(single)
	if err != nil || len(wells) != 1 || wells[0].String() != "C4" {
		t.Fatalf("Expand(C4)=%v err=%v", wells, err)
	}

	run, err := ParseRange("A1..H1")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	if run.String() != "A1..H1" {
		t.Fatalf("range prints as %s", run)
	}
	wells, err = plate.Expand(run)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(wells) != 8 || wells[0].String() != "A1" || wells[7].String() != "H1" {
		t.Fatalf("Expand(A1..H1) gave %v", wells)
	}

	// A range may run backwards, which is a reverse pass.
	back, _ := ParseRange("H1..A1")
	wells, err = plate.Expand(back)
	if err != nil {
		t.Fatalf("Expand backwards: %v", err)
	}
	if len(wells) != 8 || wells[0].String() != "H1" || wells[7].String() != "A1" {
		t.Fatalf("Expand(H1..A1) gave %v", wells)
	}

	// A range may cross a column boundary: G1, H1, A2, B2.
	across, _ := ParseRange("G1..B2")
	wells, err = plate.Expand(across)
	if err != nil {
		t.Fatalf("Expand across: %v", err)
	}
	if len(wells) != 4 {
		t.Fatalf("Expand(G1..B2) gave %d wells: %v", len(wells), wells)
	}
	if plate.Format(wells) != "G1..B2" {
		t.Fatalf("Expand(G1..B2) walked %v", wells)
	}

	outside, _ := ParseRange("A1..A13")
	if _, err := plate.Expand(outside); err == nil {
		t.Fatal("A13 is outside a 96 well plate")
	}
	if _, err := ParseRange("A1..zz"); err == nil {
		t.Fatal("zz is not a well")
	}
	if _, err := ParseRange("nonsense"); err == nil {
		t.Fatal("nonsense is not a range")
	}
}

func TestFormat(t *testing.T) {
	plate, _ := Of(Plate96)
	run, _ := ParseRange("A1..H1")
	wells, _ := plate.Expand(run)
	if got := plate.Format(wells); got != "A1..H1" {
		t.Fatalf("Format of a forward run is %q", got)
	}
	Reverse(wells)
	if got := plate.Format(wells); got != "H1..A1" {
		t.Fatalf("Format of a reversed run is %q", got)
	}
	scattered := []Well{{Row: 0, Col: 1}, {Row: 2, Col: 3}}
	if got := plate.Format(scattered); got != "A1,C3" {
		t.Fatalf("Format of a scattered list is %q", got)
	}
	if got := plate.Format(nil); got != "-" {
		t.Fatalf("Format of nothing is %q", got)
	}
	if got := plate.Format(wells[:1]); got != "H1" {
		t.Fatalf("Format of one well is %q", got)
	}
}

func TestBatch(t *testing.T) {
	plate, _ := Of(Plate96)
	run, _ := ParseRange("A1..H2")
	wells, _ := plate.Expand(run)
	if len(wells) != 16 {
		t.Fatalf("A1..H2 is %d wells", len(wells))
	}

	groups := Batch(wells, 8)
	if len(groups) != 2 {
		t.Fatalf("16 wells in groups of 8 make %d groups", len(groups))
	}
	for i, group := range groups {
		if len(group) != 8 {
			t.Fatalf("group %d holds %d wells", i, len(group))
		}
	}
	if groups[0][0].String() != "A1" || groups[1][0].String() != "A2" {
		t.Fatalf("groups start at %s and %s", groups[0][0], groups[1][0])
	}

	// The last group takes what is left over.
	uneven := Batch(wells, 6)
	if len(uneven) != 3 {
		t.Fatalf("16 wells in groups of 6 make %d groups", len(uneven))
	}
	if len(uneven[2]) != 4 {
		t.Fatalf("the last group holds %d wells", len(uneven[2]))
	}
	total := 0
	for _, group := range uneven {
		total += len(group)
	}
	if total != len(wells) {
		t.Fatalf("the groups hold %d of %d wells", total, len(wells))
	}

	if Batch(wells, 0) != nil {
		t.Fatal("a group size of zero makes no groups")
	}
	if Batch(nil, 8) != nil {
		t.Fatal("no wells make no groups")
	}
}

func TestReverse(t *testing.T) {
	wells := []Well{{Row: 0, Col: 1}, {Row: 1, Col: 1}, {Row: 2, Col: 1}}
	Reverse(wells)
	if wells[0].Row != 2 || wells[2].Row != 0 {
		t.Fatalf("Reverse gave %v", wells)
	}
	Reverse(wells)
	if wells[0].Row != 0 || wells[2].Row != 2 {
		t.Fatalf("reversing twice gave %v", wells)
	}
	Reverse(nil)
}
