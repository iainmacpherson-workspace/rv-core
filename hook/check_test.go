package hook_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rv/hook"
)

const complete = `{
  "permissions": {"allow": ["Read(~/.local/state/rv/**)"]},
  "hooks": {
    "PreToolUse": [{"matcher": "Edit|Write", "hooks": [{"type": "command", "command": "rv", "args": ["hook"]}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "/usr/bin/rv hook", "asyncRewake": true}]}],
    "SessionStart": [{"hooks": [{"type": "command", "command": "rv hook"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "rv hook"}]}],
    "Interrupt": [{"hooks": [{"type": "command", "command": "rv hook"}]}],
    "StopFailure": [{"hooks": [{"type": "command", "command": "rv hook"}]}],
    "SessionEnd": [{"hooks": [{"type": "command", "command": "rv hook"}]}]
  }
}`

func TestCheck(t *testing.T) {
	tests := []struct {
		name, settings string
		want           []string // a part of each problem
	}{
		{"complete", complete, nil},
		{"empty", `{}`, []string{"PreToolUse, Stop", "permission"}},
		{"no wake", strings.Replace(complete, `, "asyncRewake": true`, "", 1), []string{"asyncRewake"}},
		{"another program", strings.Replace(complete, `"rv", "args"`, `"other", "args"`, 1), []string{"missing: PreToolUse."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, project := t.TempDir(), t.TempDir() // the project has no settings
			t.Setenv("CLAUDE_CONFIG_DIR", user)
			if err := os.WriteFile(filepath.Join(user, "settings.json"), []byte(tt.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := hook.Check(project)
			if err != nil || len(got) != len(tt.want) {
				t.Fatalf("got %q (%v), want %q", got, err, tt.want)
			}
			for i, want := range tt.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("got %q, want %q", got[i], want)
				}
			}
		})
	}
}
