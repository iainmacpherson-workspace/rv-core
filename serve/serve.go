// Package serve is the server of one project. The editor starts it as a
// language server, and the hooks of the agent connect to it.
package serve

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"github.com/iainmacpherson-workspace/rv-core/hook"
	"github.com/iainmacpherson-workspace/rv-core/review"
	"github.com/iainmacpherson-workspace/rv-core/rpc"
	"github.com/iainmacpherson-workspace/rv-core/state"
)

type server struct {
	editor *rpc.Conn

	mu            sync.Mutex // for everything below
	root          string     // the project, empty before initialize
	dir           state.Dir
	token         string
	listener      net.Listener
	review        *review.Review
	notReviewable map[string]string // path: reason
	waiting       *waitingHook
	sessions      map[string]bool // sessions that know the workflow
}

// waitingHook is the hook of a finished turn. It waits until the user submits.
type waitingHook struct {
	conn *rpc.Conn
	id   json.RawMessage
}

// answer ends the hook with a text for the agent.
func (h *waitingHook) answer(text string, err error) error {
	return h.conn.Reply(h.id, text, err)
}

// Run serves the editor until it closes the connection.
func Run(stdin io.Reader, stdout io.Writer) error {
	s := &server{
		editor:        rpc.NewConn(stdin, stdout),
		review:        review.New(),
		notReviewable: map[string]string{},
		sessions:      map[string]bool{},
	}
	defer s.close()

	// An editor that quits closes the connection while rv can still write to
	// it. rv must then end normally, and not by this signal.
	signal.Ignore(syscall.SIGPIPE)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- s.serveEditor() }()
	select {
	case <-signals:
		return nil
	case err := <-done:
		return err
	}
}

// serveEditor handles the messages of the editor.
func (s *server) serveEditor() error {
	for {
		m, err := s.editor.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if m.Method == "exit" {
			return nil
		}
		s.handle(m)
	}
}

// handle handles one message of the editor.
func (s *server) handle(m *rpc.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case m.Method == "":
		s.answered(m)
	case m.ID == nil:
		if err := s.notification(m); err != nil {
			s.showError(err)
		}
	default:
		result, err := s.request(m)
		s.editor.Reply(m.ID, result, err)
	}
}

// request returns the result of a request.
func (s *server) request(m *rpc.Message) (any, error) {
	switch m.Method {
	case "initialize":
		var p initializeParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, err
		}
		root, err := uriToPath(p.RootURI)
		if err != nil {
			return nil, fmt.Errorf("the editor gave no project folder: %w", err)
		}
		return map[string]any{
			"capabilities": map[string]any{"textDocumentSync": map[string]any{"save": true}},
		}, s.start(root)
	case "shutdown":
		return nil, nil
	case "rv/accept", "rv/revert", "rv/comment", "rv/submit":
		if s.review.Working {
			return nil, errors.New("the review is closed while the agent works")
		}
		return s.action(m)
	}
	return nil, errors.New("unknown method " + m.Method)
}

// action handles a request of the user in an open review.
func (s *server) action(m *rpc.Message) (any, error) {
	switch m.Method {
	case "rv/accept":
		var p decisionParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, err
		}
		path, ok := s.review.Accept(p.ID)
		if !ok {
			s.showAll() // the editor has old changes
			return nil, nil
		}
		return nil, s.changed(path)

	case "rv/revert":
		var p decisionParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, err
		}
		r, ok := s.review.Revert(p.ID, p.Reason)
		if !ok {
			s.showAll()
			return nil, nil
		}
		return nil, errors.Join(s.save(), s.applyRevert(r))

	case "rv/comment":
		var p commentParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, err
		}
		path := s.path(p.URI)
		if path == "" {
			return nil, errors.New("the file is not in the project")
		}
		file, ok := s.read(path)
		if !ok {
			return nil, errors.New(s.notReviewable[path])
		}
		if err := s.review.Comment(path, file, p.Range.Start.Line, p.Range.End.Line, p.Text); err != nil {
			return nil, err
		}
		return nil, s.changed(path)

	default: // rv/submit
		woken, err := s.submit()
		return submitResult{woken}, err
	}
}

