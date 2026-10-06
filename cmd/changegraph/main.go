package main

import (
	"fmt"
	"os"
)

// version is the development placeholder until release packaging (T51).
func version() string {
	return "0.0.0-dev"
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "changegraph: expected a subcommand (try \"version\")")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version())
	default:
		fmt.Fprintf(os.Stderr, "changegraph: unknown subcommand %q\n", os.Args[1])
		os.Exit(2)
	}
}
