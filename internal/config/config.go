// Package config reads the small config file: key = value lines (some
// under a [browser], [sync] or [templates] label), then an [ignore]
// section with one pattern per line.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config holds all settings.
type Config struct {
	// Computer is this computer's name; "" means the hostname.
	Computer   string
	Profiles   []string // empty: all files, "-" alone: no files
	Ignore     []string // gitignore-like patterns
	Hints      bool     // key hints on the bottom line
	TrustMtime bool     // sync skips files with the same time (and size)
	MtimeFrom  string   // same content, different times: copy from repo, local or none
	SearchMode string   // what / does in the browser: filter or search
	DiffMode   string   // changed lines: line (- and + lines) or word (one line)
	// TrustMtimeOverMB and TrustMtimeFor do the same for files over this
	// many MB (0: none) and with these extensions, lower case, no dot.
	TrustMtimeOverMB int
	TrustMtimeFor    []string
	// TrustMtimeForBinaries does the same for files that are not text:
	// programs, PDFs, images and the like, told by their first bytes.
	TrustMtimeForBinaries bool
	// TemplateMode is how repo files hold one computer's lines: block,
	// line or both.
	TemplateMode string
	// TemplateCopies is where this computer's version of each template
	// is kept: local, cache or disabled.
	TemplateCopies string
	// PassphraseCommand prints the key passphrase; empty asks the user.
	PassphraseCommand string
	// How the browser starts; za, zi and zh still toggle them.
	ShowAdded    bool
	ShowIgnored  bool
	ShowDotfiles bool
}

// Default settings.
func Default() Config {
	return Config{Hints: true, MtimeFrom: "repo", SearchMode: "filter", DiffMode: "line", ShowDotfiles: true,
		TemplateMode: "both", TemplateCopies: "local",
		TrustMtime: true, TrustMtimeOverMB: 5, TrustMtimeFor: []string{"pdf", "exe", "appimage"}, TrustMtimeForBinaries: true}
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
	bools := map[string]*bool{
		"trust_mtime": &c.TrustMtime, "trust_mtime_for_binaries": &c.TrustMtimeForBinaries,
		"hints": &c.Hints, "show_added": &c.ShowAdded,
		"show_ignored": &c.ShowIgnored, "show_dotfiles": &c.ShowDotfiles,
	}
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case line == "[ignore]":
			inIgnore = true
			continue
		case line == "[sync]" || line == "[browser]" || line == "[templates]":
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
		if b, ok := bools[k]; ok {
			if v != "true" && v != "false" {
				return c, bad(k)
			}
			*b = v == "true"
			continue
		}
		switch k {
		case "trust_mtime_over_mb":
			mb, err := strconv.Atoi(v)
			if err != nil || mb < 0 {
				return c, bad(k)
			}
			c.TrustMtimeOverMB = mb
		case "trust_mtime_for":
			c.TrustMtimeFor = nil
			for _, x := range strings.Fields(strings.ToLower(v)) {
				c.TrustMtimeFor = append(c.TrustMtimeFor, strings.TrimPrefix(x, "."))
			}
		case "profiles":
			c.Profiles = nil
			for _, name := range strings.Fields(v) {
				if v != "-" && !ValidName(name) {
					return c, bad("invalid profile " + name)
				}
				c.Profiles = append(c.Profiles, name)
			}
		case "computer":
			c.Computer = strings.ToLower(v)
			if c.Computer != "" && !ValidName(c.Computer) {
				return c, bad(k)
			}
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
		case "template_mode":
			if v != "block" && v != "line" && v != "both" {
				return c, bad(k)
			}
			c.TemplateMode = v
		case "template_copies":
			if v != "local" && v != "cache" && v != "disabled" {
				return c, bad(k)
			}
			c.TemplateCopies = v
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

// ValidName reports whether s can name a computer: lower case letters,
// digits, - and _, not starting with - or _.
func ValidName(s string) bool {
	if s == "" || s[0] == '-' || s[0] == '_' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// HostName is a hostname as a computer name: lower case, without the
// domain. "" for a missing, localhost or odd one.
func HostName(host string) string {
	h, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(host)), ".")
	if h == "localhost" || !ValidName(h) {
		return ""
	}
	return h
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
