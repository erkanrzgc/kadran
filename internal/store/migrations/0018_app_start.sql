ALTER TABLE apps ADD COLUMN start_seconds INTEGER NOT NULL DEFAULT 0
    CHECK (start_seconds = 0 OR start_seconds BETWEEN 30 AND 900);
ALTER TABLE apps ADD COLUMN stop_first INTEGER NOT NULL DEFAULT 0
    CHECK (stop_first IN (0, 1));
