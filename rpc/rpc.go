// Package rpc reads and writes JSON-RPC messages in the format of LSP.
package rpc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"strconv"
	"sync"
)

// requestFailed is an error code of LSP.
const requestFailed = -32803

// A Message is a request, a notification or a response.
type Message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Error returns the message of the error.
func (e *Error) Error() string { return e.Message }

// A Conn is a connection. One goroutine can read while others write.
type Conn struct {
	r  *bufio.Reader
	mu sync.Mutex
	w  io.Writer
}

// NewConn returns a connection that reads from r and writes to w.
func NewConn(r io.Reader, w io.Writer) *Conn {
	return &Conn{r: bufio.NewReader(r), w: w}
}

// Read returns the next message. At the end of the input it returns io.EOF.
func (c *Conn) Read() (*Message, error) {
	header, err := textproto.NewReader(c.r).ReadMIMEHeader()
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(header.Get("Content-Length"))
	if err != nil {
		return nil, errors.New("message without a valid Content-Length")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return nil, err
	}
	m := new(Message)
	if err := json.Unmarshal(body, m); err != nil {
		return nil, err
	}
	return m, nil
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	return c.send(&Message{Method: method}, params)
}

// Request sends a request. The response arrives with Read.
func (c *Conn) Request(id, method string, params any) error {
	raw, err := json.Marshal(id)
	if err != nil {
		return err
	}
	return c.send(&Message{ID: raw, Method: method}, params)
}

// Reply answers a request with a result, or with an error if err is not nil.
func (c *Conn) Reply(id json.RawMessage, result any, err error) error {
	if err != nil {
		return c.write(&Message{ID: id, Error: &Error{requestFailed, err.Error()}})
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.write(&Message{ID: id, Result: data})
}

// send adds the parameters to a message and writes it.
func (c *Conn) send(m *Message, params any) error {
	data, err := json.Marshal(params)
	if err != nil {
		return err
	}
	m.Params = data
	return c.write(m)
}

// write writes one message with its header.
func (c *Conn) write(m *Message) error {
	m.JSONRPC = "2.0"
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.w.Write(append(fmt.Appendf(nil, "Content-Length: %d\r\n\r\n", len(body)), body...))
	return err
}