// applyRevert asks the editor to put the old text back. The editor then saves
// the file. The ID of the request is the path.
func (s *server) applyRevert(r review.Replacement) error {
	uri := s.uri(r.Path)
	edit := workspaceEdit{Changes: map[string][]textEdit{
		uri: {{wholeLines(r.Start, r.End), strings.Join(r.Lines, "")}},
	}}
	if r.Delete {
		edit = workspaceEdit{DocumentChanges: []deleteFile{{"delete", uri}}}
	}
	return s.editor.Request(r.Path, "workspace/applyEdit", map[string]any{"label": "Revert", "edit": edit})
}

// answered handles the answer of the editor to workspace/applyEdit.
func (s *server) answered(m *rpc.Message) {
	var path string
	var result struct {
		Applied       bool   `json:"applied"`
		FailureReason string `json:"failureReason"`
	}
	json.Unmarshal(m.ID, &path)
	json.Unmarshal(m.Result, &result)
	if m.Error != nil {
		result.FailureReason = m.Error.Message
	}
	err := fmt.Errorf("the editor did not revert the change: %s", result.FailureReason)
	if result.Applied {
		err = s.saved(path) // there is no save message for a deleted file
	}
	if err != nil {
		s.showError(err)
	}
}

// notification handles a notification of the editor.
func (s *server) notification(m *rpc.Message) error {
	switch m.Method {
	case "initialized":
		s.showAll()
	case "textDocument/didSave":
		var p didSaveParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return err
		}
		return s.saved(s.path(p.TextDocument.URI))
	}
	return nil
}

// saved updates the review after the user saved or deleted a file.
func (s *server) saved(path string) error {
	if s.review.Working || !s.review.Has(path) {
		return nil
	}
	if text, ok := s.read(path); ok {
		s.review.Saved(path, text)
	}
	return s.changed(path)
}

// submit wakes the agent if there is something for it to do and if a hook
// waits. Otherwise the agent gets the feedback with the next prompt.
func (s *server) submit() (woken bool, err error) {
	if s.waiting == nil {
		return false, nil
	}
	text, counts, err := s.feedback()
	if err != nil || counts.Comments+counts.Reverted == 0 {
		return false, err
	}
	w := s.waiting
	s.waiting = nil
	if err := w.answer(text, nil); err != nil {
		return false, nil // the user closed the agent
	}
	return true, s.update(s.review.Received)
}

// feedback writes the feedback file and returns the text for the agent.
func (s *server) feedback() (string, review.Counts, error) {
	data, counts, err := s.review.Feedback()
	if err != nil || counts == (review.Counts{}) {
		return "", counts, err
	}
	if err := s.dir.WriteFeedback(data); err != nil {
		return "", counts, err
	}
	return summary(counts, s.dir.FeedbackFile()), counts, nil
}

// start loads the review of a project and starts to listen for hooks.
func (s *server) start(root string) error {
	dir, err := state.Of(root)
	if err != nil {
		return err
	}
	if port, _ := dir.ReadPort(); port != nil && alive(port) {
		return errors.New("another editor has the review of this project")
	}
	data, err := dir.ReadReview()
	if err != nil {
		return err
	}
	if data != nil {
		if err := json.Unmarshal(data, s.review); err != nil {
			return fmt.Errorf("read the saved review in %s: %w", dir, err)
		}
	}
	s.root, s.dir, s.token = root, dir, rand.Text()

	// The files can be different now. If the agent worked at the last save of
	// the review, these are the agent's edits. If not, they are the user's
	// edits.
	if s.review.Working {
		s.compare()
	} else {
		s.reread(s.review.Saved)
	}

	if s.listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return err
	}
	go s.serveHooks()
	return dir.WritePort(state.Port{Addr: s.listener.Addr().String(), Token: s.token})
}

