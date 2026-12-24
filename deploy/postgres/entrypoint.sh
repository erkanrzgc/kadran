#!/usr/bin/env bash
# Kadran'ın Postgres konteynerinin giriş betiği (K-171).
#
# Ne yapılacağını KADRAN_DB_MODE söyler; yürütücü komut kabul etmiyor:
#   server   veritabanını (gerekirse kurup) çalıştırır
#   existing var olan veritabanını çalıştırır; veri dizini yoksa hata verir
#   check    "db" adına uygulama rolüyle bağlanır, başarıda iş değerini yazar
#   backup   "db"nin dökümünü alır, eskileri budar, kalanları bildirir
#   restore  bir dökümü yeni bir veritabanına yükler ve "app"in yerine koyar
set -Eeuo pipefail

# Disk buraya bağlanır; taban imajın VOLUME yolu da budur. Kurulum dizini ile
# asıl dizin aynı bağın içinde olmalı: rename iki dosya sistemi arasında olmaz.
readonly ROOT=/var/lib/postgresql
readonly DATA="$ROOT/data"
readonly SETUP="$ROOT/setup.tmp"
# Konteynerin kendi dosya sisteminde, diskte DEĞİL: veritabanı bu konteynerde
# bir kez çalıştıysa durur, konteyner yeniden başlasa da kalır.
readonly STARTED=/tmp/kadran-db-started
readonly ADMIN=kadran_admin
readonly KEEP_BACKUPS=7

fail() {
    echo "kadran-postgres: $*" >&2
    exit 1
}

# create_roles, yalnız kurulum sırasında ve yalnız yerel sokette dinleyen
# sunucuda koşar. \getenv: parola komut satırında görünmesin.
create_roles() {
    PGPASSWORD="$KADRAN_DB_ADMIN_PASSWORD" psql -X -q -v ON_ERROR_STOP=1 \
        -h "$SETUP" -U "$ADMIN" -d postgres <<'SQL'
\getenv app_password KADRAN_DB_APP_PASSWORD
CREATE ROLE app LOGIN PASSWORD :'app_password';
CREATE DATABASE app OWNER app;
REVOKE ALL ON DATABASE app FROM PUBLIC;
SQL
}

# setup, veritabanını geçici dizinde kurar ve tek adımda yerine koyar. Yarıda
# kesilirse DATA hiç oluşmamıştır; sonraki başlangıç geçici dizini silip baştan
# kurar.
setup() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_APP_PASSWORD:?}"
    rm -rf "${ROOT:?}/setup.tmp"

    # builtin C.UTF-8: sıralama işletim sisteminin kitaplığına bağlı değil,
    # taban imaj değişince dizinler (index) bozulmaz.
    initdb -D "$SETUP" -U "$ADMIN" --pwfile=<(printf '%s' "$KADRAN_DB_ADMIN_PASSWORD") \
        --auth=scram-sha-256 --encoding=UTF8 --locale=C.UTF-8 \
        --locale-provider=builtin --builtin-locale=C.UTF-8 >/dev/null
    printf '%s\n' 'local all all scram-sha-256' 'host all all all scram-sha-256' \
        >"$SETUP/pg_hba.conf"

    # log_min_error_statement: hata olursa parola taşıyan komut günlüğe düşmesin.
    pg_ctl -D "$SETUP" -w -s -l /dev/stderr \
        -o "-c listen_addresses='' -c unix_socket_directories='$SETUP' -c log_min_error_statement=panic" start
    create_roles
    pg_ctl -D "$SETUP" -w -s -m fast stop

    # Önce içerik diske: elektrik kesilirse yarım dosyalı bir dizin asıl adı
    # almış olmasın.
    sync -f "$SETUP"
    mv -T "$SETUP" "$DATA"
    sync "$ROOT"
}

