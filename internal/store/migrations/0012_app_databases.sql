-- Uygulama başına Postgres (K-171).
--
-- Uygulama başına en çok bir satır. Satır, veritabanı konteynerinden ÖNCE
-- yazılır: yarıda kalan kurulum buradan görülür ve aynı disk ile parolalarla
-- sürdürülür.
CREATE TABLE app_databases (
    app_id TEXT PRIMARY KEY REFERENCES apps(id),

    -- creating: kurulum sürüyor ya da yarıda kaldı.
    -- ready:    gerçek bir giriş başarılı oldu; gözetilir.
    -- deleting: silme sürüyor ya da yarıda kaldı.
    status TEXT NOT NULL CHECK (status IN ('creating', 'ready', 'deleting')),

    -- İmajın derlendiği Kadran commit'i (40 hane).
    source_commit TEXT NOT NULL CHECK (length(source_commit) = 40),

    -- Verinin durduğu diskin adı. Her kurulum yeni bir ad alır.
    data_volume TEXT NOT NULL,

    memory_bytes INTEGER NOT NULL,
    cpu_millis INTEGER NOT NULL,

    -- Ortam değişkeni adı -> kasayla mühürlü değer (K-123): parolalar ve
    -- DATABASE_URL. kadrand mühürleyebilir ama açamaz; konteyner yeniden
    -- kurulurken bu değerler olduğu gibi kullanılır.
    secrets_json TEXT NOT NULL,

    -- Unix nanosaniye, `apps` tablosundaki gibi.
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
