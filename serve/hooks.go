package serve

import (
	"encoding/json"
	"errors"

	"github.com/iainmacpherson-workspace/rv-core/hook"
	"github.com/iainmacpherson-workspace/rv-core/rpc"
)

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
		Token string     `json:"token"`
		Event hook.Event `json:"event"`
	}
	if err := json.Unmarshal(m.Params, &p); err != nil || p.Token != s.token {
		conn.Reply(m.ID, nil, errors.New("the token is wrong"))
		return
	}

	h := &waitingHook{conn, m.ID}
	s.mu.Lock()
	defer s.mu.Unlock()
	text, err := s.event(p.Event, h)
	if s.waiting != h {
		h.answer(text, err)
		return
	}
	s.mu.Unlock()
	conn.Read() // returns when the hook ends
	s.mu.Lock()
	if s.waiting == h {
		s.waiting = nil
	}
}

// event handles one event and returns the text for the agent. If the hook has
// to wait, event sets s.waiting.
func (s *server) event(e hook.Event, h *waitingHook) (string, error) {
	switch e.Name {
	case hook.SessionStarted:
		s.sessions[e.Session] = true
		return workflow, nil

	case hook.TurnStarted:
		return s.turnStarted(e.Session)

	case hook.BeforeEdit:
		return "", s.beforeEdit(e.File)

	case hook.TurnFinished:
		if err := s.stopped(); err != nil {
			return "", err
		}
		s.endWaiting()
		s.waiting = h

	case hook.TurnInterrupted:
		return "", s.stopped()

	case hook.SessionEnded:
		s.endWaiting()
		return "", s.stopped()
	}
	return "", nil
}

// turnStarted handles the start of a turn. It returns the feedback, and the
// workflow if the session does not know it yet.
func (s *server) turnStarted(session string) (string, error) {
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
		s.waiting.answer("", nil)
		s.waiting = nil
	}
}
