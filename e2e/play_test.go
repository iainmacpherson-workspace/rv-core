// These tests check the rv program from the outside. They start rv as a program
// and use real files. They play the two programs around it: the editor, which
// talks to "rv serve", and the agent, which starts "rv hook claude".
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/textproto"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const patience = 10 * time.Second // the longest time that a program can run

var rv string // the path of the program

// TestMain builds rv and runs the tests with it.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "rv")
	if err != nil {
		panic(err)
	}
	rv = filepath.Join(dir, "rv.exe") // Windows needs the ending
	code := 1
	if out, err := exec.Command("go", "build", "-o", rv, "github.com/iainmacpherson-workspace/rv-core/cmd/rv").CombinedOutput(); err != nil {
		fmt.Printf("build rv: %v\n%s", err, out)
	} else {
		code = m.Run()
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

type project struct {
	t     *testing.T
	root  string
	state string
}

// newProject returns a project with these files.
func newProject(t *testing.T, files map[string]string) *project {
	t.Parallel()
	p := &project{t, t.TempDir(), t.TempDir()}
	for name, text := range files {
		p.write(name, text)
	}
	return p
}

// path returns the absolute path of a file in the project.
func (p *project) path(name string) string { return filepath.Join(p.root, name) }

// write writes a file of the project.
func (p *project) write(name, text string) {
	p.t.Helper()
	if err := os.WriteFile(p.path(name), []byte(text), 0o644); err != nil {
		p.t.Fatal(err)
	}
}

// wantFile checks the content of a file.
func (p *project) wantFile(name, want string) {
	p.t.Helper()
	if got, err := os.ReadFile(p.path(name)); err != nil || string(got) != want {
		p.t.Errorf("%s is %q (%v), want %q", name, got, err, want)
	}
}

// command prepares a run of rv, which must end before the time is over.
func (p *project) command(args ...string) *exec.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	p.t.Cleanup(cancel)
	c := exec.CommandContext(ctx, rv, args...)
	c.Dir = p.root
	c.Env = append(os.Environ(), "XDG_STATE_HOME="+p.state, "LocalAppData="+p.state)
	return c
}

type agent struct {
	*project
	dir string // where the user started the agent
}

// agent starts an agent in the project.
func (p *project) agent() *agent { return &agent{p, p.root} }

type hookRun struct {
	t              *testing.T
	cmd            *exec.Cmd
	stdout, stderr bytes.Buffer
}

type fields = map[string]any

// start starts the hook of an event.
func (a *agent) start(event string, extra fields) *hookRun {
	a.t.Helper()
	input := fields{"hook_event_name": event, "session_id": "session-1", "cwd": a.dir}
	maps.Copy(input, extra)
	data, _ := json.Marshal(input)
	h := &hookRun{t: a.t, cmd: a.command("hook", "claude")}
	h.cmd.Env = append(h.cmd.Env, "CLAUDE_PROJECT_DIR="+a.dir)
	h.cmd.Stdin = bytes.NewReader(data)
	h.cmd.Stdout, h.cmd.Stderr = &h.stdout, &h.stderr
	if err := h.cmd.Start(); err != nil {
		a.t.Fatal(err)
	}
	return h
}

// wait waits for the end of the hook, checks its exit code and returns its
// output.
func (h *hookRun) wait(wantExit int) string {
	h.t.Helper()
	h.cmd.Wait()
	if got := h.cmd.ProcessState.ExitCode(); got != wantExit {
		h.t.Errorf("the hook ended with exit code %d, want %d. Output: %s%s", got, wantExit, &h.stdout, &h.stderr)
	}
	return h.stdout.String()
}

// wantQuiet checks that the hook printed nothing.
func (h *hookRun) wantQuiet() {
	h.t.Helper()
	if out := h.wait(0); out != "" || h.stderr.Len() > 0 {
		h.t.Errorf("the hook printed %q and %q, want nothing", out, &h.stderr)
	}
}

// prompt sends a prompt and returns the text that the agent gets with it.
func (a *agent) prompt() string {
	a.t.Helper()
	return a.start("UserPromptSubmit", nil).wait(0)
}

// edits plays the Edit and Write tools: first the hook, then the new text.
func (a *agent) edits(name, text string) {
	a.t.Helper()
	a.start("PreToolUse", fields{"tool_input": fields{"file_path": a.path(name)}}).wantQuiet()
	a.write(name, text)
}

// finishes ends the turn. The hook then waits for the user.
func (a *agent) finishes(e *editor) *hookRun {
	a.t.Helper()
	h := a.start("Stop", nil)
	e.waitUntilOpen()
	return h
}

// editor plays an editor that saves each edit to disk.
type editor struct {
	*project
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Reader
	lastID int

	// What rv told the editor.
	status struct {
		Working       bool
		NotReviewable []struct{ URI, Reason string }
	}
	files  map[string]fileReview
	errors []string
}

type fileReview struct {
	URI     string
	Created bool
	Changes []struct {
		ID      int
		Range   lineRange
		OldText string
	}
	Comments []struct {
		Range lineRange
		Text  string
	}
}

