package main

import (
	"fmt"
	"io"

	"github.com/iamcheyan/hoshi/internal/theme"
)

func runTheme(args []string, out, stderr io.Writer) int {
	const usage = "Usage: hoshi theme list [--source builtin|custom|nvim]"
	if len(args) == 0 || args[0] != "list" || (len(args) != 1 && (len(args) != 3 || args[1] != "--source")) {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	filter := ""
	if len(args) == 3 {
		filter = args[2]
		if filter != "nvim" && filter != "builtin" && filter != "custom" {
			fmt.Fprintln(stderr, usage)
			return 2
		}
	}
	theme.DiscoverNeovim()
	for _, name := range theme.Available() {
		if src := theme.Source(name); filter == "" || filter == src {
			fmt.Fprintf(out, "%s\t%s\n", name, src)
		}
	}
	return 0
}
