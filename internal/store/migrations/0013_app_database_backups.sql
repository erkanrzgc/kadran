-- Uygulama veritabanlarının yedekleri (K-171).
--
-- kadrand diski okuyamıyor; satırlar, yedek işinin diskte gördüğü dosyaların
-- son bildirimidir. Veritabanı kaydına değil uygulamaya bağlı: `db delete`
-- yedekleri silmez, yeniden kurulan veritabanı onlardan dönebilmeli.
CREATE TABLE app_database_backups (
    app_id TEXT NOT NULL REFERENCES apps(id),

    -- Yedeğin UTC anı, YYYYAAGGTSSDDSSZ. Dosya adı da budur; sözlük sırası
    -- zaman sırasıdır.
    name TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    sha256 TEXT NOT NULL CHECK (length(sha256) = 64),

    PRIMARY KEY (app_id, name)
) STRICT;
