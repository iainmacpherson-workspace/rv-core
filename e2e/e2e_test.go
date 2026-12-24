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

// reviewing returns a project in which the agent changed a.txt.
func reviewing(t *testing.T) (*project, *editor, *agent, *hookRun) {
	t.Helper()
	p := newProject(t, map[string]string{"a.txt": before})
	e, a := p.open(), p.agent()
	a.start("SessionStart", nil).wait(0)
	a.prompt()
	a.edits("a.txt", after)
	return p, e, a, a.finishes(e)
}

// TestReview plays a review from the first prompt until no changes are left.
func TestReview(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	e, a := p.open(), p.agent()

	if text := a.start("SessionStart", nil).wait(0); text == "" {
		t.Error("the agent does not know about the review")
	}
	if text := a.prompt(); text != "" {
		t.Errorf("the first prompt has the text %q", text)
	}
	a.edits("a.txt", "ONE\ntwo\nthree\nfour\nfive\nsix\nseven\n")
	a.edits("a.txt", after)
	hook := a.finishes(e)
	e.wantFiles("a.txt")
	e.wantView("a.txt", "-one\n+ONE\n two\n-three\n+THREE\n four\n-five\n+FIVE\n six\n-seven\n+SEVEN\n")

	e.accepts("a.txt", "ONE")
	e.reverts("a.txt", "THREE", "no capitals")
	e.saves("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nSEVEN\n")
	e.comments("a.txt", 6, "Why not this one?")
	e.wantView("a.txt", " ONE\n two\n three\n four\n Five\n six\n# Why not this one?\n-seven\n+SEVEN\n")

	e.submits(true)
	a.wantFeedback(hook.wait(2),
		"a.txt:1 accepted",
		"a.txt:3 reverted no capitals",
		"a.txt:5 edited",
		"a.txt:6 comment Why not this one?",
		"a.txt:7 open",
	)

	// The agent also sends this event when it wakes. It already has everything.
	if text := a.prompt(); text != "" {
		t.Errorf("the agent gets the feedback twice: %q", text)
	}
	a.edits("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nseven!\n")
	a.finishes(e)
	e.wantView("a.txt", " ONE\n two\n three\n four\n Five\n six\n-seven\n+seven!\n")
	e.accepts("a.txt", "seven!")
	e.wantFiles()
	p.wantFile("a.txt", "ONE\ntwo\nthree\nfour\nFive\nsix\nseven!\n")
}

// TestSubmitWakesAgentOnlyIfThereIsWork checks a submit with only accepted
// changes, and a later submit.
func TestSubmitWakesAgentOnlyIfThereIsWork(t *testing.T) {
	_, e, a, hook := reviewing(t)
	e.accepts("a.txt", "ONE")
	e.submits(false)
	e.reverts("a.txt", "THREE", "")
	e.submits(true)
	a.wantFeedback(hook.wait(2), "a.txt:1 accepted", "a.txt:3 reverted", "a.txt:5 open", "a.txt:7 open")
}

// TestPromptSendsTheFeedback checks that a prompt sends the same feedback as a
// submit.
func TestPromptSendsTheFeedback(t *testing.T) {
	_, e, a, hook := reviewing(t)
	e.reverts("a.txt", "ONE", "")
	for _, text := range []string{"THREE", "FIVE", "SEVEN"} {
		e.accepts("a.txt", text)
	}
	e.comments("a.txt", 2, "Rename this.")
	e.wantFiles("a.txt") // it has no changes, but a comment
	text := a.prompt()
	hook.wantQuiet()
	a.wantFeedback(text, "a.txt:1 reverted", "a.txt:2 comment Rename this.", "a.txt:3 accepted", "a.txt:5 accepted", "a.txt:7 accepted")
	e.sync()
	e.wantFiles()
	e.wantView("a.txt", " one\n two\n THREE\n four\n FIVE\n six\n SEVEN\n")
}

// TestCommentOnDeletedLines checks that a comment stays if the user deletes its
// lines.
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
		t.Errorf("the comments %v are still there", left)
	}
}

