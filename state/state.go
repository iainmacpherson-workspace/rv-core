// Package state holds the files of rv outside the project. Each project
// has its own folder.
package state

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Port struct {
	Addr, Token string
}

type Dir string

// Of returns the state folder of a project, which must be an absolute path. The
// folder does not have to exist.
func Of(project string) (Dir, error) {
	root, err := root()
	if err != nil {
		return "", err
	}
	// A folder can have more than one name.
	if real, err := filepath.EvalSymlinks(project); err == nil {
		project = real
	}
	if runtime.GOOS == "windows" {
		project = strings.ToLower(project)
	}
	hash := sha256.Sum256([]byte(project))
	return Dir(filepath.Join(root, fmt.Sprintf("%s-%x", filepath.Base(project), hash[:6]))), nil
}

// root returns the folder with the state of all projects.
func root() (string, error) {
	if runtime.GOOS == "windows" {
		dir, err := os.UserCacheDir() // %LocalAppData%
		return filepath.Join(dir, "rv"), err
	}
	if dir := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "rv"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "rv"), err
}

// Find returns the port file for the folder start, or for the nearest folder
// above it that has one. It returns nil if there is none.
func Find(start string) (*Port, error) {
	start, err := filepath.Abs(start)
	if err != nil {
		return nil, err
	}
	for {
		dir, err := Of(start)
		if err != nil {
			return nil, err
		}
		port, err := dir.ReadPort()
		parent := filepath.Dir(start)
		if port != nil || err != nil || parent == start {
			return port, err
		}
		start = parent
	}
}

// portFile returns the path of the port file.
func (d Dir) portFile() string { return filepath.Join(string(d), "port.json") }

// reviewFile returns the path of the review file.
func (d Dir) reviewFile() string { return filepath.Join(string(d), "review.json") }

// FeedbackFile returns the path of the feedback file.
func (d Dir) FeedbackFile() string { return filepath.Join(string(d), "feedback.xml") }

// ReadPort returns the port file, or nil if there is none.
func (d Dir) ReadPort() (*Port, error) {
	data, err := read(d.portFile())
	if data == nil || err != nil {
		return nil, err
	}
	port := new(Port)
	if err := json.Unmarshal(data, port); err != nil {
		return nil, fmt.Errorf("read %s: %w", d.portFile(), err)
	}
	return port, nil
}

// WritePort writes the port file.
func (d Dir) WritePort(port Port) error {
	data, err := json.Marshal(port)
	if err != nil {
		return err
	}
	return write(d.portFile(), data)
}

// RemovePort deletes the port file.
func (d Dir) RemovePort() error { return remove(d.portFile()) }

// ReadReview returns the review file, or nil if there is none.
func (d Dir) ReadReview() ([]byte, error) { return read(d.reviewFile()) }

// WriteReview writes the review file.
func (d Dir) WriteReview(data []byte) error { return write(d.reviewFile(), data) }

// WriteFeedback writes the feedback file.
func (d Dir) WriteFeedback(data []byte) error { return write(d.FeedbackFile(), data) }

// RemoveReview deletes the review file and the feedback file.
func (d Dir) RemoveReview() error {
	return errors.Join(remove(d.reviewFile()), remove(d.FeedbackFile()))
}

// read returns the content of a file, or nil if it does not exist.
func read(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// write writes a new file and then replaces the old one.
func write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// remove deletes a file if it exists.
func remove(path string) error {
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
