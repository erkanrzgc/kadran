ALTER TABLE apps ADD COLUMN sleep_after_minutes INTEGER NOT NULL DEFAULT 0
    CHECK (sleep_after_minutes = 0 OR (sleep_after_minutes BETWEEN 5 AND 10080 AND domain <> ''));
ALTER TABLE apps ADD COLUMN asleep_since INTEGER NOT NULL DEFAULT 0 CHECK (asleep_since >= 0);
