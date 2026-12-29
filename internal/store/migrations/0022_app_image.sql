-- İmajdan kurulan uygulamalar (K-200). 0020 ve 0021 numaraları aynı sürümün
-- başka parçalarına ayrıldı; göçler ada göre sıralanır, boşluk sorun değildir.
ALTER TABLE apps ADD COLUMN image TEXT NOT NULL DEFAULT '' CHECK (length(image) <= 400);
ALTER TABLE apps ADD COLUMN image_user TEXT NOT NULL DEFAULT '' CHECK (length(image_user) <= 32);
ALTER TABLE releases ADD COLUMN image TEXT NOT NULL DEFAULT '' CHECK (length(image) <= 400);
