// Package hook has the events of an agent that rv needs, and sends them to the
// server. For each agent, a package below this one translates the hooks of the
// agent into these events.
package hook

import (
	"encoding/json"
	"fmt"
	"net"
	"time"

	"github.com/iainmacpherson-workspace/rv-core/rpc"
	"github.com/iainmacpherson-workspace/rv-core/state"
)

// The names of the events.
const (
	SessionStarted  = "sessionStarted"
	SessionEnded    = "sessionEnded"
	TurnStarted     = "turnStarted"
	TurnFinished    = "turnFinished"
	TurnInterrupted = "turnInterrupted"
	BeforeEdit      = "beforeEdit"
)

type Event struct {
	Name    string `json:"name"`
	Session string `json:"session"`
	File    string `json:"file"` // for BeforeEdit, an absolute path
}

// answerTime is how long the server has for an answer. The user does not see
// the timeouts of the agent, so this time must be shorter.
const answerTime = 20 * time.Second

// Send sends an event to the server of the project that contains the folder dir.
// It returns the text for the agent, which is empty if no server runs.
//
// The answer to TurnFinished comes only when the review does not need the hook
// any more. If this answer has a text, the agent must continue.
func Send(dir string, event Event) (string, error) {
	port, err := state.Find(dir)
	if err != nil || port == nil {
		return "", err
	}
	conn, err := net.Dial("tcp", port.Addr)
	if err != nil {
		return "", nil // no server runs
	}
	defer conn.Close()
	return SendTo(conn, port.Token, event)
}

// SendTo sends an event to a server and returns the text for the agent.
func SendTo(conn net.Conn, token string, event Event) (text string, err error) {
	if event.Name != TurnFinished { // this one waits for the user
		conn.SetDeadline(time.Now().Add(answerTime))
	}
	c := rpc.NewConn(conn, conn)
	if err := c.Request("1", "hook", map[string]any{"token": token, "event": event}); err != nil {
		return "", fmt.Errorf("send event to the server: %w", err)
	}
	m, err := c.Read()
	if err != nil {
		return "", fmt.Errorf("no answer from the server: %w", err)
	}
	if m.Error != nil {
		return "", m.Error
	}
	err = json.Unmarshal(m.Result, &text)
	return text, err
}
