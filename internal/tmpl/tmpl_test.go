package tmpl

import (
	"math/rand"
	"os"
	"slices"
	"strings"
	"testing"
)

const blockSrc = `[main]
#yurt dell
font=14
#yurt desk
font=20
#yurt *
font=12
#yurt
size=1
`

func TestRenderBlock(t *testing.T) {
	for _, c := range []struct{ computer, want string }{
		{"dell", "[main]\nfont=14\nsize=1\n"},
		{"desk", "[main]\nfont=20\nsize=1\n"},
		{"lap", "[main]\nfont=12\nsize=1\n"},
		{"", "[main]\nfont=12\nsize=1\n"},
	} {
		if got := string(Render([]byte(blockSrc), c.computer, "both")); got != c.want {
			t.Errorf("%q: got %q, want %q", c.computer, got, c.want)
		}
	}
}

func TestRenderLine(t *testing.T) {
	src := "a\nfont=14  #yurt dell lap\nfont=20 #yurt desk\nfont=12\t#yurt *\nb #yurt desk\n"
	for _, c := range []struct{ computer, want string }{
		{"dell", "a\nfont=14\n"},
		{"lap", "a\nfont=14\n"},
		{"desk", "a\nfont=20\nb\n"},
		{"pc", "a\nfont=12\n"},
	} {
		if got := string(Render([]byte(src), c.computer, "both")); got != c.want {
			t.Errorf("%q: got %q, want %q", c.computer, got, c.want)
		}
	}
}

func TestModes(t *testing.T) {
	src := "#yurt desk\nx\n#yurt\ny #yurt desk\n"
	if got := string(Render([]byte(src), "dell", "block")); got != "y #yurt desk\n" {
		t.Errorf("block: %q", got)
	}
	if got := string(Render([]byte(src), "dell", "line")); got != "#yurt desk\nx\n#yurt\n" {
		t.Errorf("line: %q", got)
	}
	if got := string(Render([]byte(src), "dell", "both")); got != "" {
		t.Errorf("both: %q", got)
	}
}

func TestNotMarks(t *testing.T) {
	for _, s := range []string{
		"#yurtdell x\n",
		"a #yurt\n",
		"a #yurt Dell\n",
		"a#yurt dell\n",
		"# block: a \"#yurt dell\" line\n",
		"#yurt dell!\n",
		"map ${{x}} #yurt is fun.\n",
	} {
		if Has([]byte(s), "both") {
			t.Errorf("%q counts as a template", s)
		}
	}
	b, err := os.ReadFile("../../doc/yurt.conf")
	if err != nil || Has(b, "both") {
		t.Errorf("the default config has #yurt lines: %v", err)
	}
}

func fold(t *testing.T, src, local, computer string) string {
	t.Helper()
	out, err := Fold([]byte(src), []byte(local), computer, "both")
	if err != nil {
		t.Fatalf("fold %q: %v", local, err)
	}
	return string(out)
}

