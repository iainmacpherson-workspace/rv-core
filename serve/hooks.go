package serve

import (
	"encoding/json"
	"errors"
	"slices"

	"rv/rpc"
)

type event struct {
	Name      string `json:"hook_event_name"`
	SessionID string `json:"session_id"`
	ToolInput struct {
		FilePath string `json:"file_path"`
	} `json:"tool_input"`
	BackgroundTasks []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
	} `json:"background_tasks"`
}

// working reports whether a background task that can edit files still runs.
func (e *event) working() bool {
	for _, t := range e.BackgroundTasks {
		if t.Status == "running" && slices.Contains([]string{"subagent", "workflow", "teammate"}, t.Type) {
			return true
		}
	}
	return false
}

// serveHooks answers the hooks until the server stops.
func (s *server) serveHooks() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return // the server stops
		}
		go func() {
			defer conn.Close()
			s.serveHook(rpc.NewConn(conn, conn))
		}()
	}
}

// serveHook answers one hook, or keeps it waiting until the user submits.
func (s *server) serveHook(conn *rpc.Conn) {
	m, err := conn.Read()
	if err != nil {
		return
	}
	var p struct {
		Token string `json:"token"`
		Event event  `json:"event"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil || p.Token != s.token {
		conn.Reply(m.ID, nil, errors.New("the token is wrong"))
		return
	}

	hook := &waitingHook{conn, m.ID}
	s.mu.Lock()
	defer s.mu.Unlock()
	text, err := s.event(&p.Event, hook)
	if s.waiting != hook {
		hook.answer(text, 0, err)
		return
	}
	s.mu.Unlock()
	conn.Read() // returns when the hook ends
	s.mu.Lock()
	if s.waiting == hook {
		s.waiting = nil
	}
}

// event handles one event and returns the text for the agent. If the hook has
// to wait, event sets s.waiting.
func (s *server) event(e *event, hook *waitingHook) (string, error) {
	switch e.Name {
	case "SessionStart":
		s.sessions[e.SessionID] = true
		return workflow, nil

	case "UserPromptSubmit":
		return s.prompt(e.SessionID)

	case "PreToolUse":
		return "", s.beforeEdit(e.ToolInput.FilePath)

	case "Stop":
		if e.working() {
			return "", nil
		}
		if err := s.stopped(); err != nil {
			return "", err
		}
		s.endWaiting()
		s.waiting = hook

	case "Interrupt", "StopFailure":
		return "", s.stopped()

	case "SessionEnd":
		s.endWaiting()
		return "", s.stopped()
	}
	return "", nil
}

// prompt starts a turn. It returns the feedback, and the workflow if the
// session does not know it yet.
func (s *server) prompt(session string) (string, error) {
	s.endWaiting()
	clear(s.notReviewable)
	text, _, err := s.feedback()
	if err != nil {
		return "", err
	}
	if !s.sessions[session] {
		s.sessions[session] = true
		text = workflow + "\n\n" + text
	}
	return text, s.update(s.review.Received)
}

// beforeEdit records a file just before the agent edits it.
func (s *server) beforeEdit(file string) error {
	path := relative(s.root, file)
	if path == "" {
		return nil
	}
	s.review.Working = true
	if text, ok := s.read(path); ok {
		s.review.BeforeEdit(path, text)
	}
	s.showStatus()
	return s.save()
}

// stopped shows the agent's changes and opens the review.
func (s *server) stopped() error {
	if !s.review.Working {
		return nil
	}
	return s.update(s.compare)
}

// endWaiting ends the hook that waits. The agent does not wake.
func (s *server) endWaiting() {
	if s.waiting != nil {
		s.waiting.answer("", 0, nil)
		s.waiting = nil
	}
}
