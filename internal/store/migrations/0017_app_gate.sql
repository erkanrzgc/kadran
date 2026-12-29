-- Uygulamanın önündeki Kadran parolasının SHA-256'sı (K-193); boşsa herkese açık.
ALTER TABLE apps ADD COLUMN gate TEXT NOT NULL DEFAULT ''
    CHECK (gate = '' OR (length(CAST(gate AS BLOB)) = 64 AND gate NOT GLOB '*[^0-9a-f]*'));
