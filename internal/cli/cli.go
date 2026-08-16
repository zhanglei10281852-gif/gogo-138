// Package cli is the command line front end of aliquot, the pipetting protocol
// compiler.
//
// Every command reads one protocol, either a built-in example chosen with
// -protocol or a file given with -file, lays the deck out, compiles the script
// into machine moves and then reports on one aspect of the result.
//
// Exit codes: 0 when the command ran and found nothing wrong, 1 when the
// protocol could not be read, laid out or compiled, and 2 when the command ran
// but the checker found something.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"aliquot/internal/check"
	"aliquot/internal/deck"
	"aliquot/internal/plan"
	"aliquot/internal/script"
	"aliquot/internal/worklist"
)

// Exit codes.
const (
	// ExitOK means the command ran and found nothing wrong.
	ExitOK = 0
	// ExitFailed means the protocol could not be read or compiled.
	ExitFailed = 1
	// ExitFindings means the command ran but the checker found something.
	ExitFindings = 2
)

type command struct {
	name  string
	about string
	run   func(*session) int
}

var commands = []command{
	{"protocols", "list the example protocols", runProtocols},
	{"show", "print the protocol source", runShow},
	{"deck", "draw the deck as it must be laid out", runDeck},
	{"declared", "echo the protocol as the compiler read it", runDeclared},
	{"summary", "print the setup sheet", runSummary},
	{"compile", "write the machine worklist", runCompile},
	{"levels", "list the liquid left in every well", runLevels},
	{"map", "draw one piece of labware as a grid", runMap},
	{"tips", "list how the run works through the tip boxes", runTips},
	{"dilute", "list what a serial dilution achieves stage by stage", runDilute},
	{"reagents", "list which reagents end up where", runReagents},
	{"check", "report everything that would go wrong on the bench", runCheck},
}

type session struct {
	out  io.Writer
	err  io.Writer
	name string
	text string
	labw string

	proto *script.Protocol
	deck  *deck.Deck
	plan  *plan.Plan
}

// Run executes one command and returns the process exit code.
func Run(args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		usage(errOut)
		return ExitFailed
	}
	name := args[0]
	if name == "-h" || name == "--help" || name == "help" {
		usage(out)
		return ExitOK
	}
	var chosen *command
	for i := range commands {
		if commands[i].name == name {
			chosen = &commands[i]
			break
		}
	}
	if chosen == nil {
		fmt.Fprintf(errOut, "aliquot: %q is not a command\n", name)
		usage(errOut)
		return ExitFailed
	}

	set := flag.NewFlagSet("aliquot "+name, flag.ContinueOnError)
	set.SetOutput(errOut)
	protocol := set.String("protocol", "plate-copy", "name of a built-in protocol")
	file := set.String("file", "", "path to a protocol script")
	labw := set.String("labware", "", "name of the labware to draw")
	if err := set.Parse(args[1:]); err != nil {
		return ExitFailed
	}

	s := &session{out: out, err: errOut, labw: *labw}
	if chosen.name != "protocols" {
		if err := s.load(*protocol, *file); err != nil {
			fmt.Fprintf(errOut, "aliquot: %v\n", err)
			return ExitFailed
		}
	}
	return chosen.run(s)
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "aliquot compiles pipetting protocol scripts into workstation worklists.\n\n")
	fmt.Fprintf(w, "usage: aliquot <command> [-protocol name | -file path] [-labware name]\n\n")
	for _, c := range commands {
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.about)
	}
	fmt.Fprintf(w, "\nexit codes: 0 nothing wrong, 1 could not compile, 2 the checker found something\n")
}

func (s *session) load(protocol, file string) error {
	if file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("cannot read %s: %v", file, err)
		}
		s.name = file
		s.text = string(raw)
	} else {
		built, ok := Builtin(protocol)
		if !ok {
			return fmt.Errorf("%q is not a built-in protocol, try aliquot protocols", protocol)
		}
		s.name = built.Name
		s.text = built.Text
	}
	proto, err := script.Parse(s.name, s.text)
	if err != nil {
		return err
	}
	s.proto = proto
	return nil
}

func (s *session) layout() error {
	if s.deck != nil {
		return nil
	}
	d, err := plan.Layout(s.proto)
	if err != nil {
		return err
	}
	s.deck = d
	return nil
}

func (s *session) compile() error {
	if s.plan != nil {
		return nil
	}
	if err := s.layout(); err != nil {
		return err
	}
	pl, err := plan.Compile(s.proto, s.deck)
	if err != nil {
		return err
	}
	s.plan = pl
	return nil
}

func (s *session) fail(err error) int {
	fmt.Fprintf(s.err, "aliquot: %v\n", err)
	return ExitFailed
}

func runProtocols(s *session) int {
	for _, p := range Builtins() {
		fmt.Fprintf(s.out, "%-16s %s\n", p.Name, p.About)
	}
	return ExitOK
}

func runShow(s *session) int {
	fmt.Fprint(s.out, s.text)
	return ExitOK
}

func runDeck(s *session) int {
	if err := s.layout(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, s.deck.Render())
	for _, line := range s.deck.Describe() {
		fmt.Fprintf(s.out, "%s\n", line)
	}
	return ExitOK
}

func runDeclared(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Declared(s.proto))
	return ExitOK
}

func runSummary(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Summary(s.plan, s.deck))
	return ExitOK
}

func runCompile(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Emit(s.plan, s.deck))
	return ExitOK
}

func runLevels(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Levels(s.plan))
	return ExitOK
}

func runMap(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	name := s.labw
	if name == "" {
		names := s.plan.Items()
		if len(names) == 0 {
			return s.fail(fmt.Errorf("the protocol touches no labware"))
		}
		sort.Strings(names)
		name = names[0]
	}
	if _, ok := s.plan.Geometry(name); !ok {
		return s.fail(fmt.Errorf("%q is not labware in this protocol, it has %s",
			name, strings.Join(s.deck.Names(), ", ")))
	}
	fmt.Fprint(s.out, check.WellMap(s.plan, name))
	return ExitOK
}

func runTips(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	report := check.Validate(s.plan, s.deck)
	fmt.Fprint(s.out, worklist.Tips(s.plan, report))
	return ExitOK
}

func runDilute(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Dilutions(s.plan))
	if len(s.plan.Stages) == 0 {
		return ExitFindings
	}
	return ExitOK
}

func runReagents(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	fmt.Fprint(s.out, worklist.Reagents(s.plan))
	return ExitOK
}

func runCheck(s *session) int {
	if err := s.compile(); err != nil {
		return s.fail(err)
	}
	report := check.Validate(s.plan, s.deck)
	fmt.Fprint(s.out, worklist.Findings(report))
	if !report.OK() {
		return ExitFindings
	}
	return ExitOK
}
