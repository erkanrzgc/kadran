package githost

import (
	"strings"
	"testing"
)

func TestRepoValid(t *testing.T) {
	for r, want := range map[Repo]bool{
		{GitHub, "ben", "app"}:                    true,
		{GitLab, "grup.x", "app-1"}:               true,
		{GitHub, "grup.x", "app"}:                 false, // GitHub sahibinde nokta olmaz
		{GitLab, "grup/alt", "app"}:               false,
		{GitLab, "..", "app"}:                     false,
		{GitLab, "a", ".."}:                       false,
		{GitLab, "a", strings.Repeat("a", 101)}:   false,
		{GitLab, "a%2F", "b"}:                     false,
		{"", "ben", "app"}:                        false,
		{"gitlab.com.evil.example", "ben", "app"}: false,
	} {
		if got := r.Valid(); got != want {
			t.Errorf("%+v: %v", r, got)
		}
	}
}
