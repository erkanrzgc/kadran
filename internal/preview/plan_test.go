package preview

import (
	"strings"
	"testing"
)

func TestMatchAndLabel(t *testing.T) {
	for pattern, ok := range map[string]bool{"feat/*": true, "feat/?": false, "feat/[ab]/*": true, "feat/a?b": false, "*": true} {
		if Match(pattern, "feat/a/b") != ok {
			t.Fatal(pattern)
		}
	}
	name := Label("blog", strings.Repeat("abc", 33), false)
	if len(name) != 63 || name[56] != '-' || Label("blog", "feat/A", false) != "blog-feat-a" {
		t.Fatal(name)
	}
}
