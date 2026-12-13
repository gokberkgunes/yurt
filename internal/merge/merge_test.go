package merge

import (
	"strings"
	"testing"
)

func TestMerge(t *testing.T) {
	const base = "alias ll='ls -l'\nPS1='$ '\nexport EDITOR=vi\n"
	for _, c := range []struct {
		name, local, repo, want string
		conflicts               int
	}{
		{"nothing changed", base, base, base, 0},
		{"only local", "alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", base,
			"alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", 0},
		{"only repo", base, "alias ll='ls -l'\nPS1='$ '\nexport EDITOR=nvim\n",
			"alias ll='ls -l'\nPS1='$ '\nexport EDITOR=nvim\n", 0},
		{"far apart", "alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", "alias ll='ls -l'\nPS1='$ '\nexport EDITOR=nvim\n",
			"alias ll='ls -la'\nPS1='$ '\nexport EDITOR=nvim\n", 0},
		{"added at both ends", "# top\n" + base, base + "# bottom\n", "# top\n" + base + "# bottom\n", 0},
		{"same change on both", "alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", "alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n",
			"alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", 0},
		{"one side deletes a line far from the other's change", "PS1='$ '\nexport EDITOR=vi\n", "alias ll='ls -l'\nPS1='$ '\nexport EDITOR=nvim\n",
			"PS1='$ '\nexport EDITOR=nvim\n", 0},
		{"a deletion next to the other's change conflicts", "alias ll='ls -l'\nexport EDITOR=vi\n", "alias ll='ls -l'\nPS1='$ '\nexport EDITOR=nvim\n",
			"alias ll='ls -l'\n" + MarkLocal + "export EDITOR=vi\n" + MarkSplit + "PS1='$ '\nexport EDITOR=nvim\n" + MarkRepo, 1},
		{"same line differently", "alias ll='ls -l'\nPS1='%~ $ '\nexport EDITOR=vi\n", "alias ll='ls -l'\nPS1='> '\nexport EDITOR=vi\n",
			"alias ll='ls -l'\n" + MarkLocal + "PS1='%~ $ '\n" + MarkSplit + "PS1='> '\n" + MarkRepo + "export EDITOR=vi\n", 1},
		{"next lines conflict, as in Git", "alias ll='ls -la'\nPS1='$ '\nexport EDITOR=vi\n", "alias ll='ls -l'\nPS1='> '\nexport EDITOR=vi\n",
			MarkLocal + "alias ll='ls -la'\nPS1='$ '\n" + MarkSplit + "alias ll='ls -l'\nPS1='> '\n" + MarkRepo + "export EDITOR=vi\n", 1},
		{"both add at the end", base + "a\n", base + "b\n", base + MarkLocal + "a\n" + MarkSplit + "b\n" + MarkRepo, 1},
		{"local drops the last line break", strings.TrimSuffix(base, "\n"), base, strings.TrimSuffix(base, "\n"), 0},
		{"no last line break in a conflict", base + "a", base + "b", base + MarkLocal + "a\n" + MarkSplit + "b\n" + MarkRepo, 1},
		{"both emptied", "", "", "", 0},
		{"local emptied, repo changed", "", "x\n" + base, MarkLocal + MarkSplit + "x\n" + base + MarkRepo, 1},
	} {
		out, n := Merge([]byte(base), []byte(c.local), []byte(c.repo))
		if string(out) != c.want || n != c.conflicts {
			t.Errorf("%s: got %d conflicts\n%s\nwant %d\n%s", c.name, n, out, c.conflicts, c.want)
		}
	}
}

func TestMergeFromNothing(t *testing.T) {
	if out, n := Merge(nil, []byte("a\n"), nil); string(out) != "a\n" || n != 0 {
		t.Fatalf("%q %d", out, n)
	}
	if out, n := Merge(nil, []byte("a\n"), []byte("b\n")); n != 1 || !HasMarkers(out) {
		t.Fatalf("%q %d", out, n)
	}
}

// No line of either side is ever lost: every line of local and repo is in
// the result, merged or between markers, unless that side dropped it.
func TestMergeKeepsEveryEdit(t *testing.T) {
	base := "1\n2\n3\n4\n5\n6\n7\n8\n"
	local := "1\nL2\n3\n4\n5\n6\nL7\n8\n"
	repo := "0\n1\n2\n3\nR4\n5\n6\n7\n8\nR9\n"
	out, n := Merge([]byte(base), []byte(local), []byte(repo))
	if n != 0 || string(out) != "0\n1\nL2\n3\nR4\n5\n6\nL7\n8\nR9\n" {
		t.Fatalf("%d\n%s", n, out)
	}
}

func TestHasMarkers(t *testing.T) {
	if HasMarkers([]byte("Title\n=======\n")) {
		t.Fatal("a heading rule is not a conflict")
	}
	if !HasMarkers([]byte("a\n"+MarkLocal+"b\n")) || !HasMarkers([]byte(MarkRepo)) {
		t.Fatal("markers not found")
	}
}
