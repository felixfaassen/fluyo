// Command fluyo is the Fluyo CLI.
package main

import (
	"os"

	"github.com/felixfaassen/fluyo/internal/cli"
	// The image is FROM scratch: without these roots every https fetch (signature pictures) fails.
	_ "golang.org/x/crypto/x509roots/fallback"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
