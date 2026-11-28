package paths

import (
	"path"
	"strings"
)

// Ignore matches gitignore-like patterns.
//
//	name        any file or folder with that name, at any depth
//	a/b         path under home (same as ~/a/b)
//	/etc/a      absolute system path
//	dir/        folders only
//	**          any number of folders
//	!pattern    an exception: never ignored, nor what is inside it
//
// Patterns use * ? [..] like the shell.
type Ignore struct {
	pats []pattern
}

type pattern struct {
	segs     []string
	anchored bool // match from start
	abs      bool // system path
	dirOnly  bool
	neg      bool // ! exception
}

// NewIgnore parses patterns.
func NewIgnore(list []string) Ignore {
	var ig Ignore
	for _, s := range list {
		p := pattern{}
		if strings.HasPrefix(s, "!") {
			p.neg = true
			s = s[1:]
		}
		if strings.HasSuffix(s, "/") {
			p.dirOnly = true
			s = strings.TrimRight(s, "/")
		}
		switch {
		case strings.HasPrefix(s, "~/"):
			s = s[2:]
			p.anchored = true
		case strings.HasPrefix(s, "/"):
			s = s[1:]
			p.anchored = true
			p.abs = true
		case strings.Contains(s, "/"):
			p.anchored = true
		}
		if s == "" {
			continue
		}
		p.segs = strings.Split(s, "/")
		ig.pats = append(ig.pats, p)
	}
	return ig
}

// Match tells if a path is ignored. rel is relative to home, or absolute
// (starting with /) for system paths. Parents are checked too: a path is
// ignored if it or a parent matches a pattern, and neither it nor a parent
// matches an exception. Line order does not matter.
func (ig Ignore) Match(rel string, isDir bool) bool {
	if len(ig.pats) == 0 {
		return false
	}
	abs := strings.HasPrefix(rel, "/")
	segs := strings.Split(strings.Trim(rel, "/"), "/")
	ignored := false
	for i := 1; i <= len(segs); i++ {
		dir := i < len(segs) || isDir
		if ig.one(segs[:i], abs, dir, true) {
			return false
		}
		ignored = ignored || ig.one(segs[:i], abs, dir, false)
	}
	return ignored
}

// Hides is Match, except a folder that may hold an exception is kept, so
// the browser can reach it.
func (ig Ignore) Hides(rel string, isDir bool) bool {
	return ig.Match(rel, isDir) && !(isDir && ig.mayHold(rel))
}

// mayHold reports whether an exception with a path could match something
// inside dir. Exceptions without a path (!name) don't count: they would
// keep every ignored folder open.
func (ig Ignore) mayHold(rel string) bool {
	abs := strings.HasPrefix(rel, "/")
	segs := strings.Split(strings.Trim(rel, "/"), "/")
	for _, p := range ig.pats {
		if p.neg && p.anchored && p.abs == abs && prefix(p.segs, segs) {
			return true
		}
	}
	return false
}

// prefix reports whether pat could match a path that starts with segs.
func prefix(pat, segs []string) bool {
	switch {
	case len(segs) == 0:
		return len(pat) > 0
	case len(pat) == 0:
		return false
	case pat[0] == "**":
		return true
	}
	ok, err := path.Match(pat[0], segs[0])
	return err == nil && ok && prefix(pat[1:], segs[1:])
}

func (ig Ignore) one(segs []string, abs, isDir, neg bool) bool {
	for _, p := range ig.pats {
		if p.neg != neg || (p.dirOnly && !isDir) {
			continue
		}
		if p.anchored {
			if p.abs == abs && match(p.segs, segs) {
				return true
			}
			continue
		}
		if match(p.segs, segs[len(segs)-1:]) {
			return true
		}
	}
	return false
}

func match(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if match(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], segs[0])
	return err == nil && ok && match(pat[1:], segs[1:])
}
