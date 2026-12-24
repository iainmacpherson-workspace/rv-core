package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	before = "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
	after  = "ONE\ntwo\nTHREE\nfour\nFIVE\nsix\nSEVEN\n"
)

// reviewing returns a project in which Claude has made four changes to a.txt.
func reviewing(t *testing.T) (*project, *editor, *claude, *hookRun) {
	t.Helper()
	p := newProject(t, map[string]string{"a.txt": before})
	e, c := p.open(), p.claude()
	c.start("SessionStart", nil).wait(0)
	c.prompt()
	c.edits("a.txt", after)
	return p, e, c, c.finishes(e)
}

// A review from the first prompt until no changes are left.
func TestReview(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	e, c := p.open(), p.claude()

	if text := c.start("SessionStart", nil).wait(0); text == "" {
		t.Error("Claude is not told about the review")
	}
	if text := c.prompt(); text != "" {
		t.Errorf("the first prompt has the text %q", text)
	}
	c.edits("a.txt", "ONE\ntwo\nthree\nfour\nfive\nsix\nseven\n")
	c.edits("a.txt", after)
	hook := c.finishes(e)
	e.wantFiles("a.txt")
	e.wantView("a.txt", "-one\n+ONE\n two\n-three\n+THREE\n four\n-five\n+FIVE\n six\n-seven\n+SEVEN\n")

	e.accepts("a.txt", "ONE")
	e.reverts("a.txt", "THREE", "no capitals")
	e.saves("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nSEVEN\n")
	e.comments("a.txt", 6, "Why not this one?")
	e.wantView("a.txt", " ONE\n two\n three\n four\n Five\n six\n# Why not this one?\n-seven\n+SEVEN\n")

	e.submits(true)
	c.wantFeedback(hook.wait(2),
		"a.txt:1 accepted",
		"a.txt:3 reverted no capitals",
		"a.txt:5 edited",
		"a.txt:6 comment Why not this one?",
		"a.txt:7 open",
	)

	// Claude Code sends this event for the wake too. Claude has everything.
	if text := c.prompt(); text != "" {
		t.Errorf("Claude gets the feedback twice: %q", text)
	}
	c.edits("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nseven!\n")
	c.finishes(e)
	e.wantView("a.txt", " ONE\n two\n three\n four\n Five\n six\n-seven\n+seven!\n")
	e.accepts("a.txt", "seven!")
	e.wantFiles()
	p.wantFile("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nseven!\n")
}

// Accepted changes are no reason to wake Claude, but a later submit must still
// be able to do it.
func TestSubmitWakesClaudeOnlyIfThereIsWork(t *testing.T) {
	_, e, c, hook := reviewing(t)
	e.accepts("a.txt", "ONE")
	e.submits(false)
	e.reverts("a.txt", "THREE", "")
	e.submits(true)
	c.wantFeedback(hook.wait(2), "a.txt:1 accepted", "a.txt:3 reverted", "a.txt:5 open", "a.txt:7 open")
}

// A prompt sends the same feedback as a submit. Then the review is empty.
func TestPromptSendsTheFeedback(t *testing.T) {
	_, e, c, hook := reviewing(t)
	e.reverts("a.txt", "ONE", "")
	for _, text := range []string{"THREE", "FIVE", "SEVEN"} {
		e.accepts("a.txt", text)
	}
	e.comments("a.txt", 2, "Rename this.")
	e.wantFiles("a.txt") // it has no changes, but a comment
	text := c.prompt()
	hook.wantQuiet()
	c.wantFeedback(text, "a.txt:1 reverted", "a.txt:2 comment Rename this.", "a.txt:3 accepted", "a.txt:5 accepted", "a.txt:7 accepted")
	e.sync()
	e.wantFiles()
	e.wantView("a.txt", " one\n two\n THREE\n four\n FIVE\n six\n SEVEN\n")
}

// A comment stays if the user deletes its lines, and can then still be deleted.
func TestCommentOnDeletedLines(t *testing.T) {
	_, e, _, _ := reviewing(t)
	e.comments("a.txt", 2, "Rename this.")
	e.saves("a.txt", strings.Replace(after, "two\n", "", 1))
	left := e.files["a.txt"].Comments
	if len(left) != 1 {
		t.Fatalf("got the comments %v, want one", left)
	}
	e.must("rv/comment", fields{"uri": e.uri("a.txt"), "range": left[0].Range, "text": ""})
	if left := e.files["a.txt"].Comments; len(left) != 0 {
		t.Errorf("the comments %v are not deleted", left)
	}
}

