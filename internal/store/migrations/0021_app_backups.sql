-- Yedeklerin kendisi ayrılmış disklerde, doğrulama bilgisi sunucuda kalır.
ALTER TABLE apps ADD COLUMN daily_backup INTEGER NOT NULL DEFAULT 0 CHECK(daily_backup IN (0,1));
CREATE TABLE app_backups (
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('manual','daily','before-restore')),
    manifest TEXT NOT NULL,
    PRIMARY KEY(app_id,name)
) STRICT;
