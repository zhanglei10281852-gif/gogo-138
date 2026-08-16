# aliquot

`aliquot` compiles the automation scripts that drive a laboratory liquid
handling workstation, and checks them before anybody puts a plate on the deck.

A protocol script says what should happen in the language a bench scientist
uses: put a plate on slot 1, a trough on slot 5, a tip box on slot 9, then move
20 microlitres from column 1 of the sample plate into column 1 of the
destination plate. The workstation does not understand any of that. It runs a
worklist: pick tip 1, aspirate 20 from `src A1`, dispense 20 into `dst A1`, drop
the tip. `aliquot` is the compiler between the two, and the validator that
catches the mistakes that would otherwise be discovered halfway through a run.

Everything is the Go standard library. There is no network access, no database
and no external tooling.

## Why a compiler and not a template

The interesting part is not the translation, it is the machine limits:

- A tip carries 200 microlitres, so a 450 microlitre transfer is three
  aspirates, not one.
- One aspirate can feed up to eight destinations, and the head walks those
  destinations as a serpentine so it never crosses the plate empty.
- Tips are a finite resource. A fresh tip per aspirate over a whole 96 well
  plate is 96 tips, and a deck with one tip box has exactly 96.
- A trough is wider than a deck slot, so it covers the slot beside it.
- A tip that has held one reagent must not go into another.
- A well that overflows, or a source drawn below the level a tip can still
  reach, ruins the run silently.

## The script language

Line oriented, `#` starts a comment, keywords are case insensitive.

| Statement                                                                                      | Meaning                                         |
| ---------------------------------------------------------------------------------------------- | ----------------------------------------------- |
| `PLATE <name> <96\|384\|24> SLOT <n>`                                                          | stand a plate on a deck slot                    |
| `TROUGH <name> SLOT <n>`                                                                       | stand an eight channel reagent trough on a slot |
| `TIPS <name> SLOT <n>`                                                                         | stand a tip box on a slot                       |
| `TIPPOLICY per-aspirate\|per-source\|reuse`                                                    | when to put on a fresh tip                      |
| `FILL <name> <range> <ul> OF <reagent>`                                                        | declare the liquid the run starts with          |
| `TRANSFER <ul> FROM <name> <range> TO <name> <range>`                                          | move liquid                                     |
| `DILUTE <f> STAGES <n> VOLUME <ul> FROM <name> <well> ALONG <name> <range> WITH <name> <well>` | lay down a serial dilution                      |
| `MIX <name> <range> <n> TIMES <ul>`                                                            | pipette up and down in place                    |

Wells are written `A1`, ranges as `A1..H1`. Ranges walk in column-major order,
which is the order the eight channel head travels in, and may run backwards.

## The deck

Twelve slots, three rows of four, numbered from the front left:

```
 1  2  3  4
 5  6  7  8
 9 10 11 12
```

Slot 12 is the tip disposal chute and carries no labware. Tip boxes only reach
the back row. A trough covers the slot to its right as well, so it needs a free
slot beside it in the same row.

## Commands

```
aliquot protocols                       list the example protocols
aliquot show      -protocol plate-copy  print the protocol source
aliquot deck      -protocol normalise   draw the deck as it must be laid out
aliquot declared  -protocol normalise   echo the protocol as the compiler read it
aliquot summary   -protocol normalise   print the setup sheet
aliquot compile   -protocol plate-copy  write the machine worklist
aliquot levels    -protocol normalise   list the liquid left in every well
aliquot map       -protocol normalise -labware dst
aliquot tips      -protocol deep-plate  list how the run works through the boxes
aliquot dilute    -protocol serial-dilution
aliquot reagents  -protocol normalise   list which reagents end up where
aliquot check     -protocol deep-plate  report everything that would go wrong
```

Any command takes `-file <path>` instead of `-protocol <name>`.

Exit codes: `0` the command ran and found nothing wrong, `1` the protocol could
not be read, laid out or compiled, `2` the command ran but the checker found
something.

## Example

```
$ aliquot compile -protocol plate-copy
# worklist for plate-copy, 32 moves, 8 tips
#  no act  tip labware  well        ul reagent        note
    1 tip    1 -        -              -              from tb A1
    2 asp    1 src      A1        20.0 sample
    3 dsp    1 dst      A1        20.0 sample
    4 drop   1 -        -              -              waste
...
```

```
$ aliquot check -protocol deep-plate
417 moves, 99 aspirates, 99 tips, verdict error
1 errors, 0 warnings, rules tips
  error   tips        the run needs 99 tips but the deck holds 96, so tip 97 has no box to come from
```

## Layout

```
cmd/aliquot/       process entry point
internal/labware/  plate geometry and well addressing
internal/deck/     the working surface, slot rules and tip inventory
internal/script/   the protocol language parser
internal/plan/     the compiler: splitting, grouping, tips and liquid tracking
internal/check/    the static rules a run is judged against
internal/worklist/ machine worklist and human reports
internal/cli/      command dispatch and the example protocols
```

## Building and testing

```
go build ./...
go test -timeout=120s -count=1 ./...
docker build -t aliquot .
docker run --rm aliquot check -protocol serial-dilution
```
