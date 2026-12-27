#!/usr/bin/env bash
# deploy/postgres imajını, yürütücünün konteynere verdiği kısıtlarla sınar
# (K-171): kurulum, giriş, kapanış ve yarıda kesilen kurulumdan dönüş.
#
# Kullanım: bash scripts/check-postgres-image.sh [bağlam-dizini]
# Yalnız kendi etiketini taşıyan konteyner, disk ve ağları siler.
set -Eeuo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash konteyner yollarını çevirmesin

repo="$(cd "$(dirname "$0")/.." && pwd)"
context="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
if command -v cygpath >/dev/null; then
    context="$(cygpath -m "$context")"
    repo="$(cygpath -m "$repo")"
fi

readonly NAME="kadran-pgcheck-$$"
readonly LABEL="kadran.pgcheck=$NAME"
readonly MOUNT=/var/lib/postgresql
# internal/dockerdrv/container.go ile aynı kısıtlar; bellek ve CPU, `db create`
# varsayılanları.
readonly LIMITS=(--cap-drop ALL --security-opt no-new-privileges:true
    --pids-limit 512 --memory 256m --cpus 0.5 --restart no)
readonly KILL_AFTER=(0.2 0.5 1 1.5 2.5 4)

secret() { od -An -N16 -tx1 /dev/urandom | tr -d ' \n'; }
admin_password="$(secret)"
app_password="$(secret)"
token="$(secret)"
work="$(mktemp -d)"
failed=0

ok() { echo "  ✓ $*"; }
bad() {
    echo "  ✗ $*"
    failed=1
}

cleanup() {
    docker ps -aq --filter "label=$LABEL" | xargs -r docker rm -f >/dev/null 2>&1 || true
    docker volume ls -q --filter "label=$LABEL" | xargs -r docker volume rm >/dev/null 2>&1 || true
    docker network ls -q --filter "label=$LABEL" | xargs -r docker network rm >/dev/null 2>&1 || true
    docker image rm "$NAME" >/dev/null 2>&1 || true
    rm -rf "${work:?}"
}
trap cleanup EXIT

# start <ad> [tür]: sunucuyu kendi diski ve ağıyla başlatır (varsa aynılarını
# kullanır). Yalnız `ana` bu makinenin yerel adresinde port açar: yoklama testi
# dışarıdan bağlanıyor.
start() {
    local publish=()
    [[ "$1" != ana ]] || publish=(-p 127.0.0.1::5432)
    docker volume create --label "$LABEL" "$NAME-$1" >/dev/null
    docker network inspect "$NAME-$1" >/dev/null 2>&1 ||
        docker network create --label "$LABEL" "$NAME-$1" >/dev/null
    docker run -d --name "$NAME-$1" --label "$LABEL" "${LIMITS[@]}" \
        --network "$NAME-$1" --network-alias db -v "$NAME-$1:$MOUNT" \
        ${publish[@]+"${publish[@]}"} -e "KADRAN_DB_MODE=${2-server}" -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" \
        -e "KADRAN_DB_APP_PASSWORD=$app_password" "$NAME" >/dev/null
}

# login <ad>: iş konteyneri; gerçek giriş başarılıysa iş değerini yazar.
login() {
    docker run --rm --label "$LABEL" "${LIMITS[@]}" --network "$NAME-$1" \
        -e KADRAN_DB_MODE=check -e "KADRAN_DB_APP_PASSWORD=$app_password" \
        -e "KADRAN_DB_JOB_TOKEN=$token" "$NAME" 2>"$work/$1.err" | tail -n 1
}

# query <ad> <sql> [parola]
query() {
    docker exec -e "PGPASSWORD=${3-$app_password}" "$NAME-$1" \
        psql -X -w -Atq -h 127.0.0.1 -U app -d app -c "$2" 2>&1
}

