// Package config reads the small config file: key = value lines (some
// under a [browser] or [sync] label), then an [ignore] section with one pattern per
// line.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Config holds all settings.
type Config struct {
	Ignore     []string // gitignore-like patterns
	Hints      bool     // key hints on the bottom line
	TrustMtime bool     // sync skips files with the same time (and size)
	MtimeFrom  string   // same content, different times: copy from repo, local or none
	SearchMode string   // what / does in the browser: filter or search
	DiffMode   string   // changed lines: line (- and + lines) or word (one line)
	// PassphraseCommand prints the key passphrase; empty asks the user.
	PassphraseCommand string
	// How the browser starts; za, zi and zh still toggle them.
	ShowAdded    bool
	ShowIgnored  bool
	ShowDotfiles bool
}

// Default settings.
func Default() Config {
	return Config{Hints: true, MtimeFrom: "repo", SearchMode: "filter", DiffMode: "line", ShowDotfiles: true}
}

// Load reads the config file. A missing file means defaults.
func Load(path string) (Config, error) {
	c := Default()
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	n, inIgnore := 0, false
	bad := func(what string) error { return fmt.Errorf("bad config line %d: %s", n, what) }
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case line == "[ignore]":
			inIgnore = true
			continue
		case line == "[sync]" || line == "[browser]":
			inIgnore = false
			continue
		case inIgnore: // before the [ check: a pattern may start with [a-z]
			p, ok := value(line)
			if !ok {
				return c, bad(line)
			}
			if p != "" {
				c.Ignore = append(c.Ignore, p)
			}
			continue
		case strings.HasPrefix(line, "["):
			return c, bad(line)
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return c, bad(line)
		}
		k = strings.TrimSpace(k)
		v, ok = value(v)
		if !ok {
			return c, bad(k)
		}
		switch k {
		case "trust_mtime", "hints", "show_added", "show_ignored", "show_dotfiles":
			if v != "true" && v != "false" {
				return c, bad(k)
			}
			*map[string]*bool{
				"trust_mtime": &c.TrustMtime, "hints": &c.Hints, "show_added": &c.ShowAdded,
				"show_ignored": &c.ShowIgnored, "show_dotfiles": &c.ShowDotfiles,
			}[k] = v == "true"
		case "mtime_from":
			if v != "repo" && v != "local" && v != "none" {
				return c, bad(k)
			}
			c.MtimeFrom = v
		case "diff_mode":
			if v != "line" && v != "word" {
				return c, bad(k)
			}
			c.DiffMode = v
		case "passphrase_command":
			c.PassphraseCommand = v
		case "search_mode":
			if v != "filter" && v != "search" {
				return c, bad(k)
			}
			c.SearchMode = v
		default:
			return c, bad(k)
		}
	}
	return c, sc.Err()
}

// value reads one value: "quoted", 'quoted' or bare.
func value(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return s, true
	}
	if len(s) < 2 || s[len(s)-1] != s[0] {
		return "", false
	}
	return s[1 : len(s)-1], true
}

// SetIgnore adds (on) or removes (off) a pattern in the [ignore]
// section, which is always last. A missing file is made.
func SetIgnore(path, pattern string, on bool) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return err
	}
	var out []string
	in := false
	for _, l := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		in = in || strings.TrimSpace(l) == "[ignore]"
		if p, _ := value(l); in && p == pattern {
			continue
		}
		out = append(out, l)
	}
	if on {
		if !in {
			out = append(out, "", "[ignore]")
		}
		out = append(out, pattern)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

// HasIgnore reports whether the exact pattern is in the list.
func (c Config) HasIgnore(pattern string) bool {
	for _, p := range c.Ignore {
		if p == pattern {
			return true
		}
	}
	return false
}