// The user can comment on every file of the project, also without open changes.
func TestCommentOutsideTheChanges(t *testing.T) {
	p, e, c, hook := reviewing(t)
	for _, text := range []string{"ONE", "THREE", "FIVE", "SEVEN"} {
		e.accepts("a.txt", text)
	}
	p.write("other.txt", "x\ny\n")
	e.comments("a.txt", 1, "Why?")
	e.comments("other.txt", 2, "This too.")
	e.wantView("other.txt", " x\n y\n# This too.\n")
	e.submits(true)
	c.wantFeedback(hook.wait(2),
		"a.txt:1 comment Why?", "a.txt:1 accepted", "a.txt:3 accepted", "a.txt:5 accepted", "a.txt:7 accepted",
		"other.txt:2 comment This too.",
	)
	c.finishes(e)
	e.wantFiles()
}

// Only the hook of the last turn waits.
func TestNextTurnEndsTheOldHook(t *testing.T) {
	_, e, c, first := reviewing(t)
	c.edits("a.txt", after+"eight\n")
	second := c.finishes(e)
	first.wantQuiet()
	e.comments("a.txt", 1, "Why?")
	e.submits(true)
	second.wait(2)
}

func TestReviewIsReadOnlyWhileClaudeWorks(t *testing.T) {
	_, e, c, _ := reviewing(t)
	id := e.change("a.txt", "ONE")
	c.prompt()
	e.sync()
	if !e.status.Working {
		t.Error("the editor does not know that Claude works")
	}
	if _, err := e.request("rv/accept", fields{"id": id}); err == nil {
		t.Error("the user can accept a change while Claude works")
	}
	c.finishes(e)
	e.accepts("a.txt", "ONE")

	// An edit without a prompt also means that Claude works.
	c.edits("a.txt", after)
	if e.sync(); !e.status.Working {
		t.Error("the review is open while Claude edits")
	}
}

func TestWhenTheReviewOpens(t *testing.T) {
	task := func(kind string) fields {
		return fields{"background_tasks": []fields{{"id": "1", "type": kind, "status": "running"}}}
	}
	tests := []struct {
		name, event string
		extra       fields
		open        bool
	}{
		{"interrupt", "Interrupt", nil, true},
		{"API error", "StopFailure", nil, true},
		{"end of the session", "SessionEnd", nil, true},
		{"finished with a server in the background", "Stop", task("shell"), true},
		{"finished with a subagent in the background", "Stop", task("subagent"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newProject(t, map[string]string{"a.txt": before})
			e, c := p.open(), p.claude()
			c.prompt()
			c.edits("a.txt", after)
			hook := c.start(tt.event, tt.extra)
			if !tt.open {
				hook.wantQuiet()
				if e.sync(); !e.status.Working {
					t.Error("the review is open while a subagent works")
				}
				return
			}
			e.waitUntilOpen()
			e.accepts("a.txt", "ONE")
		})
	}
}

func TestNewFile(t *testing.T) {
	p := newProject(t, map[string]string{"old.txt": ""})
	e, c := p.open(), p.claude()
	c.edits("old.txt", "x\n")
	c.edits("keep.txt", "a\n")
	c.edits("drop.txt", "b\n")
	c.edits("empty.txt", "")
	c.edits("shared.txt", "c\n")
	c.finishes(e)
	e.wantFiles("drop.txt", "empty.txt", "keep.txt", "old.txt", "shared.txt")
	if e.files["old.txt"].Created || !e.files["empty.txt"].Created {
		t.Error("rv does not tell new files from old ones")
	}
	e.reverts("old.txt", "x", "")
	e.accepts("keep.txt", "a")
	e.reverts("drop.txt", "b", "not needed")
	e.reverts("empty.txt", "", "")
	e.saves("shared.txt", "mine\nc\n")
	e.reverts("shared.txt", "c", "")
	e.wantFiles()
	p.wantFile("old.txt", "")
	p.wantFile("keep.txt", "a\n")
	p.wantFile("shared.txt", "mine\n") // only Claude's lines are gone
	for _, name := range []string{"drop.txt", "empty.txt"} {
		if _, err := os.Stat(p.path(name)); !os.IsNotExist(err) {
			t.Errorf("%s still exists after the revert (%v)", name, err)
		}
	}
	c.wantFeedback(c.prompt(), "drop.txt:0 reverted not needed", "empty.txt:0 reverted", "keep.txt:1 accepted", "old.txt:0 reverted", "shared.txt:1 reverted")
}

