# rv

rv is a code review tool for the edits of Claude Code.

Claude edits your files and does not ask first. When Claude stops, your editor shows the edits as a review. You accept, revert or edit each change, and you write comments. Claude gets all your feedback at the same time.

You also need a plugin for your editor. At this time, there is one for Neovim: rv-plugin.nvim.

## Install

You need Go 1.27.5 or later.

1. Build the program into a folder that is in your `PATH`:

   ```sh
   go build -o ~/.local/bin/rv ./cmd/rv
   ```

2. Add these settings to `~/.claude/settings.json`:

   ```json
   {
     "permissions": { "allow": ["Read(~/.local/state/rv/**)"] },
     "hooks": {
       "PreToolUse": [
         { "matcher": "Edit|Write",
           "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }
       ],
       "Stop": [
         { "hooks": [{ "type": "command", "command": "rv", "args": ["hook"],
                       "asyncRewake": true, "timeout": 86400 }] }
       ],
       "SessionStart": [{ "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }],
       "UserPromptSubmit": [{ "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }],
       "Interrupt": [{ "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }],
       "StopFailure": [{ "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }],
       "SessionEnd": [{ "hooks": [{ "type": "command", "command": "rv", "args": ["hook"] }] }]
     }
   }
   ```

   The permission rule lets Claude read your feedback. On Windows, use `Read(~/AppData/Local/rv/**)`. We did not test rv on Windows.

3. Run `rv check` in the folder of your project. It shows the settings that are missing.

## Limits

- The review contains only the edits that Claude makes with its tools Edit and Write. It does not contain changes from commands, for example `rm`.
- Only one editor at a time can have the review of a project.

## Development

The editor starts `rv serve`, which holds the review. Claude Code starts `rv hook` for each event, and `rv hook` sends the event to `rv serve`.

To write a plugin for a different editor, read [serve/protocol.go](serve/protocol.go). The rules of the review stay in rv. The plugin only shows the review and sends the decisions of the user.

Run the tests with `go test ./...`.
