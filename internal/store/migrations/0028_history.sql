-- Trafik ve kaynak geçmişi (K-218). Ziyaretçi adresi ve sayfa yolu tutulmaz.
CREATE TABLE traffic_hours (
    app_id TEXT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    hour_unix INTEGER NOT NULL CHECK (hour_unix > 0 AND hour_unix % 3600 = 0),
    requests INTEGER NOT NULL CHECK (requests >= 0),
    errors INTEGER NOT NULL CHECK (errors BETWEEN 0 AND requests),
    covered INTEGER NOT NULL CHECK (covered BETWEEN 1 AND 3600),
    PRIMARY KEY (app_id, hour_unix)
) STRICT;
-- Son sayılan saniye: kadrand yeniden başlayınca aynı saniye iki kez sayılmaz.
CREATE TABLE traffic_marks (
    app_id TEXT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    counted_unix INTEGER NOT NULL CHECK (counted_unix > 0)
) STRICT;
-- Ölçülemeyen alan NULL'dır, sıfır değil.
CREATE TABLE host_samples (
    at_unix INTEGER PRIMARY KEY CHECK (at_unix > 0),
    cpu_permille INTEGER CHECK (cpu_permille BETWEEN 0 AND 1000),
    memory_used INTEGER CHECK (memory_used >= 0),
    memory_total INTEGER CHECK (memory_total >= 0),
    disk_used INTEGER CHECK (disk_used >= 0),
    disk_total INTEGER CHECK (disk_total >= 0),
    rx_rate INTEGER CHECK (rx_rate >= 0),
    tx_rate INTEGER CHECK (tx_rate >= 0)
) STRICT;
