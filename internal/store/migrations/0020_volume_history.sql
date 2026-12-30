-- Hacim, uygulama silindiğinde bile diskte kalır. kadrand dizinleri
-- okuyamaz. Bağlanmış olabilecek adları uygulamadan bağımsız tutarız.
CREATE TABLE volume_history (
    app_id TEXT NOT NULL,
    name TEXT NOT NULL,
    PRIMARY KEY (app_id, name)
) WITHOUT ROWID;

INSERT OR IGNORE INTO volume_history
SELECT a.id, v.value ->> 'name'
FROM apps a, json_each(a.volumes_json) v
UNION
SELECT a.id, (p.value ->> 'Name') || '-' || (v.value ->> 'name')
FROM apps a, json_each(a.parts_json) p, json_each(p.value, '$.Volumes') v;