// TestCommentOutsideTheChanges checks comments on lines and files without open
// changes.
func TestCommentOutsideTheChanges(t *testing.T) {
	p, e, a, hook := reviewing(t)
	for _, text := range []string{"ONE", "THREE", "FIVE", "SEVEN"} {
		e.accepts("a.txt", text)
	}
	p.write("other.txt", "x\ny\n")
	e.comments("a.txt", 1, "Why?")
	e.comments("other.txt", 2, "This too.")
	e.wantView("other.txt", " x\n y\n# This too.\n")
	e.submits(true)
	a.wantFeedback(hook.wait(2),
		"a.txt:1 comment Why?", "a.txt:1 accepted", "a.txt:3 accepted", "a.txt:5 accepted", "a.txt:7 accepted",
		"other.txt:2 comment This too.",
	)
	a.finishes(e)
	e.wantFiles()
}

// TestNextTurnEndsTheOldHook checks that only the hook of the last turn waits.
func TestNextTurnEndsTheOldHook(t *testing.T) {
	_, e, a, first := reviewing(t)
	a.edits("a.txt", after+"eight\n")
	second := a.finishes(e)
	first.wantQuiet()
	e.comments("a.txt", 1, "Why?")
	e.submits(true)
	second.wait(2)
}

// TestReviewIsReadOnlyWhileAgentWorks checks that the user cannot decide
// before the agent stops.
func TestReviewIsReadOnlyWhileAgentWorks(t *testing.T) {
	_, e, a, _ := reviewing(t)
	id := e.change("a.txt", "ONE")
	a.prompt()
	e.sync()
	if !e.status.Working {
		t.Error("the editor does not know that the agent works")
	}
	if _, err := e.request("rv/accept", fields{"id": id}); err == nil {
		t.Error("the user can accept a change while the agent works")
	}
	a.finishes(e)
	e.accepts("a.txt", "ONE")

	// An edit without a prompt also means that the agent works.
	a.edits("a.txt", after)
	if e.sync(); !e.status.Working {
		t.Error("the review is open while the agent edits")
	}
}

// TestWhenTheReviewOpens checks the events that end the work of the agent.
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
			e, a := p.open(), p.agent()
			a.prompt()
			a.edits("a.txt", after)
			hook := a.start(tt.event, tt.extra)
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

// TestNewFile checks the review of files that the agent created.
func TestNewFile(t *testing.T) {
	p := newProject(t, map[string]string{"old.txt": ""})
	e, a := p.open(), p.agent()
	a.edits("old.txt", "x\n")
	a.edits("keep.txt", "a\n")
	a.edits("drop.txt", "b\n")
	a.edits("empty.txt", "")
	a.edits("shared.txt", "c\n")
	a.finishes(e)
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
	p.wantFile("shared.txt", "mine\n") // only the agent's lines are gone
	for _, name := range []string{"drop.txt", "empty.txt"} {
		if _, err := os.Stat(p.path(name)); !os.IsNotExist(err) {
			t.Errorf("%s still exists after the revert (%v)", name, err)
		}
	}
	a.wantFeedback(a.prompt(), "drop.txt:0 reverted not needed", "empty.txt:0 reverted", "keep.txt:1 accepted", "old.txt:0 reverted", "shared.txt:1 reverted")
}

// TestEditorRestarts checks that the review survives if the editor closes and
// opens again.
func TestEditorRestarts(t *testing.T) {
	t.Run("during a review", func(t *testing.T) {
		p, e, a, _ := reviewing(t)
		e.reverts("a.txt", "SEVEN", "why?")
		e.comments("a.txt", 2, "Rename this.")
		e.quits()
		p.write("a.txt", "ONE\nmine\ntwo\nTHREE\nfour\nFIVE\nsix\nseven\n")

		e = p.open()
		e.wantView("a.txt", "-one\n+ONE\n mine\n two\n# Rename this.\n-three\n+THREE\n four\n-five\n+FIVE\n six\n seven\n")
		a.wantFeedback(a.prompt(), "a.txt:1 open", "a.txt:3 comment Rename this.", "a.txt:4 open", "a.txt:6 open", "a.txt:8 reverted why?")

		a.edits("a.txt", "ONE\nmine\ntwo\nTHREE\nfour\nFIVE\nsix\nseven\neight\n")
		a.finishes(e)
		e.accepts("a.txt", "eight")
		e.wantView("a.txt", "-one\n+ONE\n mine\n two\n-three\n+THREE\n four\n-five\n+FIVE\n six\n seven\n eight\n")
	})
	t.Run("while the agent works", func(t *testing.T) {
		p := newProject(t, map[string]string{"a.txt": before})
		e, a := p.open(), p.agent()
		a.prompt()
		a.edits("a.txt", before) // the hook ran, but the new text comes later
		e.quits()
		p.write("a.txt", strings.Replace(before, "two", "TWO", 1))

		e = p.open()
		e.wantView("a.txt", " one\n-two\n+TWO\n three\n four\n five\n six\n seven\n")
	})
}

