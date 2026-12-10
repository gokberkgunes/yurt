package term

import "testing"

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"plain":        "plain",
		"a\tb":         "a    b",
		"\x1b[31mred":  "?[31mred",
		"c1 \u009b31m": "c1 ?31m",
		"del\x7f":      "del?",
		"ünïcode":      "ünïcode",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}
