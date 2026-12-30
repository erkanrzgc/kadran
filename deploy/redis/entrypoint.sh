#!/usr/bin/env bash
# Kadran'ın Redis konteynerinin giriş betiği (K-172).
#
# Ne yapılacağını KADRAN_DB_MODE söyler; değişkenler Postgres imajınınkilerle
# aynıdır (deploy/postgres/entrypoint.sh):
#   server   sunucuyu (gerekirse kurup) çalıştırır
#   existing var olan veriyle çalıştırır; veri yoksa hata verir
#   check    "redis" adına uygulama parolasıyla bağlanır, başarıda iş değerini yazar
#   backup   "redis"in bir kopyasını alır, eskileri budar, kalanları bildirir
#   load     yedeği kendi BOŞ diskine sunucu verisi olarak kurar; "redis"e dokunmaz
#   discard  kendi diskini boşaltır
# load ve discard diskteki her şeyi siler: çalışan verinin diski verilmemeli.
set -Eeuo pipefail

# Disk buraya bağlanır.
readonly DATA=/data
# load: yedek diski, salt okunur.
readonly BACKUPS=/backups
# Sunucu günlüğünün listesi. En son, tek adımda yazılır: varsa veri de vardır.
readonly MANIFEST="$DATA/appendonlydir/appendonly.aof.manifest"
# Bunlar konteynerin kendi dosya sisteminde, diskte DEĞİL. STARTED, konteyner
# yeniden başlasa da kalır: veri bu konteynerde bir kez vardı.
readonly STARTED=/tmp/kadran-db-started
readonly CONFIG=/tmp/kadran-redis.conf
readonly ACL=/tmp/kadran-redis.acl
readonly SETUP_SOCKET=/tmp/kadran-redis-setup.sock
readonly LOAD_SOCKET=/tmp/kadran-redis-load.sock
readonly SETUP_SECONDS=60
readonly KEEP_BACKUPS=7

umask 077

fail() {
    echo "kadran-redis: $*" >&2
    exit 1
}

# memory_limit, konteynerin bellek sınırını bayt olarak yazar.
memory_limit() {
    local file value
    for file in /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory/memory.limit_in_bytes; do
        [[ -r "$file" ]] || continue
        value="$(<"$file")"
        # cgroup v1 "sınır yok" yerine çok büyük bir sayı yazar.
        [[ ! "$value" =~ ^[0-9]{1,15}$ ]] || echo "$value"
        return
    done
}

digest() { printf '%s' "$1" | sha256sum | cut -d ' ' -f 1; }

# configure, yapılandırmayı her başlangıçta yeniden yazar. Redis parolaları
# diskinde tutmaz; eksik parola ya da sınırla açılan sunucu korumasız olurdu.
configure() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_APP_PASSWORD:?}"
    local limit
    limit="$(memory_limit)"
    [[ -n "$limit" ]] || fail "the container has no memory limit"

    # Dosyada parolanın kendisi değil özeti durur. "default" uygulamanındır:
    # adresteki kullanıcı adını desteklemeyen istemciler de bağlanabilsin.
    # Uygulama sunucuyu yönetemez; kuyruk araçlarının okuduğu iki bilgi açık.
    # migrate, veriyi başka bir sunucuya gönderir; restore, dışarıdan gelen ikili
    # veriyi sunucuya çözdürür.
    printf '%s\n' \
        "user default on #$(digest "$KADRAN_DB_APP_PASSWORD") ~* &* +@all -@admin -migrate -restore -restore-asking +client|list +config|get" \
        "user kadran_admin on #$(digest "$KADRAN_DB_ADMIN_PASSWORD") ~* &* +@all" >"$ACL"

    # Bellek payı: günlük küçültülürken ek bellek gerekiyor; pay olmasa çekirdek
    # sunucuyu öldürürdü. noeviction: dolunca yazma reddedilir, veri silinmez.
    # Yedek kopyası, başka bir kopya da istenir mi diye 5 sn beklemesin.
    printf '%s\n' \
        "aclfile $ACL" "dir $DATA" "port 6379" \
        'appendonly yes' 'appendfsync everysec' 'save ""' 'repl-diskless-sync-delay 0' \
        "maxmemory $((limit * 5 / 8))" 'maxmemory-policy noeviction' >"$CONFIG"
}

