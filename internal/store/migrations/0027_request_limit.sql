-- Bir ziyaretçinin dakikada gönderebileceği istek (K-210); 0 sınır yok.
ALTER TABLE apps ADD COLUMN request_limit INTEGER NOT NULL DEFAULT 0
    CHECK (request_limit = 0 OR request_limit BETWEEN 30 AND 100000);
