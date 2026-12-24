package claude_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iainmacpherson-workspace/rv-core/hook/claude"
)

// TestCheck checks the problems that rv finds in the settings.
func TestCheck(t *testing.T) {
	data, err := os.ReadFile("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	complete := string(data)
	tests := []struct {
		name, settings string
		want           []string // a part of each problem
	}{
		{"complete", complete, nil},
		{"a path and no args", strings.Replace(complete, `"rv", "args": ["hook", "claude"]`, `"/usr/bin/rv hook claude"`, 1), nil},
		{"empty", `{}`, []string{"PreToolUse, SessionEnd", "permission"}},
		{"no wake", strings.Replace(complete, `"asyncRewake": true`, `"asyncRewake": false`, 1), []string{"asyncRewake"}},
		{"another program", strings.Replace(complete, `"rv", "args"`, `"other", "args"`, 1), []string{"missing: PreToolUse."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, project := t.TempDir(), t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", user)
			if err := os.WriteFile(filepath.Join(user, "settings.json"), []byte(tt.settings), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := claude.Check(project)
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