func TestFold(t *testing.T) {
	for _, c := range []struct{ name, src, local, want string }{
		{"no change", blockSrc, "[main]\nfont=14\nsize=1\n", blockSrc},
		{"shared line", blockSrc, "[top]\nfont=14\nsize=1\n",
			strings.Replace(blockSrc, "[main]", "[top]", 1)},
		{"own line", blockSrc, "[main]\nfont=16\nsize=1\n",
			strings.Replace(blockSrc, "font=14", "font=16", 1)},
		{"inside block", blockSrc, "[main]\nfont=16\nbold=16\nsize=1\n",
			strings.Replace(blockSrc, "font=14", "font=16\nbold=16", 1)},
		{"after block", "#yurt dell\na\nb\n#yurt\nc\n", "a\nb\nx\nc\n", "#yurt dell\na\nb\n#yurt\nx\nc\n"},
		{"between own lines", "#yurt dell\na\nb\n#yurt\nc\n", "a\nx\nb\nc\n", "#yurt dell\na\nx\nb\n#yurt\nc\n"},
		{"before block", blockSrc, "[main]\nx\nfont=14\nsize=1\n",
			strings.Replace(blockSrc, "[main]", "[main]\nx", 1)},
		{"top", blockSrc, "x\n[main]\nfont=14\nsize=1\n", "x\n" + blockSrc},
		{"end", blockSrc, "[main]\nfont=14\nsize=1\nx\n", blockSrc + "x\n"},
		{"drop own line", blockSrc, "[main]\nsize=1\n",
			strings.Replace(blockSrc, "font=14\n", "", 1)},
		{"tagged line", "a\nfont=14  #yurt dell\nfont=20 #yurt desk\n", "a\nfont=16\n",
			"a\nfont=16  #yurt dell\nfont=20 #yurt desk\n"},
		{"tagged and more", "font=14 #yurt dell\nb\n", "font=16\nbold=16\nb\n",
			"font=16 #yurt dell\nbold=16 #yurt dell\nb\n"},
		{"after tagged", "font=14 #yurt dell\nfont=20 #yurt desk\nb\n", "font=14\nx\nb\n",
			"font=14 #yurt dell\nfont=20 #yurt desk\nx\nb\n"},
		{"crlf tag", "a\r\nfont=14 #yurt dell\r\n", "a\r\nfont=16\r\n", "a\r\nfont=16 #yurt dell\r\n"},
		{"no newline", "#yurt dell\na\n#yurt desk\nb", "c", "#yurt dell\nc\n#yurt desk\nb"},
		{"open block", "x\n#yurt dell\na", "x\na\ny", "x\n#yurt dell\na\n#yurt\ny"},
		{"open block end", "x\n#yurt dell\na\n#yurt desk\nb\n", "x\na\n", "x\n#yurt dell\na\n#yurt desk\nb\n"},
		{"empty", "#yurt desk\nb\n#yurt\n", "x\n", "x\n#yurt desk\nb\n#yurt\n"},
		{"plain repo", "a\n", "b\n", "b\n"},
		{"new marks", "a\nfont=14\n", "a\n#yurt dell\nfont=14\n#yurt\n", "a\n#yurt dell\nfont=14\n#yurt\n"},
	} {
		if got := fold(t, c.src, c.local, "dell"); got != c.want {
			t.Errorf("%s: got\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
}

func TestFoldErrors(t *testing.T) {
	if _, err := Fold([]byte(blockSrc), []byte("#yurt dell\nx\n#yurt\n"), "dell", "both"); err != errMarks {
		t.Errorf("marks in both: %v", err)
	}
	// dell's only tagged line goes: the * line would show instead.
	src := "font=14 #yurt dell\nfont=12 #yurt *\n"
	if _, err := Fold([]byte(src), []byte(""), "dell", "both"); err != errFit {
		t.Errorf("unfit: %v", err)
	}
}

// Random edits: a fold either fails or renders back to the edit, and
// leaves lines naming desk alone.
func TestFoldRandom(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	pieces := []string{"a", "b", "c", "#yurt dell", "#yurt desk", "#yurt *", "#yurt", "d #yurt dell", "e #yurt desk", "f #yurt *"}
	words := []string{"a", "b", "x", "y", "z"}
	for n := 0; n < 3000; n++ {
		var src []string
		for i := rnd.Intn(10); i > 0; i-- {
			src = append(src, pieces[rnd.Intn(len(pieces))])
		}
		s := strings.Join(src, "\n") + "\n"
		ls, _ := split(string(Render([]byte(s), "dell", "both")))
		for i := rnd.Intn(4); i > 0; i-- {
			at := 0
			if len(ls) > 0 {
				at = rnd.Intn(len(ls) + 1)
			}
			switch w := words[rnd.Intn(len(words))]; {
			case rnd.Intn(3) == 0 && at < len(ls):
				ls = append(ls[:at], ls[at+1:]...)
			case rnd.Intn(2) == 0 && at < len(ls):
				ls[at] = w
			default:
				ls = append(ls[:at], append([]string{w}, ls[at:]...)...)
			}
		}
		local := strings.Join(ls, "\n")
		if len(ls) > 0 {
			local += "\n"
		}
		out, err := Fold([]byte(s), []byte(local), "dell", "both")
		if err != nil {
			continue
		}
		if got := string(Render(out, "dell", "both")); got != local {
			t.Fatalf("%q with %q: renders %q", s, local, got)
		}
		own := func(b string) []string {
			f := parse(b, "desk", "both")
			var o []string
			for _, l := range f.lines {
				names := l.names
				if l.kind == inside {
					names = f.lines[l.alt].names
				}
				if l.show && slices.Contains(names, "desk") {
					o = append(o, l.body)
				}
			}
			return o
		}
		if a, b := own(s), own(string(out)); strings.Join(a, "|") != strings.Join(b, "|") && Has([]byte(s), "both") {
			t.Fatalf("%q with %q: desk's lines %q became %q", s, local, a, b)
		}
	}
}

func TestProfileSections(t *testing.T) {
	src := []byte("top\n#yurt @terminal @science\nshell\n#yurt @hpc\ncluster\n#yurt desk\nlocal\n#yurt *\nother\n#yurt\nend\n")
	for _, tc := range []struct {
		computer string
		profiles []string
		want     string
	}{
		{"desk", []string{"hpc", "terminal", "science"}, "top\nshell\ncluster\nlocal\nend\n"},
		{"node", []string{"terminal"}, "top\nshell\nend\n"},
		{"node", nil, "top\nother\nend\n"},
	} {
		if got := string(Render(src, tc.computer, "both", tc.profiles...)); got != tc.want {
			t.Errorf("%q", got)
		}
	}
	for _, input := range []string{string(src), "top\nshell #yurt @terminal\nother #yurt *\nend\n"} {
		got, err := Fold([]byte(input), []byte("top\nedited\nend\n"), "node", "both", "terminal")
		if err != nil || string(got) != strings.Replace(input, "shell", "edited", 1) {
			t.Errorf("fold %s: %v", got, err)
		}
	}
}
