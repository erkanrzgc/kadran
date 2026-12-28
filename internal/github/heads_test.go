package github

import (
	"strings"
	"testing"
)

func TestFullLengthBranchWithHeadsPrefix(t *testing.T) {
	if !ValidBranch("heads/"+strings.Repeat("a", 255)) || ValidBranch("heads/"+strings.Repeat("a", 256)) {
		t.Fatal("branch length")
	}
}
