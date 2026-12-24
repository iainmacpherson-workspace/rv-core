// rv is a code review tool for the edits of Claude Code.
package main

import (
	"fmt"
	"os"
	"strings"

	"rv/hook"
	"rv/serve"
)

const usage = `usage:
  rv serve   started by the editor as a language server
  rv hook    started by Claude Code for each hook event
  rv check   shows what is missing in the settings of Claude Code for this folder`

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
		os.Exit(1) // 2 would block an edit if a hook has the wrong arguments
	}
}
