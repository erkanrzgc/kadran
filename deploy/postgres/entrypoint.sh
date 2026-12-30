#!/usr/bin/env bash
# Kadran'ın Postgres konteynerinin giriş betiği (K-171).
#
# Ne yapılacağını KADRAN_DB_MODE söyler; yürütücü komut kabul etmiyor:
#   server   veritabanını (gerekirse kurup) çalıştırır
#   existing var olan veritabanını çalıştırır; veri dizini yoksa hata verir
#   check    "db" adına uygulama rolüyle bağlanır, başarıda iş değerini yazar
#   backup   "db"nin dökümünü alır, eskileri budar, kalanları bildirir
#   load     bir dökümü "app"in yanına, app_new adıyla yükler
#   swap     app_new'i "app"in yerine koyar, eskisi app_old olur
#   discard  yerine konmayan app_new'i siler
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
# Yükleme sürerken boş kalması gereken yer: çalışan veritabanı da aynı diskte.
readonly RESERVE=$((512 << 20))
readonly SWAP_SECONDS=30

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
        # Uygulamanın sakladığı dökümler ayrı sayılır (K-197).
        [[ " ${KADRAN_DB_APP_BACKUPS:-} " == *" ${file%.dump} "* ]] && continue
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

# drop_database <ad>: varsa siler. Sahibi onu şablon yapmışsa düz DROP reddedilir.
drop_database() {
    admin >/dev/null <<SQL
SELECT format('ALTER DATABASE %I IS_TEMPLATE false', datname) FROM pg_database WHERE datname = '$1' \gexec
DROP DATABASE IF EXISTS $1 WITH (FORCE);
SQL
}

# load, yedeği yeni bir veritabanına UYGULAMA rolüyle yükler: yedekteki kod
# yönetici olarak çalışmaz. "app"e hiç dokunmaz; nerede kesilirse kesilsin
# geride yalnız app_new kalır.
load() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_APP_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    local name="${KADRAN_DB_BACKUP_NAME:-}"
    [[ "$name" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "invalid backup name"
    export PGCONNECT_TIMEOUT=10
    cd "$ROOT"
    [[ -f "$name.dump" ]] || fail "the backup $name is not on the disk"
    [[ "$(sha256sum <"$name.dump" | cut -d ' ' -f 1)" == "${KADRAN_DB_BACKUP_SHA256:?}" ]] ||
        fail "the backup $name is damaged: its checksum does not match"

    drop_database app_new
    # app_old, son geri yüklemenin yerinden ettiği veri; yalnız yer yoksa gider.
    if ! enough_space "$name.dump"; then
        drop_database app_old
        enough_space "$name.dump" || fail "not enough free disk space to load the backup"
    fi
    admin -c 'CREATE DATABASE app_new OWNER app TEMPLATE template0' \
        -c 'REVOKE ALL ON DATABASE app_new FROM PUBLIC' >/dev/null

    # PGOPTIONS: uygulama rolü salt okunur ayarlanmış olabilir.
    PGPASSWORD="$KADRAN_DB_APP_PASSWORD" PGOPTIONS='-c default_transaction_read_only=off' \
        pg_restore -w -h db -U app -d app_new --exit-on-error --no-owner --no-acl "$name.dump" &
    local loader=$!
    while kill -0 "$loader" 2>/dev/null; do
        if (($(free_bytes) < RESERVE)); then
            kill "$loader" 2>/dev/null || true
            fail "the disk is almost full, loading stopped"
        fi
        sleep 1
    done
    wait "$loader" || fail "the backup could not be loaded"
    # Sırada bugünkü verinin yedeği var; o da aynı diske yazılacak.
    local size
    size="$(app_size)"
    (($(free_bytes) > size + RESERVE)) || fail "not enough free disk space left to back up the current data"
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

app_size() {
    local size
    size="$(admin -c "SELECT pg_database_size('app')")"
    # Boş yanıt aritmetikte sıfır sayılırdı.
    [[ "$size" =~ ^[0-9]+$ ]] || fail "could not read the size of the database"
    printf '%s' "$size"
}

free_bytes() { df --output=avail -B1 "$ROOT" | tail -n 1; }

# enough_space <döküm>: kaba bir ön denetim. Yer, bugünkü verinin yedeğine ve
# yeni kopyaya yetmeli; yeni kopyanın boyutu bilinmiyor, sıkıştırılmış dökümün
# üç katı sayılır. Aşarsa yükleme sürerken RESERVE durdurur.
enough_space() {
    local size
    size="$(app_size)" || exit 1
    (($(free_bytes) > size + 3 * $(stat -c %s "$1") + RESERVE))
}

# swap, iki adı TEK işlemde değiştirir: nerede kesilirse kesilsin "app" ya eski
# ya yeni veridir. Bağlı istemci varken ad değişmez; kesilenler hemen geri
# bağlanabildiği için SWAP_SECONDS boyunca denenir. Tek deneme, Postgres meşgul
# veritabanını beklediğinde 5 saniye sürebiliyor.
#
# Sonuca psql'in dediğiyle değil yeni veritabanının adıyla karar verilir:
# yanıtı kaybolan COMMIT işlemi yapmış olabilir. "unchanged" satırı, verinin
# değişmediği KANITLANINCA yazılır.
swap() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    export PGCONNECT_TIMEOUT=10
    local oid name=""
    oid="$(admin -c "SELECT oid FROM pg_database WHERE datname = 'app_new'")"
    if [[ -z "$oid" ]] || ! drop_database app_old; then
        printf '%s unchanged\n' "$KADRAN_DB_JOB_TOKEN"
        fail "the loaded data could not be put in place"
    fi
    local end=$((SECONDS + SWAP_SECONDS))
    while ((SECONDS < end)); do
        admin >/dev/null <<'SQL' || true
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname IN ('app', 'app_new');
BEGIN;
ALTER DATABASE app RENAME TO app_old;
ALTER DATABASE app_new RENAME TO app;
COMMIT;
SQL
        name="$(admin -c "SELECT datname FROM pg_database WHERE oid = $oid")" || name=""
        if [[ "$name" == app ]]; then
            printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
            return
        fi
        sleep 0.5
    done
    [[ "$name" != app_new ]] || printf '%s unchanged\n' "$KADRAN_DB_JOB_TOKEN"
    fail "the databases could not be switched, the app may be keeping its connections open"
}

discard() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    export PGCONNECT_TIMEOUT=10
    drop_database app_new
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

case "${KADRAN_DB_MODE:-}" in
server) server ;;
existing)
    [[ -d "$DATA" ]] || fail "the data directory is missing"
    server
    ;;
check) check ;;
backup) backup ;;
load) load ;;
swap) swap ;;
discard) discard ;;
*) fail "unknown mode" ;;
esac
