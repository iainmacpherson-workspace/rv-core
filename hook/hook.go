// Package hook is the program that Claude Code starts for each event. It sends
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

// An Answer is what the hook prints, and its exit code. Exit code 2 wakes
// Claude.
type Answer struct {
	Text     string `json:"text"`
	ExitCode int    `json:"exitCode"`
}

// answerTime is how long the server has for an answer. It is shorter than the
// timeouts of Claude Code, because the user does not see those.
const answerTime = 20 * time.Second

// Run handles one event and returns the exit code.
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
		return answer, nil // no server is running
	}
	defer conn.Close()
	return Send(conn, port.Token, event)
}

// Send gives an event to a server and returns the answer.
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
