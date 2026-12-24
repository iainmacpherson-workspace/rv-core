package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/iainmacpherson-workspace/rv-core/hook/claude"
	"github.com/iainmacpherson-workspace/rv-core/serve"
)

const usage = `usage:
  rv serve         holds the review. The editor starts it as a language server.
  rv hook claude   sends a hook event to the server. Claude Code starts it.
  rv check         shows the settings of Claude Code that are missing for this folder.`

// main runs the command in the arguments.
func main() {
	switch strings.Join(os.Args[1:], " ") {
	case "serve":
		if err := serve.Run(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "rv:", err)
			os.Exit(1)
		}
	case "hook claude":
		os.Exit(claude.Run(os.Stdin, os.Stdout, os.Stderr))
	case "check":
		problems, err := claude.Check(".")
		if err != nil {
			problems = []string{err.Error()}
		}
		if len(problems) > 0 {
			fmt.Println(strings.Join(problems, "\n"))
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(1) // from a hook with the wrong arguments, 2 would block an edit
	}
}