type lineRange struct{ Start, End struct{ Line int } }

type message struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Error  *struct{ Message string }
}

// send sends one message to rv.
func (e *editor) send(m fields) {
	m["jsonrpc"] = "2.0"
	body, _ := json.Marshal(m)
	fmt.Fprintf(e.stdin, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

// read returns the next message of rv.
func (e *editor) read() (m message, err error) {
	header, err := textproto.NewReader(e.stdout).ReadMIMEHeader()
	if err != nil {
		return m, err
	}
	length, _ := strconv.Atoi(header.Get("Content-Length"))
	body := make([]byte, length)
	if _, err := io.ReadFull(e.stdout, body); err != nil {
		return m, err
	}
	return m, json.Unmarshal(body, &m)
}

// open starts an editor and waits until rv is ready.
func (p *project) open() *editor {
	p.t.Helper()
	e, err := p.tryOpen()
	if err != nil {
		p.t.Fatal(err)
	}
	return e
}

// tryOpen starts an editor, and returns the error if rv refuses.
func (p *project) tryOpen() (*editor, error) {
	p.t.Helper()
	e := &editor{project: p, cmd: p.command("serve"), files: map[string]fileReview{}}
	e.stdin, _ = e.cmd.StdinPipe()
	stdout, _ := e.cmd.StdoutPipe()
	if err := e.cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	e.stdout = bufio.NewReader(stdout)
	if _, err := e.request("initialize", fields{"processId": nil, "rootUri": e.uri(""), "capabilities": fields{}}); err != nil {
		return nil, err
	}
	p.t.Cleanup(func() {
		if e.cmd.ProcessState == nil {
			e.quits()
		}
		if len(e.errors) > 0 {
			p.t.Errorf("rv showed errors to the user: %q", e.errors)
		}
	})
	e.send(fields{"method": "initialized", "params": fields{}})
	e.sync()
	return e, nil
}

// request sends a request, and handles everything that rv sends before the
// answer.
func (e *editor) request(method string, params any) (json.RawMessage, error) {
	e.t.Helper()
	e.lastID++
	e.send(fields{"id": e.lastID, "method": method, "params": params})
	for {
		m, err := e.read()
		switch {
		case err != nil:
			e.t.Fatalf("no answer to %s: %v", method, err)
		case m.Method != "":
			e.handle(m)
		case m.Error != nil:
			return nil, errors.New(m.Error.Message)
		default:
			return m.Result, nil
		}
	}
}

// handle records what rv shows, and does what it asks.
func (e *editor) handle(m message) {
	switch m.Method {
	case "rv/status":
		json.Unmarshal(m.Params, &e.status)
	case "rv/changes":
		var f fileReview
		json.Unmarshal(m.Params, &f)
		e.files[e.name(f.URI)] = f
	case "window/showMessage":
		var p struct{ Message string }
		json.Unmarshal(m.Params, &p)
		e.errors = append(e.errors, p.Message)
	case "workspace/applyEdit":
		e.apply(m)
	}
}

// apply changes the files on disk as rv asks, and reports each save.
func (e *editor) apply(m message) {
	var p struct {
		Edit struct {
			Changes map[string][]struct {
				Range   lineRange
				NewText string
			}
			DocumentChanges []struct{ Kind, URI string }
		}
	}
	json.Unmarshal(m.Params, &p)
	for uri, edits := range p.Edit.Changes {
		all := e.lines(e.name(uri))
		for _, edit := range edits {
			all = slices.Concat(all[:edit.Range.Start.Line], []string{edit.NewText}, all[edit.Range.End.Line:])
		}
		e.save(e.name(uri), strings.Join(all, ""))
	}
	for _, c := range p.Edit.DocumentChanges {
		if c.Kind == "delete" {
			os.Remove(e.path(e.name(c.URI)))
		}
	}
	e.send(fields{"id": m.ID, "result": fields{"applied": true}})
}

// sync waits until rv is ready with everything that happened before.
func (e *editor) sync() {
	e.t.Helper()
	// rv answers in order, even if it does not know the method. An answer from
	// the editor can lead to one more round.
	e.request("test/sync", nil)
	e.request("test/sync", nil)
}

// waitUntilOpen returns when the review is open. If it does not open, the time
// for rv ends, and sync fails.
func (e *editor) waitUntilOpen() {
	e.t.Helper()
	for e.sync(); e.status.Working; e.sync() {
		time.Sleep(5 * time.Millisecond)
	}
}

// lines returns the lines of a file on disk.
func (e *editor) lines(name string) []string {
	text, _ := os.ReadFile(e.path(name))
	return slices.Collect(strings.Lines(string(text)))
}

// uri returns the URI of a file in the project.
func (e *editor) uri(name string) string {
	path := filepath.ToSlash(e.path(name))
	return (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(path, "/")}).String()
}

// name returns the file name for a URI.
func (e *editor) name(uri string) string { return strings.TrimPrefix(uri, e.uri("")+"/") }

// save writes a file and tells rv.
func (e *editor) save(name, text string) {
	e.write(name, text)
	e.send(fields{"method": "textDocument/didSave", "params": fields{"textDocument": fields{"uri": e.uri(name)}}})
}

// saves writes a file and waits until rv has the new text.
func (e *editor) saves(name, text string) { e.t.Helper(); e.save(name, text); e.sync() }

// change returns the ID of the open change with this text, old or new.
func (e *editor) change(name, text string) int {
	e.t.Helper()
	all := e.lines(name)
	for _, c := range e.files[name].Changes {
		if strings.Contains(c.OldText+strings.Join(all[c.Range.Start.Line:c.Range.End.Line], ""), text) {
			return c.ID
		}
	}
	e.t.Fatalf("no change with %q in\n%s", text, e.view(name))
	return 0
}

// must sends a request that must succeed, and returns its result.
func (e *editor) must(method string, params any) json.RawMessage {
	e.t.Helper()
	result, err := e.request(method, params)
	if err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
	e.sync()
	return result
}

// accepts accepts the change with this text.
func (e *editor) accepts(name, text string) {
	e.t.Helper()
	e.must("rv/accept", fields{"id": e.change(name, text)})
}

// reverts reverts the change with this text.
func (e *editor) reverts(name, text, reason string) {
	e.t.Helper()
	e.must("rv/revert", fields{"id": e.change(name, text), "reason": reason})
}

// comments writes a comment on a line, counted from 1.
func (e *editor) comments(name string, line int, text string) {
	e.t.Helper()
	where := fields{"start": fields{"line": line - 1}, "end": fields{"line": line}}
	e.must("rv/comment", fields{"uri": e.uri(name), "range": where, "text": text})
}

// submits submits the review, and checks whether the agent wakes.
func (e *editor) submits(wantWoken bool) {
	e.t.Helper()
	var result struct{ Woken bool }
	json.Unmarshal(e.must("rv/submit", fields{}), &result)
	if result.Woken != wantWoken {
		e.t.Errorf("the submit woke the agent: %v, want %v", result.Woken, wantWoken)
	}
}

// view shows the review of a file like a diff. "-" is old text, "+" is the
// agent's text, and "#" is a comment on the line above it.
func (e *editor) view(name string) string {
	f := e.files[name]
	var b strings.Builder
	for i, line := range append(e.lines(name), "") { // old text can be below the last line
		mark := " "
		for _, c := range f.Changes {
			if c.Range.Start.Line == i {
				for old := range strings.Lines(c.OldText) {
					b.WriteString("-" + old)
				}
			}
			if c.Range.Start.Line <= i && i < c.Range.End.Line {
				mark = "+"
			}
		}
		if line != "" {
			b.WriteString(mark + line)
		}
		for _, c := range f.Comments {
			if c.Range.End.Line == i+1 {
				b.WriteString("# " + c.Text + "\n")
			}
		}
	}
	return b.String()
}

// wantView compares the review of a file with the wanted view.
func (e *editor) wantView(name, want string) {
	e.t.Helper()
	if got := e.view(name); got != want {
		e.t.Errorf("the review of %s is\n%s\nwant\n%s", name, got, want)
	}
}

// wantFiles compares the files in the review with the wanted files.
func (e *editor) wantFiles(want ...string) {
	e.t.Helper()
	var got []string
	for name, f := range e.files {
		if len(f.Changes)+len(f.Comments) > 0 {
			got = append(got, name)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		e.t.Errorf("the files in the review are %q, want %q", got, want)
	}
}

// quits closes the editor and waits until rv ends.
func (e *editor) quits() {
	e.t.Helper()
	e.request("shutdown", nil)
	e.send(fields{"method": "exit"})
	e.stdin.Close()
	if err := e.cmd.Wait(); err != nil {
		e.t.Errorf("rv serve ended with %v", err)
	}
}

// wantFeedback opens the file that a text for the agent names, and compares one
// line for each element.
func (a *agent) wantFeedback(text string, want ...string) {
	a.t.Helper()
	match := regexp.MustCompile("`(.+[.]xml)`").FindStringSubmatch(text)
	if match == nil {
		a.t.Fatalf("no feedback in %q", text)
	}
	data, err := os.ReadFile(match[1])
	if err != nil {
		a.t.Fatal(err)
	}
	var doc struct {
		Files []struct {
			Path     string `xml:"path,attr"`
			Elements []struct {
				XMLName xml.Name
				Lines   string `xml:"lines,attr"`
				Text    string `xml:"text"`
				Reason  string `xml:"reason"`
			} `xml:",any"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		a.t.Fatalf("%v in\n%s", err, data)
	}
	var got []string
	for _, f := range doc.Files {
		for _, e := range f.Elements {
			got = append(got, strings.TrimSpace(fmt.Sprintf("%s:%s %s %s%s", f.Path, e.Lines, e.XMLName.Local, e.Text, e.Reason)))
		}
	}
	if !slices.Equal(got, want) {
		a.t.Errorf("the agent reads\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
