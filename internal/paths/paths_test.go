package paths

import "testing"

func TestRoundTrip(t *testing.T) {
	m := Mapper{Home: "/home/u", Repo: "/home/u/.local/share/yurt"}
	cases := []struct {
		local string
		enc   bool
		repo  string
	}{
		{"/home/u/.bashrc", false, "bashrc.dot"},
		{"/home/u/.config/nvim/init.lua", false, "config.dot/nvim/init.lua"},
		{"/home/u/.config/git/.gitignore", false, "config.dot/git/gitignore.dot"},
		{"/home/u/.ssh/id_ed25519", true, "ssh.dot/id_ed25519.age"},
		{"/home/u/.netrc", true, "netrc.dot.age"},
		{"/etc/pacman.conf", false, "root/etc/pacman.conf"},
		{"/home/u/notes.txt", false, "notes.txt"},
	}
	for _, c := range cases {
		r, err := m.ToRepo(c.local, c.enc)
		if err != nil || r != c.repo {
			t.Errorf("ToRepo(%s) = %s, %v; want %s", c.local, r, err, c.repo)
			continue
		}
		l, enc, _, err := m.ToLocal(r)
		if err != nil || l != c.local || enc != c.enc {
			t.Errorf("ToLocal(%s) = %s %v %v", r, l, enc, err)
		}
	}
}

func TestRefuse(t *testing.T) {
	m := Mapper{Home: "/home/u", Repo: "/home/u/.local/share/yurt"}
	for _, p := range []string{"/home/u/graph.dot", "/home/u/x.age", "/home/u/root/x", "/home/u/.local/share/yurt/a", "/home/u/..x"} {
		if r, err := m.ToRepo(p, false); err == nil {
			t.Errorf("ToRepo(%s) = %s, want error", p, r)
		}
	}
}

func TestIgnore(t *testing.T) {
	ig := NewIgnore([]string{"*.log", ".cache/", ".config/nvim/lazy-lock.json", "/etc/shadow", "**/node_modules"})
	yes := []struct {
		p   string
		dir bool
	}{
		{"a/b/x.log", false}, {".cache", true}, {".cache/x/y", false},
		{".config/nvim/lazy-lock.json", false}, {"/etc/shadow", false}, {"p/node_modules/x", false},
	}
	for _, c := range yes {
		if !ig.Match(c.p, c.dir) {
			t.Errorf("%s should be ignored", c.p)
		}
	}
	no := []string{"a/b/x.txt", ".cachex", "x/.config/nvim/lazy-lock.json", "etc/shadow"}
	for _, p := range no {
		if ig.Match(p, false) {
			t.Errorf("%s should not be ignored", p)
		}
	}
}

func TestIgnoreExceptions(t *testing.T) {
	ig := NewIgnore([]string{
		".local/lib/python*/", "!.local/lib/python*/mypkg",
		".config/App/*", "!.config/App/keep.db",
		`.config/Some\ App`, ".config/service/[A-Z]*",
	})
	for _, c := range []struct {
		rel        string
		dir, match bool
		hides      bool
	}{
		{".local/lib/python3.12/site/x.py", false, true, true},
		{".local/lib/python3.12/mypkg/a.py", false, false, false},
		{".local/lib/python3.12/mypkg", true, false, false},
		{".local/lib/python3.12", true, true, false}, // kept: leads to mypkg
		{".config/App/keep.db", false, false, false},
		{".config/App/Cache", true, true, true},
		{".config/App", true, false, false},
		{".config/Some App", true, true, true},
		{".config/service/PATH", false, true, true},
		{".config/service/foo", true, false, false},
	} {
		if m, h := ig.Match(c.rel, c.dir), ig.Hides(c.rel, c.dir); m != c.match || h != c.hides {
			t.Errorf("%s: match %v hides %v", c.rel, m, h)
		}
	}
}

func TestNameExceptionKeepsFoldersHidden(t *testing.T) {
	ig := NewIgnore([]string{".cache/", "!keep.db"})
	if !ig.Hides(".cache", true) {
		t.Fatal("!keep.db opened .cache")
	}
	if ig.Match("x/keep.db", false) {
		t.Fatal("keep.db ignored")
	}
}