// TestEditorEndsWhileAHookWaits checks that the hook ends with the editor.
func TestEditorEndsWhileAHookWaits(t *testing.T) {
	t.Run("normally", func(t *testing.T) {
		_, e, a, hook := reviewing(t)
		e.quits()
		hook.wantQuiet()
		a.edits("a.txt", before)
	})
	t.Run("without a goodbye", func(t *testing.T) {
		p, e, a, hook := reviewing(t)
		e.cmd.Process.Kill()
		e.cmd.Wait()
		hook.wait(1)
		if hook.stderr.Len() == 0 {
			t.Error("the user does not see that the connection broke")
		}
		a.edits("a.txt", before)
		p.open()
	})
}

// TestWithoutAnEditor checks that the hooks do nothing without an editor.
func TestWithoutAnEditor(t *testing.T) {
	a := newProject(t, map[string]string{"a.txt": before}).agent()
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "Stop", "Interrupt", "SessionEnd"} {
		a.start(event, nil).wantQuiet()
	}
	a.edits("a.txt", after)
}

// TestEditorOpensDuringASession checks that rv explains the review to the agent
// with the next prompt, and only once.
func TestEditorOpensDuringASession(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	a := p.agent()
	a.start("SessionStart", nil).wantQuiet()
	e := p.open()
	if text := a.prompt(); text == "" {
		t.Error("the agent does not know about the review")
	}
	a.finishes(e)
	if text := a.prompt(); text != "" {
		t.Errorf("rv explains the review twice: %q", text)
	}
}

// TestAgentStartedInASubfolder checks that the hook finds the server of
// the project.
func TestAgentStartedInASubfolder(t *testing.T) {
	p := newProject(t, map[string]string{"a.txt": before})
	a := p.agent()
	a.dir = filepath.Join(p.root, "sub", "folder")
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e := p.open()
	a.edits("sub/b.txt", "new\n")
	a.finishes(e)
	e.wantFiles("sub/b.txt")
}

// TestSecondEditor checks that only one editor has the review.
func TestSecondEditor(t *testing.T) {
	p, first, _, _ := reviewing(t)
	if _, err := p.tryOpen(); err == nil {
		t.Error("two editors have the review")
	}
	first.accepts("a.txt", "ONE")
	first.submits(false)
}

// TestFilesWithoutAReview checks files that rv cannot review, and files outside
// the project.
func TestFilesWithoutAReview(t *testing.T) {
	p := newProject(t, map[string]string{"latin1.txt": "caf\xe9\n"})
	e, a := p.open(), p.agent()
	memory := filepath.Join(t.TempDir(), "memory.md") // not in the project
	a.start("PreToolUse", fields{"tool_input": fields{"file_path": memory}}).wantQuiet()
	a.edits("latin1.txt", "th\xe9\n")
	a.finishes(e)
	e.wantFiles()
	if got := e.status.NotReviewable; len(got) != 1 || e.name(got[0].URI) != "latin1.txt" || got[0].Reason == "" {
		t.Errorf("the files that rv cannot review are %v, want latin1.txt", got)
	}
	a.prompt()
	if e.sync(); len(e.status.NotReviewable) != 0 {
		t.Error("rv still reports the file in the next turn")
	}
}

// TestWrongToken checks that rv only accepts events with the token from the
// port file, because every program on the computer can connect to the port.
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
	if text := p.agent().start("SessionStart", nil).wait(1); text != "" {
		t.Errorf("rv answered %q", text)
	}
}

// TestWrongCommand checks the exit code of a hook with the wrong arguments. With
// 2, Claude Code would block each edit.
func TestWrongCommand(t *testing.T) {
	c := newProject(t, nil).command("hook")
	c.Run()
	if got := c.ProcessState.ExitCode(); got != 1 {
		t.Errorf("the exit code is %d, want 1", got)
	}
}
