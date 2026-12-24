// Package hook is the program that the agent starts for each event. It sends
// the event to the server and prints the answer. It makes no decisions.
package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"rv/rpc"
	"rv/state"
)

// WakeAgent is the exit code that wakes the agent.
const WakeAgent = 2

type Answer struct {
	Text     string `json:"text"`
	ExitCode int    `json:"exitCode"`
}

// answerTime is how long the server has for an answer. The user does not see
// the timeouts of the agent, so this time must be shorter.
const answerTime = 20 * time.Second

// Run handles one event from the agent and returns the exit code.
func Run(stdin io.Reader, stdout, stderr io.Writer) int {
	answer, err := run(stdin)
	if err != nil {
		fmt.Fprintln(stderr, "rv:", err)
		return 1
	}
	if answer.Text != "" {
		fmt.Fprintln(stdout, answer.Text)
	}
	return answer.ExitCode
}

// run sends the event to the server of the project. Without a server, the
// answer is empty.
func run(stdin io.Reader) (answer Answer, err error) {
	event, err := io.ReadAll(stdin)
	if err != nil {
		return answer, err
	}
	port, err := state.Find(os.Getenv("CLAUDE_PROJECT_DIR"))
	if err != nil || port == nil {
		return answer, err
	}
	conn, err := net.Dial("tcp", port.Addr)
	if err != nil {
		return answer, nil // no server runs
	}
	defer conn.Close()
	return Send(conn, port.Token, event)
}

// Send gives an event to a server and returns its answer.
func Send(conn net.Conn, token string, event json.RawMessage) (answer Answer, err error) {
	var name struct {
		Event string `json:"hook_event_name"`
	}
	if err := json.Unmarshal(event, &name); err != nil {
		return answer, fmt.Errorf("read event: %w", err)
	}
	if name.Event != "Stop" { // this one waits until the user submits
		conn.SetDeadline(time.Now().Add(answerTime))
	}
	c := rpc.NewConn(conn, conn)
	if err := c.Request("1", "hook", map[string]any{"token": token, "event": event}); err != nil {
		return answer, fmt.Errorf("send event to the server: %w", err)
	}
	m, err := c.Read()
	if err != nil {
		return answer, fmt.Errorf("no answer from the server: %w", err)
	}
	if m.Error != nil {
		return answer, m.Error
	}
	err = json.Unmarshal(m.Result, &answer)
	return answer, err
}