# kill_during_setup <ad> <saniye>: kurulumu keser, aşamayı yazar, yeniden başlatır.
kill_during_setup() {
    start "$1"
    sleep "$2"
    docker kill -s KILL "$NAME-$1" >/dev/null
    docker rm "$NAME-$1" >/dev/null
    docker run --rm --label "$LABEL" --entrypoint sh -v "$NAME-$1:$MOUNT" "$NAME" -c \
        "if [ -d $MOUNT/data ]; then echo bitmis; elif [ -d $MOUNT/setup.tmp ]; then echo yarim; else echo bos; fi" \
        >"$work/$1.stage"
    start "$1"
    [[ "$(login "$1")" == "$token" ]] || return 1
    [[ "$(query "$1" 'CREATE TABLE t(x int); INSERT INTO t VALUES (7); SELECT x FROM t')" == 7 ]] || return 1
    docker exec "$NAME-$1" test ! -e "$MOUNT/setup.tmp"
}

echo "== İmaj"
docker build -q -t "$NAME" -f "$context/deploy/postgres/Dockerfile" "$context" >/dev/null
config="$(docker image inspect "$NAME" --format '{{.Config.User}} {{.Config.StopSignal}} {{json .Config.Volumes}}')"
[[ "$config" == "999 SIGINT {\"$MOUNT\":{}}" ]] && ok "$config" || bad "imaj ayarı beklenmedik: $config"

echo "== Kurulum ve giriş"
start ana
[[ "$(login ana)" == "$token" ]] && ok "uygulama rolü db adından girdi" ||
    bad "giriş başarısız: $(cat "$work/ana.err") $(docker logs "$NAME-ana" 2>&1 | tail -5)"
[[ "$(query ana 'SELECT rolsuper OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname = current_user')" == f ]] &&
    ok "uygulama rolü yönetici değil" || bad "uygulama rolünün fazla yetkisi var"
[[ "$(query ana 'SELECT 1' yanlis)" == *"password authentication failed"* ]] &&
    ok "yanlış parola reddedildi" || bad "yanlış parola reddedilmedi"
[[ "$(query ana 'SELECT 1' '')" == *"no password supplied"* ]] &&
    ok "parolasız bağlantı reddedildi" || bad "parolasız bağlantı reddedilmedi"
[[ "$(docker exec "$NAME-ana" sed -n 's/^CapEff:\t//p' /proc/1/status)" == 0000000000000000 ]] &&
    ok "etkin yetenek yok" || bad "konteynerin yeteneği var"
[[ "$(docker inspect "$NAME-ana" --format '{{len .Mounts}}')" == 1 ]] &&
    ok "adsız disk yok" || bad "konteyner fazladan disk açtı"
if { docker logs "$NAME-ana"; docker exec "$NAME-ana" cat /proc/1/environ; } 2>&1 |
    grep -aqe "$admin_password" -e "$app_password"; then
    bad "parola günlükte ya da Postgres'in ortamında"
else
    ok "parola günlükte ve Postgres'in ortamında yok"
fi

# probe [doldur]: kadrand'ın sağlık yoklamasını gerçek sunucuya karşı koşar.
# Testin koştuğu çıktıdan aranıyor: atlanan test de "ok" yazar.
probe() {
    KADRAN_PG_ADDR="$(docker port "$NAME-ana" 5432/tcp | head -n 1)" KADRAN_PG_FILL="${1-}" \
        go test -C "$repo" -count=1 -v -run '^TestProbeRealPostgres$' ./internal/dbsetup/ >"$work/probe" 2>&1 &&
        grep -q '^--- PASS: TestProbeRealPostgres' "$work/probe"
}
echo "== Sağlık yoklaması"
before="$(docker logs "$NAME-ana" 2>&1 | wc -l)"
probe && ok "yirmi yoklama parola sorusu aldı" || bad "yoklama: $(tail -n 5 "$work/probe")"
after="$(docker logs "$NAME-ana" 2>&1 | wc -l)"
[[ "$before" == "$after" ]] && ok "yoklama günlüğe satır yazmadı" ||
    bad "yoklama günlüğe $((after - before)) satır yazdı"
probe doldur && ok "bağlantı sınırı dolunca da yaşıyor sayıldı" || bad "dolu sınır: $(tail -n 5 "$work/probe")"

echo "== Bağlı istemci varken kapanış"
query ana 'CREATE TABLE kalici(x int); INSERT INTO kalici VALUES (42)' >/dev/null
query ana 'SELECT pg_sleep(300)' >/dev/null 2>&1 &
sleep 1
[[ "$(query ana "SELECT count(*) FROM pg_stat_activity WHERE query LIKE 'SELECT pg_sleep%'")" == 1 ]] ||
    bad "istemci bağlı değil, kapanış ölçülmedi"
