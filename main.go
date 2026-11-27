// yurt keeps local files and a repo in sync. It takes no arguments.
package main

import (
	"fmt"
	"os"

	"golang.org/x/term"

	"yurt/internal/ui"
)

func main() {
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "yurt takes no arguments")
		os.Exit(2)
	}
	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "yurt: don't run as root, press R for system mode")
		os.Exit(1)
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Fprintln(os.Stderr, "yurt needs a terminal")
		os.Exit(1)
	}
	if err := ui.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "yurt:", err)
		os.Exit(1)
	}
}
