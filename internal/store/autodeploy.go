package store

import (
	"context"
	"time"
)

type AutoDeploy struct {
	AppID, Host, Owner, Repo, CurrentBranch string
	Instance, Generation, RepoID            int64
	Enabled                                 bool
	Branch, SeenSHA, CheckError             string
	AttemptSHA, ReleaseID, Outcome, Detail  string
	CheckedAt, AttemptedAt                  int64
}

func (a AutoDeploy) Paused() bool { return a.Enabled && a.Branch != a.CurrentBranch }

const autoSelect = `
 SELECT app_id,git_host,git_owner,git_repo,git_branch,instance,generation,repo_id,enabled,branch,
        seen_sha,check_error,attempt_sha,release_id,outcome,detail,checked_at,attempted_at
 FROM auto_deploy JOIN apps ON apps.id=app_id`

func scanAuto(row scanner) (AutoDeploy, error) {
	var a AutoDeploy
	err := row.Scan(&a.AppID, &a.Host, &a.Owner, &a.Repo, &a.CurrentBranch, &a.Instance, &a.Generation, &a.RepoID,
		&a.Enabled, &a.Branch, &a.SeenSHA, &a.CheckError, &a.AttemptSHA, &a.ReleaseID, &a.Outcome, &a.Detail, &a.CheckedAt, &a.AttemptedAt)
	return a, err
}

func (s *Store) AutoDeploy(ctx context.Context, id string) (AutoDeploy, error) {
	return scanAuto(s.db.QueryRowContext(ctx, autoSelect+" WHERE app_id=?", id))
}

func (s *Store) AutoDeploys(ctx context.Context) ([]AutoDeploy, error) {
	rows, err := s.db.QueryContext(ctx, autoSelect+" ORDER BY app_id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AutoDeploy
	for rows.Next() {
		a, err := scanAuto(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Aşağıdaki yazılarda çağıran uygulama sırasını tutar.
func (s *Store) EnableAutoDeploy(ctx context.Context, id, branch, sha string, repoID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET enabled=1,branch=?,repo_id=?,generation=generation+1,
 seen_sha=?,checked_at=?,check_error='' WHERE app_id=?`, branch, repoID, sha, time.Now().UnixNano(), id)
	return err
}

func (s *Store) DisableAutoDeploy(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET enabled=0,repo_id=0,generation=generation+1,
 seen_sha='',check_error='' WHERE app_id=?`, id)
	return err
}

func (s *Store) AutoCheckFailed(ctx context.Context, id, detail string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET checked_at=?,check_error=? WHERE app_id=?`, time.Now().UnixNano(), detail, id)
	return err
}

// Uç ile deneme tek yazıda kaydedilir. Kesintiden sonra aynı uç yeniden denenmez.
func (s *Store) ObserveTip(ctx context.Context, id, sha string, attempt bool) error {
	now := time.Now().UnixNano()
	if !attempt {
		_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET seen_sha=?,checked_at=?,check_error='' WHERE app_id=?`, sha, now, id)
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET seen_sha=?,checked_at=?,check_error='',
 attempt_sha=?,release_id='',outcome='running',detail='',attempted_at=? WHERE app_id=?`, sha, now, sha, now, id)
	return err
}

func (s *Store) FinishAutoDeploy(ctx context.Context, id, outcome, detail string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auto_deploy SET outcome=?,detail=? WHERE app_id=? AND outcome='running'`, outcome, detail, id)
	return err
}