# Son satırlara bakılır: kurulumun geçici sunucusu da aynı satırı yazıyor. `grep -q` erken
# çıkınca pipefail altında `docker logs` SIGPIPE ile düşüyordu.
SECONDS=0
docker stop -t 30 "$NAME-ana" >/dev/null
took=$SECONDS
wait || true
code="$(docker inspect "$NAME-ana" --format '{{.State.ExitCode}}')"
if [[ "$code" == 0 && $took -lt 15 ]] && docker logs "$NAME-ana" 2>&1 | tail -n 5 | grep "database system is shut down" >/dev/null; then
    ok "düzgün kapandı ($took sn)"
else
    bad "düzgün kapanmadı (çıkış $code, $took sn)"
fi
docker start "$NAME-ana" >/dev/null
[[ "$(login ana)" == "$token" && "$(query ana 'SELECT x FROM kalici')" == 42 ]] &&
    ok "yeniden başlayınca veri yerinde" || bad "veri kayboldu"
docker stop -t 30 "$NAME-ana" >/dev/null
docker rm "$NAME-ana" >/dev/null

echo "== Kaybolan konteyner yeniden kurulunca"
start ana existing
[[ "$(login ana)" == "$token" && "$(query ana 'SELECT x FROM kalici')" == 42 ]] &&
    ok "aynı diskle veri yerinde" || bad "veri kayboldu"
docker rm -f "$NAME-ana" >/dev/null
start bos existing
code="$(docker wait "$NAME-bos")"
[[ "$code" == 1 ]] && docker logs "$NAME-bos" 2>&1 | grep "data directory is missing" >/dev/null &&
    ok "disk boşsa yeni veritabanı kurulmadı" || bad "boş diskte çıkış $code"

# backup <ad> <yedek-adı> [docker seçenekleri]: yedek işi, kendi diskiyle.
backup() {
    local db="$1" name="$2"
    shift 2
    docker run --name "$NAME-is-$name" --label "$LABEL" "${LIMITS[@]}" --network "$NAME-$db" \
        -v "$NAME-dump:$MOUNT" -e KADRAN_DB_MODE=backup -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" \
        -e "KADRAN_DB_JOB_TOKEN=$token" -e "KADRAN_DB_BACKUP_NAME=$name" "$@" "$NAME" 2>"$work/backup.err"
}
on_dump() {
    docker run --rm --label "$LABEL" --entrypoint bash -v "$NAME-dump:$MOUNT" -w "$MOUNT" "$NAME" -c "$1"
}
dumps() { on_dump 'ls | grep "\.dump$" | tr "\n" " "' || true; }
finished() { [[ "$(tail -n 1 <<<"$1")" == "$token" ]]; }

echo "== Yedek"
start yedek
[[ "$(login yedek)" == "$token" ]] || bad "giriş başarısız, yedek ölçülmedi"
docker volume create --label "$LABEL" "$NAME-dump" >/dev/null
query yedek "CREATE TABLE y AS SELECT g AS x, md5(g::text) AS m FROM generate_series(1, 300000) g" >/dev/null
out="$(backup yedek 20260101T000000Z || true)"
line="$(sed -n "s/^$token 20260101T000000Z //p" <<<"$out")"
real="$(on_dump 'stat -c %s 20260101T000000Z.dump; sha256sum <20260101T000000Z.dump | cut -d " " -f 1' | paste -sd ' ')"
finished "$out" && [[ -n "$line" && "$line" == "$real" ]] && ok "alındı, bildirilen boyut ve özet dosyanınki" ||
    bad "yedek: '$line' / '$real' $(tail -n 3 "$work/backup.err")"
rows="$(on_dump 'pg_restore -a -t y -f - 20260101T000000Z.dump | grep -cE "^[0-9]+.[0-9a-f]{32}$"')"
[[ "$rows" == 300000 ]] && ok "dökümde bütün satırlar var" || bad "dökümde $rows satır"
out="$(backup yedek 20260101T000000Z --name "$NAME-is-ayni" || true)"
finished "$out" && bad "aynı adın üstüne yazdı" || ok "aynı ad reddedildi"
out="$(backup yedek ../kotu --name "$NAME-is-kotu" || true)"
finished "$out" && bad "bozuk ad kabul edildi" || ok "bozuk ad reddedildi"

