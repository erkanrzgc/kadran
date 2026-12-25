-- Uygulama başına Redis (K-172). Tablolar, Postgres'inkilerle (0012, 0013)
-- sütun sütun aynıdır: ikisini de aynı kod okuyup yazıyor (store.Databases).
-- Ayrı durmaları, bir uygulamada ikisinin yan yana olabilmesi için.
CREATE TABLE app_redis (
    app_id TEXT PRIMARY KEY REFERENCES apps(id),
    status TEXT NOT NULL CHECK (status IN ('creating', 'ready', 'deleting')),
    source_commit TEXT NOT NULL CHECK (length(source_commit) = 40),
    data_volume TEXT NOT NULL,
    memory_bytes INTEGER NOT NULL,
    cpu_millis INTEGER NOT NULL,
    -- Mühürlü parolalar ve REDIS_URL.
    secrets_json TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE app_redis_backups (
    app_id TEXT NOT NULL REFERENCES apps(id),
    name TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    sha256 TEXT NOT NULL CHECK (length(sha256) = 64),
    PRIMARY KEY (app_id, name)
) STRICT;
