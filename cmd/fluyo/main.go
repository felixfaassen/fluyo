// Command fluyo is the Fluyo CLI.
package main

import (
	"os"

	"github.com/felixfaassen/fluyo/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