// The review survives if the editor closes and opens again.
func TestEditorRestarts(t *testing.T) {
	t.Run("during a review", func(t *testing.T) {
		p, e, c, _ := reviewing(t)
		e.reverts("a.txt", "SEVEN", "why?")
		e.comments("a.txt", 2, "Rename this.")
		e.quits()
		p.write("a.txt", "ONE\nmine\ntwo\nTHREE\nfour\nFIVE\nsix\nseven\n")

		e = p.open()
		e.wantView("a.txt", "-one\n+ONE\n mine\n two\n# Rename this.\n-three\n+THREE\n four\n-five\n+FIVE\n six\n seven\n")
		c.wantFeedback(c.prompt(), "a.txt:1 open", "a.txt:3 comment Rename this.", "a.txt:4 open", "a.txt:6 open", "a.txt:8 reverted why?")

		c.edits("a.txt", "ONE\nmine\ntwo\nTHREE\nfour\nFIVE\nsix\nseven\neight\n")
		c.finishes(e)
		e.accepts("a.txt", "eight")
		e.wantView("a.txt", "-one\n+ONE\n mine\n two\n-three\n+THREE\n four\n-five\n+FIVE\n six\n seven\n eight\n")
	})
	t.Run("while Claude works", func(t *testing.T) {
		p := newProject(t, map[string]string{"a.txt": before})
		e, c := p.open(), p.claude()
		c.prompt()
		c.edits("a.txt", before) // the hook ran, but the new text comes later
		e.quits()
		p.write("a.txt", strings.Replace(before, "two", "TWO", 1))

		e = p.open()
		e.wantView("a.txt", " one\n-two\n+TWO\n three\n four\n five\n six\n seven\n")
	})
}

func TestEditorEndsWhileAHookWaits(t *testing.T) {
	t.Run("normally", func(t *testing.T) {
		_, e, c, hook := reviewing(t)
		e.quits()
		hook.wantQuiet()
		c.edits("a.txt", before)
	})
	t.Run("without a goodbye", func(t *testing.T) {
		p, e, c, hook := reviewing(t)
		e.cmd.Process.Kill()
		e.cmd.Wait()
		hook.wait(1)
		if hook.stderr.Len() == 0 {
			t.Error("the user is not told that the connection broke")
		}
		c.edits("a.txt", before)
		p.open()
	})
}

func TestWithoutAnEditor(t *testing.T) {
	c := newProject(t, map[string]string{"a.txt": before}).claude()
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "Stop", "Interrupt", "SessionEnd"} {
		c.start(event, nil).wantQuiet()
	}
	c.edits("a.txt", after)
}

// If the editor opens after the session started, Claude is told with the next
// prompt, and only once.
func TestEditorOpensDuringASession(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	c := p.claude()
	c.start("SessionStart", nil).wantQuiet()
	e := p.open()
	if text := c.prompt(); text == "" {
		t.Error("Claude is not told about the review")
	}
	c.finishes(e)
	if text := c.prompt(); text != "" {
		t.Errorf("Claude is told twice: %q", text)
	}
}

func TestClaudeCodeStartedInASubfolder(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	c := p.claude()
	c.dir = filepath.Join(p.root, "sub", "folder")
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := p.open()
	c.edits("sub/b.txt", "new\n")
	c.finishes(e)
	e.wantFiles("sub/b.txt")
}

func TestSecondEditor(t *testing.T) {
	p, first, _, _ := reviewing(t)
	if _, err := p.tryOpen(); err == nil {
		t.Error("two editors have the review")
	}
	first.accepts("a.txt", "ONE")
	first.submits(false)
}

func TestFilesWithoutAReview(t *testing.T) {
	p := newProject(t, map[string]string{"latin1.txt": "caf\xe9\n"})
	e, c := p.open(), p.claude()
	memory := filepath.Join(t.TempDir(), "memory.md") // not in the project
	c.start("PreToolUse", fields{"tool_input": fields{"file_path": memory}}).wantQuiet()
	c.edits("latin1.txt", "th\xe9\n")
	c.finishes(e)
	e.wantFiles()
	if got := e.status.NotReviewable; len(got) != 1 || e.name(got[0].URI) != "latin1.txt" || got[0].Reason == "" {
		t.Errorf("the files that cannot be reviewed are %v, want latin1.txt", got)
	}
	c.prompt()
	if e.sync(); len(e.status.NotReviewable) != 0 {
		t.Error("the file is still reported in the next turn")
	}
}

// Every program on the computer can connect to the port, so rv only accepts
// events with the token from the port file.
func TestWrongToken(t *testing.T) {
	p := newProject(t, nil)
	p.open()
	files, _ := filepath.Glob(filepath.Join(p.state, "rv", "*", "port.json"))
	if len(files) != 1 {
		t.Fatalf("got the port files %q, want one", files)
	}
	var port map[string]any
	data, _ := os.ReadFile(files[0])
	json.Unmarshal(data, &port)
	port["Token"] = "wrong"
	data, _ = json.Marshal(port)
	os.WriteFile(files[0], data, 0o600)
	if text := p.claude().start("SessionStart", nil).wait(1); text != "" {
		t.Errorf("rv answered %q", text)
	}
}