server() {
    if [[ ! -d "$DATA" ]]; then
        # Yerine boş bir veritabanı kurmak veri kaybını gizlerdi.
        [[ ! -e "$STARTED" ]] || fail "the data directory is missing"
        setup
    fi
    : >"$STARTED"
    unset KADRAN_DB_ADMIN_PASSWORD KADRAN_DB_APP_PASSWORD
    # exec: durdurma sinyali doğrudan Postgres'e ulaşsın.
    exec postgres -D "$DATA" -c listen_addresses='*'
}

check() {
    : "${KADRAN_DB_APP_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    local answer
    for _ in {1..60}; do
        answer="$(PGPASSWORD="$KADRAN_DB_APP_PASSWORD" PGCONNECT_TIMEOUT=3 \
            psql -X -Atq -h db -U app -d app -c 'SELECT 1')" || true
        if [[ "$answer" == 1 ]]; then
            printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
            return
        fi
        sleep 1
    done
    fail "the database did not accept a login"
}

# backup, dökümü geçici ada yazar ve TAMAMINI okur (`pg_restore --list` yarım
# dosyayı yakalamıyor), ancak sonra asıl adına geçirir. Nerede kesilirse
# kesilsin eski yedekler durur.
backup() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    local name="${KADRAN_DB_BACKUP_NAME:-}"
    [[ "$name" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "invalid backup name"
    cd "$ROOT"
    # Yarım döküm diski dolu bırakmasın: veritabanı da aynı diskte. SIGKILL'den
    # kalanı baştaki silme temizler.
    rm -f -- *.tmp
    trap 'rm -f -- "$ROOT"/*.tmp' EXIT
    [[ ! -e "$name.dump" ]] || fail "a backup named $name already exists"

    # Kilitli bir tablo işi saatlerce tutmasın: öteki veritabanları sırada.
    PGPASSWORD="$KADRAN_DB_ADMIN_PASSWORD" PGCONNECT_TIMEOUT=10 \
        pg_dump --lock-wait-timeout=5min -w -h db -U "$ADMIN" -d app -Fc -f "$name.dump.tmp"
    pg_restore -f /dev/null "$name.dump.tmp"
    sha256sum <"$name.dump.tmp" | cut -d ' ' -f 1 >"$name.sha256.tmp"
    sync "$name.dump.tmp" "$name.sha256.tmp"
    # Özet önce: dökümü olan her yedeğin özeti de vardır.
    mv -T "$name.sha256.tmp" "$name.sha256"
    mv -T "$name.dump.tmp" "$name.dump"
    sync "$ROOT"

    prune_backups "$name" "${KADRAN_DB_KEEP_BACKUP:-}"
    report_backups
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

# prune_backups <yeni> <korunan>: en yeni KEEP_BACKUPS yedek kalır. Yenisi sayıya
# girer ama asla silinmez: sunucunun saati geri alınmışsa adı en eskisi
# olabilir. Korunan, geri yüklenecek yedektir; sayıya girmez.
prune_backups() {
    local file old=()
    for file in *.dump; do
        [[ "$file" == "$1.dump" || "$file" == "$2.dump" ]] || old+=("${file%.dump}")
    done
    local i excess=$((${#old[@]} - KEEP_BACKUPS + 1))
    for ((i = 0; i < excess; i++)); do
        rm -f -- "${old[i]}.dump" "${old[i]}.sha256"
    done
    # İki ad değiştirmenin arasında ölen işten kalan özet.
    for file in *.sha256; do
        [[ -e "${file%.sha256}.dump" ]] || rm -f -- "$file"
    done
}

# report_backups: her yedek için "<iş değeri> <ad> <bayt> <sha256>". Özet
# yedek alınırken yazılandır; okunamıyorsa dosyadan yeniden hesaplanır, tek
# bozuk özet bütün listeyi düşürmesin.
report_backups() {
    local file name sum
    for file in *.dump; do
        name="${file%.dump}"
        sum="$(cat "$name.sha256" 2>/dev/null || true)"
        [[ "$sum" =~ ^[0-9a-f]{64}$ ]] || sum="$(sha256sum <"$file" | cut -d ' ' -f 1)"
        printf '%s %s %s %s\n' "$KADRAN_DB_JOB_TOKEN" "$name" "$(stat -c %s "$file")" "$sum"
    done
}

# admin, yönetici olarak verilen SQL'i çalıştırır. Yedekten gelen hiçbir şeye
# dokunmaz: "postgres" veritabanına bağlanır, yalnız veritabanı kurar, siler
# ve adlandırır.
admin() {
    PGPASSWORD="$KADRAN_DB_ADMIN_PASSWORD" psql -X -w -Atq -v ON_ERROR_STOP=1 \
        -h db -U "$ADMIN" -d postgres "$@"
}

# restore, yedeği yeni bir veritabanına UYGULAMA rolüyle yükler: yedekteki kod
# yönetici olarak çalışmaz. Ad değiştirmeye kadar "app"e dokunulmaz.
restore() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_APP_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    local name="${KADRAN_DB_BACKUP_NAME:-}"
    [[ "$name" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "invalid backup name"
    export PGCONNECT_TIMEOUT=10
    cd "$ROOT"
    [[ -f "$name.dump" ]] || fail "the backup $name is not on the disk"
    [[ "$(sha256sum <"$name.dump" | cut -d ' ' -f 1)" == "${KADRAN_DB_BACKUP_SHA256:?}" ]] ||
        fail "the backup $name is damaged: its checksum does not match"

    # app_old önceki geri yüklemeden, app_new yarıda kalmış birinden kalır.
    admin -c 'DROP DATABASE IF EXISTS app_new WITH (FORCE)' \
        -c 'DROP DATABASE IF EXISTS app_old WITH (FORCE)' >/dev/null
    check_space "$name.dump"
    admin -c 'CREATE DATABASE app_new OWNER app TEMPLATE template0' \
        -c 'REVOKE ALL ON DATABASE app_new FROM PUBLIC' >/dev/null
    PGPASSWORD="$KADRAN_DB_APP_PASSWORD" pg_restore -w -h db -U app -d app_new \
        --exit-on-error --no-owner --no-acl "$name.dump" || {
        admin -c 'DROP DATABASE IF EXISTS app_new WITH (FORCE)' >/dev/null || true
        fail "the backup could not be loaded"
    }

    # Bundan sonra ölen işin sonucu belirsizdir; kadrand bunu bilmeli.
    printf '%s swapping\n' "$KADRAN_DB_JOB_TOKEN"
    swap || fail "the app kept its connections open, the data was not changed"
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

# check_space <döküm>: eski ve yeni kopya bir süre birlikte durur. Yeni kopyanın
# boyutu bilinmiyor; bugünkü veri ile sıkıştırılmış dökümün üç katının toplamı
# istenir. Döküm ve veri dizini aynı dosya sisteminde.
check_space() {
    local size need free
    size="$(admin -c "SELECT pg_database_size('app')")"
    need=$((size + 3 * $(stat -c %s "$1")))
    free="$(df --output=avail -B1 . | tail -n 1)"
    ((free > need)) || fail "not enough free disk: $((need >> 20)) MB needed, $((free >> 20)) MB free"
}

# swap, iki adı TEK işlemde değiştirir: nerede kesilirse kesilsin "app" ya eski
# ya yeni veridir. Bağlı istemci varken ad değişmez; kesilenler hemen geri
# bağlanabildiği için birkaç kez denenir.
swap() {
    local try
    for try in {1..20}; do
        admin >/dev/null <<'SQL' && return
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'app';
BEGIN;
ALTER DATABASE app RENAME TO app_old;
ALTER DATABASE app_new RENAME TO app;
COMMIT;
SQL
        echo "kadran-postgres: the app is still connected, trying again ($try)" >&2
        sleep 0.5
    done
    admin -c 'DROP DATABASE IF EXISTS app_new WITH (FORCE)' >/dev/null || true
    return 1
}

case "${KADRAN_DB_MODE:-}" in
server) server ;;
existing)
    [[ -d "$DATA" ]] || fail "the data directory is missing"
    server
    ;;
check) check ;;
backup) backup ;;
restore) restore ;;
*) fail "unknown mode" ;;
esac
