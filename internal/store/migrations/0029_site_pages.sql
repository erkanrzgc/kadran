-- Bakım modu ve hata sayfası metinleri (K-220).
ALTER TABLE apps ADD COLUMN pages_json TEXT NOT NULL DEFAULT '{}';
