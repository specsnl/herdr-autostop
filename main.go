// Command herdr-autostop is the entry point of the herdr-autostop CLI.
//
// Power a herdr machine off after N idle hours, or N hours after boot.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/specsnl/herdr-autostop/internal/cmd"
)

// main is the only place in herdr-autostop that calls os.Exit. It skips
// deferred cleanup, so called from inside a command it would leave writers
// unflushed. Commands return an error; it is printed once, here.
func main() {
	if err := cmd.Execute(); err != nil {
		report(os.Stderr, err)

		os.Exit(1)
	}
}

// report prints err on stderr, which keeps stdout for the command's output.
func report(w io.Writer, err error) {
	fmt.Fprintln(w, "herdr-autostop:", err)
}
