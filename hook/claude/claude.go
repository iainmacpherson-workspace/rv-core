// Package claude connects Claude Code to rv.
package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/iainmacpherson-workspace/rv-core/hook"
)

// wake is the exit code of a Stop hook that starts a new turn.
const wake = 2

type input struct {
	Event     string `json:"hook_event_name"`
	SessionID string `json:"session_id"`
	ToolInput struct {
		FilePath string `json:"file_path"`
	} `json:"tool_input"`
	BackgroundTasks []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
	} `json:"background_tasks"`
}

var events = map[string]string{
	"SessionStart":     hook.SessionStarted,
	"SessionEnd":       hook.SessionEnded,
	"UserPromptSubmit": hook.TurnStarted,
	"Stop":             hook.TurnFinished,
	"StopFailure":      hook.TurnInterrupted,
	"Interrupt":        hook.TurnInterrupted,
	"PreToolUse":       hook.BeforeEdit,
}

// Run handles one hook of Claude Code and returns the exit code.
func Run(stdin io.Reader, stdout, stderr io.Writer) int {
	code, err := run(stdin, stdout)
	if err != nil {
		fmt.Fprintln(stderr, "rv:", err)
		return 1
	}
	return code
}

// run sends the event of the hook to rv and prints the answer.
func run(stdin io.Reader, stdout io.Writer) (int, error) {
	var in input
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return 0, fmt.Errorf("read event: %w", err)
	}
	name := events[in.Event]
	if name == "" || name == hook.TurnFinished && in.working() {
		return 0, nil
	}
	text, err := hook.Send(os.Getenv("CLAUDE_PROJECT_DIR"), hook.Event{
		Name:    name,
		Session: in.SessionID,
		File:    in.ToolInput.FilePath,
	})
	if err != nil || text == "" {
		return 0, err
	}
	fmt.Fprintln(stdout, text)
	if name == hook.TurnFinished {
		return wake, nil
	}
	return 0, nil
}

// working reports whether a background task that can edit files still runs.
func (in *input) working() bool {
	for _, t := range in.BackgroundTasks {
		if t.Status == "running" && slices.Contains([]string{"subagent", "workflow", "teammate"}, t.Type) {
			return true
		}
	}
	return false
}
