-- Dağıtım öncesi ve sonrası komut (K-201); boş metin "komut yok" demektir.
ALTER TABLE apps ADD COLUMN pre_deploy TEXT NOT NULL DEFAULT '' CHECK (length(pre_deploy) <= 4096);
ALTER TABLE apps ADD COLUMN post_deploy TEXT NOT NULL DEFAULT '' CHECK (length(post_deploy) <= 4096);
