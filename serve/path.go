package serve

import (
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// uriToPath returns the path of a file URI.
func uriToPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("%q is not a file URI", uri)
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/") // "/C:/folder"
	}
	return filepath.FromSlash(path), nil
}

// pathToURI returns the file URI of a path.
func pathToURI(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // "C:/folder"
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// relative returns a path as the review uses it: relative to the project, with
// "/". It returns "" if the file is not in the project.
func relative(root, path string) string {
	if rel := below(root, path); rel != "" {
		return rel
	}
	// One of the paths can contain a symbolic link.
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(dir, filepath.Base(path))
	}
	return below(root, path)
}

// below returns the path relative to root, or "" if it is not in root.
func below(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}
