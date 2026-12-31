-- Dockerfile'ı Kadran'ın yazdığı uygulamalar (K-209).
ALTER TABLE apps ADD COLUMN build_auto INTEGER NOT NULL DEFAULT 0 CHECK (build_auto IN (0, 1));
ALTER TABLE apps ADD COLUMN build_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN build_start TEXT NOT NULL DEFAULT '';
