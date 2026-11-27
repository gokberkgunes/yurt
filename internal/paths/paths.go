// Package paths maps local paths to repo paths and back.
//
//	~/.bashrc            <-> bashrc.dot
//	~/.ssh/id (secret)   <-> ssh.dot/id.age
//	/etc/pacman.conf     <-> root/etc/pacman.conf
package paths

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	Dot    = ".dot"
	Age    = ".age"
	System = "root"
)

// Mapper knows the home and repo folders.
type Mapper struct {
	Home, Repo string
}

// Under reports whether p is dir or inside it, and the relative path.
func Under(dir, p string) (string, bool) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

func split(p string) []string {
	if p == "" || p == "." {
		return nil
	}
	return strings.Split(p, "/")
}

func encode(n string) (string, error) {
	if strings.HasSuffix(n, Dot) || strings.HasSuffix(n, Age) {
		return "", fmt.Errorf("%s: name ends in %s or %s", n, Dot, Age)
	}
	if strings.HasPrefix(n, "..") {
		return "", fmt.Errorf("%s: name starts with ..", n)
	}
	if strings.HasPrefix(n, ".") {
		return n[1:] + Dot, nil
	}
	return n, nil
}

func decode(n string) (string, error) {
	if strings.HasPrefix(n, ".") || n == Dot {
		return "", fmt.Errorf("%s: bad repo name", n)
	}
	if b, ok := strings.CutSuffix(n, Dot); ok {
		n = "." + b
	}
	if strings.HasSuffix(n, Dot) || strings.HasSuffix(n, Age) {
		return "", fmt.Errorf("%s: bad repo name", n)
	}
	return n, nil
}

// IsSystem reports whether a local path is a system path.
func (m Mapper) IsSystem(local string) bool {
	_, ok := Under(m.Home, filepath.Clean(local))
	return !ok
}

// ToRepo maps an absolute local path to a repo-relative path.
func (m Mapper) ToRepo(local string, enc bool) (string, error) {
	local = filepath.Clean(local)
	if _, ok := Under(m.Repo, local); ok {
		return "", fmt.Errorf("inside the repo")
	}
	var parts []string
	system := false
	if rel, ok := Under(m.Home, local); ok {
		parts = split(rel)
	} else {
		system = true
		parts = split(strings.TrimPrefix(local, "/"))
	}
	if len(parts) == 0 {
		return "", fmt.Errorf("not a file")
	}
	var out []string
	if system {
		out = append(out, System)
	}
	for _, p := range parts {
		e, err := encode(p)
		if err != nil {
			return "", err
		}
		out = append(out, e)
	}
	if !system && out[0] == System {
		return "", fmt.Errorf("~/%s clashes with system files", System)
	}
	if enc {
		out[len(out)-1] += Age
	}
	return filepath.Join(out...), nil
}

// ToLocal maps a repo-relative path to an absolute local path.
func (m Mapper) ToLocal(rel string) (local string, enc, system bool, err error) {
	parts := split(filepath.Clean(rel))
	if len(parts) == 0 {
		return "", false, false, fmt.Errorf("empty path")
	}
	last := len(parts) - 1
	if b, ok := strings.CutSuffix(parts[last], Age); ok {
		enc = true
		parts[last] = b
	}
	base := m.Home
	if parts[0] == System {
		system = true
		base = "/"
		parts = parts[1:]
		if len(parts) == 0 {
			return "", false, false, fmt.Errorf("empty system path")
		}
	}
	out := []string{base}
	for _, p := range parts {
		d, err := decode(p)
		if err != nil {
			return "", false, false, err
		}
		out = append(out, d)
	}
	return filepath.Join(out...), enc, system, nil
}

// Short shows a local path with ~ for home.
func (m Mapper) Short(local string) string {
	if rel, ok := Under(m.Home, local); ok {
		if rel == "." {
			return "~"
		}
		return "~/" + rel
	}
	return local
}
