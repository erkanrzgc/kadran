#!/usr/bin/env bash
# Kadran'ın Redis konteynerinin giriş betiği (K-172).
#
# Ne yapılacağını KADRAN_DB_MODE söyler; değişkenler Postgres imajınınkilerle
# aynıdır (deploy/postgres/entrypoint.sh):
#   server   sunucuyu (gerekirse kurup) çalıştırır
#   existing var olan veriyle çalıştırır; veri yoksa hata verir
#   check    "redis" adına uygulama parolasıyla bağlanır, başarıda iş değerini yazar
#   backup   "redis"in bir kopyasını alır, eskileri budar, kalanları bildirir
set -Eeuo pipefail

# Disk buraya bağlanır.
readonly DATA=/data
# Sunucu günlüğünün listesi. En son, tek adımda yazılır: varsa veri de vardır.
readonly MANIFEST="$DATA/appendonlydir/appendonly.aof.manifest"
# Bunlar konteynerin kendi dosya sisteminde, diskte DEĞİL. STARTED, konteyner
# yeniden başlasa da kalır: veri bu konteynerde bir kez vardı.
readonly STARTED=/tmp/kadran-db-started
readonly CONFIG=/tmp/kadran-redis.conf
readonly ACL=/tmp/kadran-redis.acl
readonly SETUP_SOCKET=/tmp/kadran-redis-setup.sock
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
    for _ in {1..60}; do
        if [[ "$(REDISCLI_AUTH="$KADRAN_DB_APP_PASSWORD" timeout 3 valkey-cli -h redis ping 2>/dev/null)" == PONG ]]; then
            printf '%s\n' "$KADRAN_DB_JOB_TOKEN"
            return
        fi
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

case "${KADRAN_DB_MODE:-}" in
server) server ;;
existing)
    [[ -s "$MANIFEST" ]] || fail "the data is missing"
    server
    ;;
check) check ;;
backup) backup ;;
*) fail "unknown mode" ;;
esac