# setup, boş sunucuyu ağa kapalı açıp günlüğünü oluşturur. Yarıda kesilirse
# MANIFEST yoktur ve sonraki başlangıç baştan kurar.
setup() {
    valkey-server "$CONFIG" --port 0 --unixsocket "$SETUP_SOCKET" &
    local server=$! i
    # Kurulum sırasında gelen durdurma sinyali sunucuya da ulaşsın.
    trap 'kill "$server" 2>/dev/null; wait "$server"; exit 143' TERM
    for ((i = 0; i < SETUP_SECONDS * 5; i++)); do
        [[ -e "$MANIFEST" && -S "$SETUP_SOCKET" ]] && break
        kill -0 "$server" 2>/dev/null || fail "the setup did not finish"
        sleep 0.2
    done
    kill "$server"
    wait "$server" || fail "the setup did not finish"
    trap - TERM
    [[ -s "$MANIFEST" ]] || fail "the setup did not finish"
    sync -f "$DATA"
}

server() {
    configure
    if [[ ! -s "$MANIFEST" ]]; then
        # Yerine boş bir sunucu açmak veri kaybını gizlerdi.
        [[ ! -e "$STARTED" ]] || fail "the data is missing"
        setup
    fi
    : >"$STARTED"
    unset KADRAN_DB_ADMIN_PASSWORD KADRAN_DB_APP_PASSWORD
    # exec: durdurma sinyali doğrudan sunucuya ulaşsın.
    exec valkey-server "$CONFIG"
}

check() {
    : "${KADRAN_DB_APP_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    # valkey-cli yanlış parolada da 0 ile çıkabiliyor: yanıtın kendisine bakılır.
    local attempts=0 reply
    while ((attempts < 60)); do
        reply="$(REDISCLI_AUTH="$KADRAN_DB_APP_PASSWORD" timeout 3 valkey-cli -h redis ping 2>/dev/null || true)"
        case "$reply" in
        PONG)
            printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
            return
            ;;
        # Parola doğru, veri diskten okunuyor: deneme sayılmaz, kadrand sınırlar.
        LOADING*) ;;
        *) attempts=$((attempts + 1)) ;;
        esac
        sleep 1
    done
    fail "the server did not accept a login"
}

