-- Aynı adla yeniden yaratılan uygulamanın eski kuyruğunu ayırt eder.
CREATE TABLE auto_deploy (
    instance INTEGER PRIMARY KEY AUTOINCREMENT,
    app_id TEXT NOT NULL UNIQUE REFERENCES apps(id) ON DELETE CASCADE,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    branch TEXT NOT NULL DEFAULT '',
    repo_id INTEGER NOT NULL DEFAULT 0,
    generation INTEGER NOT NULL DEFAULT 0,
    seen_sha TEXT NOT NULL DEFAULT '',
    checked_at INTEGER NOT NULL DEFAULT 0,
    check_error TEXT NOT NULL DEFAULT '',
    attempt_sha TEXT NOT NULL DEFAULT '',
    release_id TEXT NOT NULL DEFAULT '',
    outcome TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT '',
    attempted_at INTEGER NOT NULL DEFAULT 0
) STRICT;

INSERT INTO auto_deploy(app_id) SELECT id FROM apps;
CREATE TRIGGER auto_deploy_create AFTER INSERT ON apps BEGIN
    INSERT INTO auto_deploy(app_id) VALUES (NEW.id);
END;

-- Dal geri alınsa bile eski yoklama geçersizdir.
CREATE TRIGGER auto_deploy_source AFTER UPDATE OF git_branch, git_host, git_owner, git_repo ON apps
WHEN OLD.git_branch <> NEW.git_branch OR OLD.git_host <> NEW.git_host
    OR OLD.git_owner <> NEW.git_owner OR OLD.git_repo <> NEW.git_repo
BEGIN
    UPDATE auto_deploy SET generation = generation + 1, seen_sha = '', check_error = '',
        repo_id = CASE WHEN OLD.git_host = NEW.git_host AND OLD.git_owner = NEW.git_owner AND OLD.git_repo = NEW.git_repo
                       THEN repo_id ELSE 0 END,
        enabled = enabled AND OLD.git_host = NEW.git_host AND OLD.git_owner = NEW.git_owner AND OLD.git_repo = NEW.git_repo
    WHERE app_id = NEW.id;
END;

-- Derleme sırasında süreç ölürse sürüm kimliği de kalır.
CREATE TRIGGER auto_deploy_release AFTER INSERT ON releases BEGIN
    UPDATE auto_deploy SET release_id = NEW.id
    WHERE app_id = NEW.app_id AND outcome = 'running' AND attempt_sha = NEW.commit_sha AND release_id = '';
END;
