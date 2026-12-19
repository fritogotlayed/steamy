// Command steamy is a Steam CLI wrapper: launch games, open Proton prefixes,
// apply game tweaks and manage Proton GE versions.
package main

import (
	"os"

	"github.com/fritogotlayed/steamy/internal/cli"
)

func main() {
	// main stays tiny: all logic lives in packages that tests can reach.
	os.Exit(cli.Main(cli.NewApp(), os.Args[1:]))
}
