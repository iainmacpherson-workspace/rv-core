package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// events are the hooks that rv needs.
var events = []string{
	"PreToolUse", "Stop", "SessionStart", "UserPromptSubmit", "Interrupt", "StopFailure", "SessionEnd",
}

var rvHook = regexp.MustCompile(`rv(\.exe)?"? hook$`)

// settings is the part of the settings of Claude Code that rv needs.
type settings struct {
	Permissions struct {
		Allow []string `json:"allow"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Hooks []struct {
			Command     string   `json:"command"`
			Args        []string `json:"args"`
			AsyncRewake bool     `json:"asyncRewake"`
		} `json:"hooks"`
	} `json:"hooks"`
}

// Check returns what is missing in the settings of Claude Code for a project.
func Check(project string) ([]string, error) {
	user := os.Getenv("CLAUDE_CONFIG_DIR")
	if user == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		user = filepath.Join(home, ".claude")
	}
	missing := slices.Clone(events)
	wakes, allowed := false, false
	for _, file := range []string{
		filepath.Join(user, "settings.json"),
		filepath.Join(project, ".claude", "settings.json"),
		filepath.Join(project, ".claude", "settings.local.json"),
	} {
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var s settings
		if err == nil {
			err = json.Unmarshal(data, &s)
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		for event, matchers := range s.Hooks {
			for _, m := range matchers {
				for _, h := range m.Hooks {
					if rvHook.MatchString(strings.Join(append([]string{h.Command}, h.Args...), " ")) {
						missing = slices.DeleteFunc(missing, func(e string) bool { return e == event })
						wakes = wakes || event == "Stop" && h.AsyncRewake
					}
				}
			}
		}
		for _, rule := range s.Permissions.Allow {
			allowed = allowed || strings.HasPrefix(rule, "Read(") && strings.Contains(rule, "/rv/")
		}
	}

	var problems []string
	if len(missing) > 0 {
		problems = append(problems, "These hooks are missing: "+strings.Join(missing, ", ")+".")
	}
	if !wakes && !slices.Contains(missing, "Stop") {
		problems = append(problems, `The Stop hook needs "asyncRewake": true. Without it, you cannot use Claude Code while you review.`)
	}
	if !allowed {
		problems = append(problems, "There is no permission rule for the feedback, so Claude Code asks each time.")
	}
	return problems, nil
}
