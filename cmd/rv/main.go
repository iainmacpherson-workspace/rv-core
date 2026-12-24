package main

import (
	"fmt"
	"os"
	"strings"

	"rv/hook"
	"rv/serve"
)

const usage = `usage:
  rv serve   holds the review. The editor starts it as a language server.
  rv hook    sends a hook event to the server. The agent starts it.
  rv check   shows the settings of the agent that are missing for this folder.`

// main runs the command in the first argument.
func main() {
	command := ""
	if len(os.Args) == 2 {
		command = os.Args[1]
	}
	switch command {
	case "serve":
		if err := serve.Run(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "rv:", err)
			os.Exit(1)
		}
	case "hook":
		os.Exit(hook.Run(os.Stdin, os.Stdout, os.Stderr))
	case "check":
		problems, err := hook.Check(".")
		if err != nil {
			problems = []string{err.Error()}
		}
		if len(problems) > 0 {
			fmt.Println(strings.Join(problems, "\n"))
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(1) // if a hook has the wrong arguments, 2 would block an edit
	}
}
