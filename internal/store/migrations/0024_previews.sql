-- Önizleme ortamı asıl ortamdan ayrıdır. Her yer için kendi kimliğiyle mühürlenir.
ALTER TABLE apps ADD COLUMN previews_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE apps ADD COLUMN preview_of TEXT NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN preview_branch TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX preview_branch_unique ON apps(preview_of, preview_branch) WHERE preview_of <> '';