// alive reports whether another server of this project runs.
func alive(port *state.Port) bool {
	conn, err := net.Dial("tcp", port.Addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	_, err = hook.SendTo(conn, port.Token, hook.Event{})
	return err == nil
}

// close stops the server and ends the hook that waits.
func (s *server) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return
	}
	// While the port is open, no other server starts, so this is still the port
	// file of this server.
	s.dir.RemovePort()
	s.listener.Close()
	s.endWaiting()
}

// compare finds the agent's changes and opens the review.
func (s *server) compare() {
	s.reread(s.review.Stopped)
	s.review.Working = false
}

// reread reads each file in the review and gives its text to update.
func (s *server) reread(update func(path string, text []byte)) {
	for _, path := range s.review.Paths() {
		if text, ok := s.read(path); ok {
			update(path, text)
		}
	}
}

// read returns the text of a file, or nil if it does not exist. If rv
// cannot review the file, read removes it from the review and returns false.
func (s *server) read(path string) (text []byte, ok bool) {
	text, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(path)))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, true
	case err == nil && !utf8.Valid(text):
		err = errors.New("the file is not UTF-8 text")
	}
	if err != nil {
		s.review.Remove(path)
		s.notReviewable[path] = err.Error()
	}
	return text, err == nil
}

// save writes the review file, or deletes it if the review is complete.
func (s *server) save() error {
	if len(s.review.Paths()) == 0 && !s.review.Working {
		return s.dir.RemoveReview()
	}
	data, err := json.Marshal(s.review)
	if err != nil {
		return err
	}
	if err := s.dir.WriteReview(data); err != nil {
		return fmt.Errorf("save the review: %w", err)
	}
	return nil
}

// changed saves the review and shows one file to the user again.
func (s *server) changed(path string) error {
	s.showFile(path)
	s.showStatus()
	return s.save()
}

// update changes the review and saves it. Then it shows all files to the user
// again, also those that are not in the review any more.
func (s *server) update(change func()) error {
	paths := s.review.Paths()
	change()
	for _, path := range paths {
		s.showFile(path)
	}
	s.showStatus()
	return s.save()
}

// showAll sends the status last, so that the editor has all changes when it
// hears that the review is open.
func (s *server) showAll() {
	for _, path := range s.review.Paths() {
		s.showFile(path)
	}
	s.showStatus()
}

// showStatus sends rv/status to the editor.
func (s *server) showStatus() {
	p := statusParams{Working: s.review.Working, NotReviewable: []unreviewable{}}
	for path, reason := range s.notReviewable {
		p.NotReviewable = append(p.NotReviewable, unreviewable{s.uri(path), reason})
	}
	s.editor.Notify("rv/status", p)
}

// showFile sends rv/changes for one file to the editor.
func (s *server) showFile(path string) {
	changes, comments, created := s.review.File(path)
	p := changesParams{URI: s.uri(path), Created: created, Changes: []change{}, Comments: []comment{}}
	for _, c := range changes {
		p.Changes = append(p.Changes, change{c.ID, wholeLines(c.Start, c.End), strings.Join(c.Old, "")})
	}
	for _, c := range comments {
		p.Comments = append(p.Comments, comment{wholeLines(c.Start, c.End), c.Text})
	}
	s.editor.Notify("rv/changes", p)
}

// showError shows an error to the user.
func (s *server) showError(err error) {
	s.editor.Notify("window/showMessage", map[string]any{"type": 1, "message": "rv: " + err.Error()})
}

// uri returns the URI of a path in the review.
func (s *server) uri(path string) string {
	return pathToURI(filepath.Join(s.root, filepath.FromSlash(path)))
}

// path returns the path in the review for a URI, or "" if it is not a file in
// the project.
func (s *server) path(uri string) string {
	file, err := uriToPath(uri)
	if err != nil {
		return ""
	}
	return relative(s.root, file)
}
