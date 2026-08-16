// Command aliquot compiles pipetting protocol scripts into the worklists a
// laboratory liquid handling workstation runs, and checks them before anybody
// puts a plate on the deck.
package main

import (
	"os"

	"aliquot/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
