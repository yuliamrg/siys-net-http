// Command siys es la CLI de SIYS por HTTP directo (versión Go, en migración).
package main

import (
	"os"

	"github.com/yuliamrg/siys-net-http/internal/cli"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], os.Stdout, os.Stderr))
}
