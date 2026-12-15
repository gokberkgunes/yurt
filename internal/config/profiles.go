package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"yurt/internal/fsx"
	"yurt/internal/paths"
)

// Profiles is a snapshot of the shared .yurt rules and this machine's selection.
// The zero value keeps existing repositories unrestricted.
type Profiles struct {
	Names      []string
	Rules      map[string][]string
	Active     []string
	restricted bool
	include    paths.Ignore
	source     string
}

func (p Profiles) Empty() bool { return p.restricted && len(p.Active) == 0 }

func (p Profiles) Includes(rel string) bool {
	return !p.restricted || p.include.Match(rel, false)
}

func (p Profiles) SameSelection(other Profiles) bool {
	return p.restricted == other.restricted && slices.Equal(p.Active, other.Active) && p.source == other.source
}

func (p Profiles) Selection() string {
	if !p.restricted {
		return "all files"
	}
	if len(p.Active) == 0 {
		return "no files"
	}
	return strings.Join(p.Active, " ")
}

// ReadProfiles accepts local paths, not the encoded filenames in the repository.
func ReadProfiles(repo string, selected []string) (Profiles, error) {
	p := Profiles{Rules: make(map[string][]string), restricted: len(selected) > 0}
	if p.restricted && selected[0] != "-" {
		p.Active = slices.Clone(selected)
		slices.Sort(p.Active)
		p.Active = slices.Compact(p.Active)
	}
	path := filepath.Join(repo, ".yurt")
	data, err := profileFile(path)
	if err != nil {
		return p, err
	}
	p.source = string(data)
	sc := bufio.NewScanner(bytes.NewReader(data))
	section := ""
	for line := 1; sc.Scan(); line++ {
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
			section = strings.TrimSpace(s[1 : len(s)-1])
			if !ValidName(section) {
				return p, fmt.Errorf(".yurt line %d: invalid profile %q", line, section)
			}
			if _, found := p.Rules[section]; found {
				return p, fmt.Errorf(".yurt line %d: duplicate profile %q", line, section)
			}
			p.Names = append(p.Names, section)
			p.Rules[section] = nil
			continue
		}
		if section == "" {
			return p, fmt.Errorf(".yurt line %d: expected [profile]", line)
		}
		if !strings.HasPrefix(s, "~/") && !strings.HasPrefix(s, "/") {
			return p, fmt.Errorf(".yurt line %d: start paths with ~/ or /", line)
		}
		for _, part := range strings.Split(strings.TrimPrefix(s, "~/"), "/") {
			if _, err := filepath.Match(part, ""); err != nil || part == ".." || part == "." {
				return p, fmt.Errorf(".yurt line %d: invalid path %q", line, s)
			}
		}
		if s == "/" || s == "~/" {
			return p, fmt.Errorf(".yurt line %d: use /** or ~/** for all files", line)
		}
		p.Rules[section] = append(p.Rules[section], s)
	}
	if err := sc.Err(); err != nil {
		return p, fmt.Errorf(".yurt: %w", err)
	}
	var patterns []string
	for _, name := range p.Active {
		rules, ok := p.Rules[name]
		if !ok {
			return p, fmt.Errorf("unknown profile %q: check .yurt or profiles in yurt.conf", name)
		}
		patterns = append(patterns, rules...)
	}
	p.include = paths.NewIgnore(patterns)
	return p, nil
}

func profileFile(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", path)
	}
	return os.ReadFile(path)
}

// AddRules updates only the selected section and preserves comments.
func (p Profiles) AddRules(repo, name string, rules []string) error {
	existing, ok := p.Rules[name]
	if !ok {
		return fmt.Errorf("unknown profile %q", name)
	}
	path := filepath.Join(repo, ".yurt")
	data, err := profileFile(path)
	if err != nil {
		return err
	}
	if string(data) != p.source {
		return errors.New(".yurt changed, review profiles again")
	}
	lines := strings.Split(p.source, "\n")
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if len(l) < 2 || l[0] != '[' || l[len(l)-1] != ']' || strings.TrimSpace(l[1:len(l)-1]) != name {
			continue
		}
		var add []string
		for _, r := range rules {
			if strings.ContainsAny(r, "\r\n") || strings.TrimSpace(r) != r {
				return fmt.Errorf("cannot represent %q in .yurt", r)
			}
			if !slices.Contains(existing, r) && !slices.Contains(add, r) {
				add = append(add, r)
			}
		}
		if len(add) == 0 {
			return nil
		}
		lines = slices.Insert(lines, i+1, add...)
		return writeSettings(path, strings.Join(lines, "\n"))
	}
	return errors.New("profile section missing")
}

// SetProfiles changes only the local selection, even when [ignore] is present.
func SetProfiles(path string, names []string) error {
	if _, err := Load(path); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	setting := strings.TrimSpace("profiles = " + strings.Join(names, " "))
	lines := strings.Split(string(data), "\n")
	found, ignore := false, false
	for i, line := range lines {
		l := strings.TrimSpace(line)
		switch l {
		case "[ignore]":
			ignore = true
		case "[browser]", "[sync]", "[templates]":
			ignore = false
		}
		if key, _, ok := strings.Cut(l, "="); ok && !ignore && strings.TrimSpace(key) == "profiles" {
			lines[i] = setting
			found = true
		}
	}
	if !found {
		lines = append([]string{setting}, lines...)
	}
	return writeSettings(path, strings.Join(lines, "\n"))
}

func writeSettings(path, text string) error {
	mode := fs.FileMode(0600)
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&fs.ModeSymlink != 0 {
			path, err = filepath.EvalSymlinks(path)
			if err != nil {
				return err
			}
			st, err = os.Stat(path)
			if err != nil {
				return err
			}
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("%s must be a regular file", path)
		}
		mode = st.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return fsx.WriteAtomic(path, []byte(text), fsx.AtomicWriteOptions{Mode: &mode, CreateParents: true})
}
