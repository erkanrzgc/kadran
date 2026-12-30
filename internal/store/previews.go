package store

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"strconv"
)

type Previews struct {
	Branches, Domain string
	RepoID           int64
	Env              [3]map[string]string
}

func PreviewID(parent string, i int) string {
	return parent + "-pre" + strconv.Itoa(i+1)
}

// Yayına çıkan sürüm yeniden denenmez. Yarım kalan denemeden sonra
// etkinleşen sürüm de korunur: kullanıcı eski bir sürüme dönmüş olabilir.
func (s *Store) PreviewAlreadyHandled(ctx context.Context, rel Release) (bool, error) {
	var handled bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM deployments WHERE app_id = ? AND
		(release_id = ? OR (deactivated_at IS NULL AND activated_at > ?)))`,
		rel.AppID, rel.ID, rel.StartedAt.UnixNano()).Scan(&handled)
	return handled, err
}

// Yalnız yeni gelen değerleri mühürle. Eski değerler yer değiştiremez.
func (s *Store) SealPreviews(id string, p Previews, set map[string]string, remove []string) (Previews, error) {
	for i, env := range p.Env {
		sealed, err := s.sealEnv(PreviewID(id, i), set)
		if err != nil {
			return Previews{}, fmt.Errorf("could not seal preview environment: %w", err)
		}
		slot := App{Env: env}
		applyEnv(&slot, sealed, remove)
		p.Env[i] = slot.Env
	}
	return p, nil
}

type previewSource struct {
	parent App
	slot   int
}

// Yer dışarıdan ortam kabul etmez. parent, dal seçilirken okunan kayıt.
func (s *Store) CreatePreview(ctx context.Context, a App, i int, parent App) (App, error) {
	if i < 0 || i >= len(parent.Previews.Env) || a.ID != PreviewID(parent.ID, i) || parent.Previews.Branches == "" ||
		a.PreviewOf != parent.ID || a.GitBranch == parent.GitBranch || a.GitBranch != a.PreviewBranch || len(a.Env) != 0 {
		return App{}, fmt.Errorf("invalid preview slot %s", a.ID)
	}
	return s.insertApp(ctx, a, &previewSource{parent: parent, slot: i})
}

// Dal seçimini doğrulama, mühürlü ortamı okuma ve yeri açma aynı işlemdedir.
func (p previewSource) environment(ctx context.Context, tx *sql.Tx, a App) (map[string]string, error) {
	current, err := scanApp(tx.QueryRowContext(ctx, appSelect+" WHERE id = ?", a.PreviewOf))
	if err != nil {
		return nil, fmt.Errorf("could not read preview parent: %w", err)
	}
	want := p.parent
	if !current.CreatedAt.Equal(want.CreatedAt) || !current.UpdatedAt.Equal(want.UpdatedAt) ||
		current.GitBranch != want.GitBranch || current.Previews.Branches != want.Previews.Branches ||
		current.Previews.RepoID != want.Previews.RepoID || current.Previews.Domain != want.Previews.Domain ||
		!maps.Equal(current.Previews.Env[p.slot], want.Previews.Env[p.slot]) {
		return nil, fmt.Errorf("preview settings changed for %s", current.ID)
	}
	return sortedArgs(current.Previews.Env[p.slot]), nil
}