# Yarıda kesilen yedek: geçici dosya görülene kadar bekle, sonra öldür.
backup yedek 20260102T000000Z >/dev/null 2>&1 &
half=""
for _ in $(seq 100); do
    half="$(docker exec "$NAME-is-20260102T000000Z" sh -c "ls $MOUNT/*.dump.tmp" 2>/dev/null || true)"
    [[ -z "$half" ]] || break
done
docker kill -s KILL "$NAME-is-20260102T000000Z" >/dev/null 2>&1 || true
wait || true
if [[ -z "$half" || "$(on_dump 'ls')" != *.tmp* ]]; then
    bad "kesme dökümün ortasına denk gelmedi, ölçüm geçersiz"
elif [[ "$(dumps)" == "20260101T000000Z.dump " ]]; then
    ok "yarıda ölen yedek listede yok, eskisi duruyor"
else
    bad "kesilen yedekten sonra: $(dumps)"
fi

# Disk dolunca: 1 MB'lık diske sığmaz (pgdump yerine tmpfs).
out="$(docker run --rm --label "$LABEL" "${LIMITS[@]}" --network "$NAME-yedek" \
    --tmpfs "$MOUNT:size=1m,uid=999,gid=999" -e KADRAN_DB_MODE=backup \
    -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" -e "KADRAN_DB_JOB_TOKEN=$token" \
    -e KADRAN_DB_BACKUP_NAME=20260103T000000Z "$NAME" 2>"$work/backup.err" || true)"
! finished "$out" && grep -qi "no space left" "$work/backup.err" && ok "dolu diskte başarısız" ||
    bad "dolu disk: '$out' $(tail -n 2 "$work/backup.err")"

# Aynı durum kalıcı diskte: yarım dosya geride kalmamalı.
out="$(backup yedek 20260103T000000Z --name "$NAME-is-sinir" --ulimit fsize=1000000 || true)"
! finished "$out" && [[ "$(on_dump 'ls')" != *.tmp* && "$(dumps)" == "20260101T000000Z.dump " ]] &&
    ok "başarısız yedek yarım dosya bırakmadı" || bad "başarısız yedekten sonra: $(on_dump 'ls' | tr '\n' ' ')"

query yedek 'TRUNCATE y' >/dev/null
for day in 3 4 5 6 7 8; do backup yedek "2026010${day}T000000Z" >/dev/null || bad "$day. yedek alınamadı"; done
[[ "$(dumps | wc -w)" == 7 && "$(on_dump 'ls')" != *.tmp* ]] && ok "yedi yedek duruyor, yarım dosya temizlendi" ||
    bad "yedi yedek beklenirken: $(on_dump 'ls' | tr '\n' ' ')"
on_dump ': >20260105T000000Z.sha256; : >20200101T000000Z.sha256' # bozuk ve sahipsiz özet
docker stop -t 30 "$NAME-yedek" >/dev/null
before="$(dumps)"
out="$(backup yedek 20260109T000000Z || true)"
! finished "$out" && [[ "$(dumps)" == "$before" ]] && ok "veritabanı kapalıyken başarısız, hiçbiri silinmedi" ||
    bad "kapalı veritabanı: $(dumps)"
docker start "$NAME-yedek" >/dev/null
[[ "$(login yedek)" == "$token" ]] || bad "veritabanı yeniden kalkmadı"
# Saati geri alınmış sunucu: yeni yedeğin adı en eskisi.
out="$(backup yedek 20250101T000000Z || true)"
left="$(dumps)"
finished "$out" && [[ "$left" == 20250101* && "$left" != *20260101* && "$(wc -w <<<"$left")" == 7 ]] &&
    [[ "$(grep -cE "^$token [0-9TZ]+ [0-9]+ [0-9a-f]{64}$" <<<"$out")" == 7 && "$(on_dump 'ls | grep -c sha256')" == 7 ]] &&
    ok "sekizincide yalnız en eskisi gitti, yenisi asla" || bad "budama: $left"
# Kesilmiş döküm: betiğin güvendiği denetim onu gerçekten yakalıyor mu?
verdict="$(on_dump 'f=20250101T000000Z.dump; pg_restore -f /dev/null $f && echo tam
    head -c $(($(stat -c %s $f) - 20)) $f >/tmp/k && { pg_restore -f /dev/null /tmp/k 2>/dev/null || echo kesik; }' | paste -sd ' ')"
[[ "$verdict" == "tam kesik" ]] && ok "tam döküm okundu, kesiği reddedildi" || bad "kesik döküm denetimi: '$verdict'"
docker rm -f "$NAME-yedek" >/dev/null

# job_opts <tür> [ad] [özet]: geri yükleme işlerinin seçenekleri, JOB dizisine.
job_opts() {
    JOB=(--label "$LABEL" "${LIMITS[@]}" --network "$NAME-geri" -v "$NAME-dump:$MOUNT:ro"
        -e "KADRAN_DB_MODE=$1" -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password"
        -e "KADRAN_DB_APP_PASSWORD=$app_password" -e "KADRAN_DB_JOB_TOKEN=$token"
        -e "KADRAN_DB_BACKUP_NAME=${2-}" -e "KADRAN_DB_BACKUP_SHA256=${3-}" "$NAME")
}
job() {
    job_opts "$@"
    docker run --rm "${JOB[@]}" 2>"$work/job.err" || true
}
job_error() { tail -n 3 "$work/job.err"; }
# as_admin <veritabanı> <sql>
as_admin() {
    docker exec -e "PGPASSWORD=$admin_password" "$NAME-geri" \
        psql -X -w -Atq -h 127.0.0.1 -U kadran_admin -d "$1" -c "$2" 2>&1
}
digest() { query geri "SELECT md5(string_agg(x || m, ',' ORDER BY x)) FROM y"; }
databases() { as_admin postgres "SELECT string_agg(datname, ' ' ORDER BY datname) FROM pg_database WHERE datname LIKE 'app%'"; }

echo "== Geri yükleme"
start geri
[[ "$(login geri)" == "$token" ]] || bad "giriş başarısız, geri yükleme ölçülmedi"
# Sıradan bir uygulamanın kullandıkları. h: yedekteki kod hangi rolle çalışıyor?
# Süper kullanıcıysa yükleme düşer.
made="$(query geri "CREATE EXTENSION pgcrypto; COMMENT ON EXTENSION pgcrypto IS 'uygulamanin notu';
    CREATE TABLE y AS SELECT g AS x, md5(g::text) AS m FROM generate_series(1, 200000) g; CREATE INDEX ON y (m);
    CREATE MATERIALIZED VIEW mv AS SELECT count(*) AS n FROM y;
    CREATE TABLE kimlik (id int GENERATED ALWAYS AS IDENTITY PRIMARY KEY, ad text UNIQUE);
    CREATE TABLE cocuk (k int REFERENCES kimlik); INSERT INTO kimlik (ad) VALUES ('a'); INSERT INTO cocuk VALUES (1);
    ALTER TABLE kimlik ENABLE ROW LEVEL SECURITY; CREATE POLICY herkes ON kimlik USING (true);
    CREATE SCHEMA ayri; CREATE TYPE ayri.renk AS ENUM ('al'); CREATE TABLE ayri.r (c ayri.renk);
    CREATE PUBLICATION yayin FOR TABLE kimlik; SELECT lo_from_bytea(0, 'buyuk') > 0;
    ALTER DEFAULT PRIVILEGES GRANT SELECT ON TABLES TO PUBLIC;
    CREATE FUNCTION denet(int) RETURNS bool LANGUAGE plpgsql AS \$\$ BEGIN
        IF (SELECT rolsuper FROM pg_roles WHERE rolname = current_user) THEN RAISE EXCEPTION 'YONETICI'; END IF;
        RETURN true; END \$\$;
    CREATE TABLE h (x int CHECK (denet(x))); INSERT INTO h VALUES (1)")"
[[ "$made" != *ERROR* ]] || bad "örnek veritabanı kurulamadı: $made"
old="$(digest)"
name=20270101T000000Z
sum="$(backup geri "$name" | sed -n "s/^$token $name [0-9]* //p")"
query geri "DELETE FROM y WHERE x > 1000; CREATE TABLE sonradan (x int); ALTER ROLE app SET default_transaction_read_only = on" >/dev/null
new="$(digest)"
[[ ${#old} == 32 && ${#new} == 32 && "$old" != "$new" && ${#sum} == 64 ]] || bad "ölçüm hazırlanamadı: $old $new $sum"

out="$(job load "$name" "$(printf '0%.0s' {1..64})")"
! finished "$out" && grep -q "checksum" "$work/job.err" && [[ "$(databases)" == app ]] &&
    ok "özeti tutmayan yedek reddedildi" || bad "yanlış özet: $(job_error)"
on_dump "head -c \$((\$(stat -c %s $name.dump) / 2)) $name.dump >20270102T000000Z.dump"
broken="$(on_dump 'sha256sum <20270102T000000Z.dump | cut -d " " -f 1')"
out="$(job load 20270102T000000Z "$broken")"
on_dump 'rm 20270102T000000Z.dump'
! finished "$out" && [[ "$(digest)" == "$new" ]] &&
    ok "yarısı eksik yedek yüklenmedi, veri aynı" || bad "yarım yedek: $(databases) $(job_error)"
out="$(job discard)"
finished "$out" && [[ "$(databases)" == app ]] && ok "yarım yükleme silindi" || bad "silinmedi: $(databases) $(job_error)"
out="$(job swap)"
! finished "$out" && [[ "$out" == *"$token unchanged"* && "$(digest)" == "$new" ]] &&
    ok "yüklenen veri yokken değiştirme reddedildi" || bad "boş değiştirme: $out"

job_opts load "$name" "$sum"
docker run -d --name "$NAME-oldur" "${JOB[@]}" >/dev/null
end=$((SECONDS + 60))
until [[ "$(databases)" == *app_new* ]] || ((SECONDS > end)); do :; done
if docker kill -s KILL "$NAME-oldur" >/dev/null 2>&1; then
    [[ "$(databases)" == "app app_new" && "$(digest)" == "$new" ]] &&
        ok "yüklemenin ortasında öldürüldü, veri aynı" || bad "yarıda ölünce: $(databases)"
else
    bad "yüklemenin ortası yakalanamadı, ölçüm geçersiz"
fi
docker rm -f "$NAME-oldur" >/dev/null

out="$(job load "$name" "$sum")"
finished "$out" && [[ "$(digest)" == "$new" ]] && ok "yüklendi, çalışan veriye dokunulmadı" || bad "yükleme: $(job_error)"
as_admin postgres 'ALTER ROLE app RESET default_transaction_read_only' >/dev/null
# Hiç durmadan yeniden bağlanan uygulama.
docker exec -d -e "PGPASSWORD=$app_password" "$NAME-geri" bash -c \
    'while [ ! -e /tmp/dur ]; do psql -X -w -q -h 127.0.0.1 -U app -d app -c "SELECT pg_sleep(1)" >/dev/null 2>&1; done'
out="$(job swap)"
docker exec "$NAME-geri" touch /tmp/dur
if finished "$out" && [[ "$(digest)" == "$old" && "$(databases)" == "app app_old" ]]; then
    ok "bağlı uygulamayla geri yüklendi, özet aynı"
else
    bad "değiştirme: $(databases) $(job_error)"
fi
[[ "$(query geri "SELECT to_regclass('sonradan') IS NULL")" == t ]] &&
    ok "yedekten sonra açılan tablo yok" || bad "yedekten sonra açılan tablo kaldı"
[[ "$(as_admin app_old 'SELECT count(*) FROM y')" == 1000 ]] && ok "eski veri app_old'da" || bad "eski veri yok"
[[ "$(query geri "INSERT INTO h VALUES (2); SELECT count(*) FROM h")" == 2 &&
    "$(query geri "SELECT datdba::regrole FROM pg_database WHERE datname = 'app'")" == app ]] &&
    ok "yedekteki kod uygulama rolüyle çalıştı" || bad "sahiplik beklenmedik"
[[ "$(query geri "SELECT (SELECT n FROM mv) || ' ' || (SELECT count(*) FROM pg_largeobject_metadata) || ' ' ||
    (SELECT count(*) FROM pg_publication_tables) || ' ' || (SELECT count(*) FROM pg_policies)")" == "200000 1 1 1" ]] &&
    ok "görünüm, büyük nesne, yayın ve satır kuralı yerinde" || bad "eksik nesne var"
# Kontrol: aynı yedek yönetici olarak yüklenseydi kodu yönetici çalıştırırdı.
as_admin postgres 'CREATE DATABASE kontrol TEMPLATE template0' >/dev/null
control="$(docker run --rm --label "$LABEL" --network "$NAME-geri" --entrypoint pg_restore -v "$NAME-dump:$MOUNT:ro" \
    -e "PGPASSWORD=$admin_password" "$NAME" -h db -U kadran_admin -d kontrol "$MOUNT/$name.dump" 2>&1 || true)"
[[ "$control" == *YONETICI* ]] && ok "kontrol: yönetici olarak yüklenince kod yakalandı" ||
    bad "kontrol çalışmadı, rol ölçülmedi"

# Ad değiştirme işi farklı anlarda öldürülür; veri hep ikisinden biri olmalı.
seen=""
for delay in 0.2 0.4 0.6 0.9; do
    query geri "DELETE FROM y WHERE x > 500" >/dev/null
    new="$(digest)"
    finished "$(job load "$name" "$sum")" || bad "ölüm denemesi yüklenemedi: $(job_error)"
    # Sahibi eski veritabanını şablon yapmış olsa da değiştirme yürümeli.
    # Önceki ölüm onu silip adları değiştirememiş olabilir.
    query geri 'ALTER DATABASE app_old IS_TEMPLATE true' >/dev/null || true
    job_opts swap
    docker run -d --name "$NAME-oldur" "${JOB[@]}" >/dev/null
    sleep "$delay"
    docker kill -s KILL "$NAME-oldur" >/dev/null 2>&1 || true
    docker rm -f "$NAME-oldur" >/dev/null
    case "$(digest)" in
    "$old") seen+=" yeni" ;;
    "$new") seen+=" eski" ;;
    *) bad "ad değişirken ölünce veri bozuk: $(databases)" ;;
    esac
done
[[ -z "$seen" ]] || ok "ad değiştirme dört ayrı anda öldürüldü, kalan veri:$seen"
finished "$(job load "$name" "$sum")" && finished "$(job swap)" && [[ "$(digest)" == "$old" ]] &&
    ok "ölen işlerden sonra yeniden geri yüklendi" || bad "sonraki geri yükleme: $(databases) $(job_error)"
docker rm -f "$NAME-geri" >/dev/null

echo "== Veri dizini silinip aynı konteyner yeniden başlayınca"
start silik
[[ "$(login silik)" == "$token" ]] || bad "giriş başarısız, silme ölçülmedi"
docker stop -t 30 "$NAME-silik" >/dev/null
docker run --rm --label "$LABEL" --entrypoint rm -v "$NAME-silik:$MOUNT" "$NAME" -rf "$MOUNT/data"
docker start "$NAME-silik" >/dev/null
code="$(timeout 60 docker wait "$NAME-silik" || echo çalışıyor)"
[[ "$code" == 1 ]] && docker logs "$NAME-silik" 2>&1 | grep "data directory is missing" >/dev/null &&
    ok "boş veritabanı kurulmadı" || bad "silinen veriden sonra çıkış $code"

echo "== Kurulum yarıda SIGKILL ile kesilince"
# Hepsi birlikte: altı konteyner, her biri yarım çekirdek.
for after in "${KILL_AFTER[@]}"; do
    case_name="kes${after/./-}"
    (kill_during_setup "$case_name" "$after" && touch "$work/$case_name.ok") &
done
wait || true
halves=0
for after in "${KILL_AFTER[@]}"; do
    case_name="kes${after/./-}"
    stage="$(cat "$work/$case_name.stage" 2>/dev/null || echo bilinmiyor)"
    [[ "$stage" == yarim ]] && halves=$((halves + 1))
    [[ -e "$work/$case_name.ok" ]] && ok "$after sn ($stage): sağlam kalktı" ||
        bad "$after sn ($stage): kalkmadı"
done
# Hiçbiri kuruluma denk gelmediyse yukarıdaki yeşiller bir şey kanıtlamaz.
[[ $halves -ge 2 ]] && ok "$halves kesme kurulumun ortasına denk geldi" ||
    bad "yalnız $halves kesme kurulumun ortasına denk geldi, ölçüm geçersiz"

exit "$failed"
