package bridge

import "github.com/erkanrzgc/kadran/desktop/internal/guard"

// GitLabStatus, sunucunun GitLab bağlantı durumu (K-215); anahtar dönmez.
func (b *Bridge) GitLabStatus(target string) (any, error) {
	t, err := guard.Target(target)
	if err != nil {
		return nil, err
	}
	return b.dispatch("gitlab.status", map[string]any{"target": t})
}