# backup, kopyayı geçici ada yazar ve TAMAMINI okur, ancak sonra asıl adına
# geçirir. Nerede kesilirse kesilsin eski yedekler durur. Budama ve bildirme
# deploy/postgres/entrypoint.sh ile aynıdır; birini değiştiren ötekine baksın.
backup() {
    : "${KADRAN_DB_ADMIN_PASSWORD:?}" "${KADRAN_DB_JOB_TOKEN:?}"
    local name="${KADRAN_DB_BACKUP_NAME:-}"
    [[ "$name" =~ ^[0-9]{8}T[0-9]{6}Z$ ]] || fail "invalid backup name"
    cd "$DATA"
    # Yarım kopya diski dolu bırakmasın: sunucu da aynı diskte. SIGKILL'den
    # kalanı baştaki silme temizler.
    rm -f -- *.tmp
    trap 'rm -f -- "$DATA"/*.tmp' EXIT
    [[ ! -e "$name.rdb" ]] || fail "a backup named $name already exists"

    # Sunucu kopyayı kendisi çıkarır: tek bir ana ait, yazmalar sürer.
    REDISCLI_AUTH="$KADRAN_DB_ADMIN_PASSWORD" \
        valkey-cli -h redis --user kadran_admin --rdb "$name.rdb.tmp" >&2 || fail "the server did not send a copy"
    valkey-check-rdb "$name.rdb.tmp" >/dev/null || fail "the copy is damaged"
    sha256sum <"$name.rdb.tmp" | cut -d ' ' -f 1 >"$name.sha256.tmp"
    sync "$name.rdb.tmp" "$name.sha256.tmp"
    # Özet önce: kopyası olan her yedeğin özeti de vardır.
    mv -T "$name.sha256.tmp" "$name.sha256"
    mv -T "$name.rdb.tmp" "$name.rdb"
    sync "$DATA"

    prune_backups "$name" "${KADRAN_DB_KEEP_BACKUP:-}"
    report_backups
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

# prune_backups <yeni> <korunan>: en yeni KEEP_BACKUPS yedek kalır. Yenisi sayıya
# girer ama asla silinmez: sunucunun saati geri alınmışsa adı en eskisi
# olabilir. Korunan, geri yüklenecek yedektir; sayıya girmez.
prune_backups() {
    local file old=()
    for file in *.rdb; do
        # Uygulamanın sakladığı dökümler ayrı sayılır (K-197).
        [[ " ${KADRAN_DB_APP_BACKUPS:-} " == *" ${file%.rdb} "* ]] && continue
        [[ "$file" == "$1.rdb" || "$file" == "$2.rdb" ]] || old+=("${file%.rdb}")
    done
    local i excess=$((${#old[@]} - KEEP_BACKUPS + 1))
    for ((i = 0; i < excess; i++)); do
        rm -f -- "${old[i]}.rdb" "${old[i]}.sha256"
    done
    # İki ad değiştirmenin arasında ölen işten kalan özet.
    for file in *.sha256; do
        [[ -e "${file%.sha256}.rdb" ]] || rm -f -- "$file"
    done
}

# report_backups: her yedek için "<iş değeri> <ad> <bayt> <sha256>". Özet
# yedek alınırken yazılandır; okunamıyorsa dosyadan yeniden hesaplanır, tek
# bozuk özet bütün listeyi düşürmesin.
report_backups() {
    local file name sum
    for file in *.rdb; do
        name="${file%.rdb}"
        sum="$(cat "$name.sha256" 2>/dev/null || true)"
        [[ "$sum" =~ ^[0-9a-f]{64}$ ]] || sum="$(sha256sum <"$file" | cut -d ' ' -f 1)"
        printf '%s %s %s %s\n' "$KADRAN_DB_JOB_TOKEN" "$name" "$(stat -c %s "$file")" "$sum"
    done
}

# private_cli: yalnız bu işin gördüğü sunucu.
private_cli() { valkey-cli -s "$LOAD_SOCKET" "$@"; }

# start_private <seçenek…>: ağa kapalı sunucuyu açar, verisi okunana kadar
# bekler. Süre sınırı yok: işi kadrand sınırlar.
start_private() {
    rm -f -- "$LOAD_SOCKET"
    # Anahtarların süresi sayımın ortasında dolmasın diye debug açık.
    valkey-server --port 0 --unixsocket "$LOAD_SOCKET" --dir "$DATA" --save '' \
        --enable-debug-command local "$@" >&2 &
    private_pid=$!
    until [[ "$(private_cli ping 2>/dev/null || true)" == PONG ]]; do
        kill -0 "$private_pid" 2>/dev/null || fail "the backup could not be read"
        sleep 0.2
    done
}

stop_private() {
    kill "$private_pid"
    wait "$private_pid" || fail "the temporary server did not stop cleanly"
}

# info_value <bölüm> <alan>
info_value() { private_cli info "$1" | tr -d '\r' | sed -n "s/^$2://p"; }

# key_count: bütün veritabanlarındaki anahtarlar ve bu sunucu açıldıktan sonra
# süresi dolanlar. Tek yanıttan okunur: arada süresi dolan iki kez sayılmasın.
key_count() {
    private_cli info | tr -d '\r' | awk -F '[:=,]' '
        /^expired_keys:/ { sum += $2 }
        /^db[0-9]+:keys=/ { sum += $3 }
        END { print sum + 0 }'
}

# matches <dosya> <özet>
matches() { [[ "$(sha256sum <"$1" | cut -d ' ' -f 1)" == "$2" ]]; }

empty_data() { find "$DATA" -mindepth 1 -delete; }

# load: günlüğü açık sunucu, yanında yalnız .rdb bulursa BOŞ açılır ve sağlıklı
# görünür (ölçüldü). Bu yüzden yedek önce günlük kapalı okunur, sonra günlüğe
# çevrilir ve günlükten yeniden açılıp sayılır.
load() {
    : "${KADRAN_DB_JOB_TOKEN:?}"
    local name="${KADRAN_DB_BACKUP_NAME:-}" sum="${KADRAN_DB_BACKUP_SHA256:-}"
    [[ "$name" =~ ^[0-9]{8}T[0-9]{6}Z$ && "$sum" =~ ^[0-9a-f]{64}$ ]] || fail "invalid backup name or checksum"
    [[ -f "$BACKUPS/$name.rdb" ]] || fail "the backup $name is not on disk"
    # Diskte önceki geri yüklemenin yerine koyduğu veri duruyor olabilir:
    # bozuk bir yedek yüzünden silinmesin.
    matches "$BACKUPS/$name.rdb" "$sum" || fail "the backup does not match its checksum"
    local expected loaded expired before after
    expected="$(valkey-check-rdb "$BACKUPS/$name.rdb" | sed -n 's/^\[info\] \([0-9]*\) keys read$/\1/p')" ||
        fail "the backup is damaged"
    # kadrand başarısız yüklemenin diskini yalnız bu satırı gördüyse boşaltır.
    printf '%s emptied\n' "$KADRAN_DB_JOB_TOKEN"
    empty_data
    cp -- "$BACKUPS/$name.rdb" "$DATA/dump.rdb"
    matches "$DATA/dump.rdb" "$sum" || fail "the backup could not be copied"

    start_private --appendonly no
    loaded="$(info_value persistence rdb_last_load_keys_loaded)"
    expired="$(info_value persistence rdb_last_load_keys_expired)"
    [[ -n "$expected" && -n "$loaded" && -n "$expired" && $((loaded + expired)) == "$expected" ]] ||
        fail "the backup has ${expected:-?} keys, only ${loaded:-0} were loaded"
    [[ "$(private_cli debug set-active-expire 0)" == OK ]] || fail "could not prepare the data"
    before="$(private_cli info keyspace | tr -d '\r' | awk -F '[=,]' '/^db[0-9]+:/ { sum += $2 } END { print sum + 0 }')"

    [[ "$(private_cli config set appendonly yes)" == OK ]] || fail "could not prepare the data"
    until [[ "$(info_value persistence aof_rewrite_in_progress)$(info_value persistence aof_rewrite_scheduled)" == 00 ]]; do
        kill -0 "$private_pid" 2>/dev/null || fail "could not prepare the data"
        # Sunucu başarısız çevirmeyi durmadan yeniden dener; dolu diskte hiç bitmez.
        [[ "$(info_value persistence aof_last_bgrewrite_status)" != err ]] || fail "the data could not be written, is the disk full?"
        sleep 0.2
    done
    # Döngü iki deneme arasına denk gelip başarısızlığı görmeden çıkabilir.
    [[ "$(info_value persistence aof_last_bgrewrite_status)" == ok ]] || fail "the data could not be written, is the disk full?"
    stop_private
    [[ -s "$MANIFEST" ]] || fail "could not prepare the data"
    rm -f -- "$DATA/dump.rdb"

    start_private --appendonly yes
    after="$(key_count)"
    [[ "$after" == "$before" ]] || fail "$before keys were prepared, $after could be read back"
    stop_private
    sync -f "$DATA"
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

discard() {
    : "${KADRAN_DB_JOB_TOKEN:?}"
    empty_data
    printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
}

case "${KADRAN_DB_MODE:-}" in
server) server ;;
existing)
    [[ -s "$MANIFEST" ]] || fail "the data is missing"
    server
    ;;
check) check ;;
backup) backup ;;
load) load ;;
discard) discard ;;
*) fail "unknown mode" ;;
esac
