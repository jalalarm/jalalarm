// Command jm runs Claude/Codex agents in sandboxes across many repos.
package main

import (
	"os"

	"github.com/jalalarm/jalalarm/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:])) }
