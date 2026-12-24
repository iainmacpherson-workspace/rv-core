# rv

rv is a code review tool for the edits of a coding agent. It works with Claude Code.

The agent edits your files and does not ask first. When the agent stops, your editor shows the edits as a review.

## Install

1. Install the program with Go. The folder that Go uses for programs, usually `~/go/bin`, must be in your `PATH`.

   ```sh
   go install github.com/iainmacpherson-workspace/rv-core/cmd/rv@latest
   ```

2. Add the settings in [hook/claude/settings.json](hook/claude/settings.json) to `~/.claude/settings.json`.
3. On Windows, change the permission rule to `Read(~/AppData/Local/rv/**)`. This rule lets the agent read your feedback.
4. Run `rv check` in the folder of your project. It shows the settings that are missing.
5. Install an rv plugin for your editor.

## The review

Decide on each change:

- If the change is correct, accept it.
- If you do not want the change, revert it. The old text comes back. You can give the agent a reason.
- If you want a different text, edit the agent's lines and save the file. Your version is then the correct one.

**CAUTION:** If the agent created the file, a revert deletes it.

You can also write a comment on lines in all files of the project.

The agent gets your feedback when you submit, or with your next prompt. A submit starts the agent only if there is a comment or a reverted change. Changes without a decision stay in the review.

While the agent works, you cannot change the review.

The review contains only the edits that the agent makes with its edit tools. If the agent changes a file with a command, for example `rm`, the review does not show it.

## Development

To write a plugin for an editor, read [serve/protocol.go](serve/protocol.go).

To add an agent, translate its hooks into the events in [hook/hook.go](hook/hook.go).

Run the tests with `go test ./...`.
