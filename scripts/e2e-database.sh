#!/usr/bin/env bash
# Uygulama veritabanını (K-171) GERÇEK kadrand, kadran-exec ve Docker ile
# uçtan uca sınar: kurulum, durum, düşünce kalkma, açılış, yedek, geri yükleme,
# sürüm geçişi, onarım, silme. Aynı uygulamanın yanına Redis de kurulur (K-172).
#
# Root ister: yürütücü root çalışır, kadrand ise root çalışmayı reddeder.
# Hacim kökü (/var/lib/kadran/volumes) nodev,nosuid bağlı olmalı. İmaj
# GitHub'dan derlenir; commit'in orada olması gerekir.
#
# Kullanım: sudo bash scripts/e2e-database.sh <ikili-dizini> <40 haneli commit>
# <ikili-dizini>/kadrand aynı commit ile damgalanmış olmalı (main.sourceCommit).
set -uo pipefail

BIN="${1:?kullanım: e2e-database.sh <ikili-dizini> <commit>}"
SHA="${2:?kullanım: e2e-database.sh <ikili-dizini> <commit>}"

readonly REPO_URL=https://github.com/erkanrzgc/kadran
readonly RUN_USER=kadran-e2e-db
readonly APP=e2edb
readonly SERVER="kadran_${APP}_db_0"
readonly REDIS="kadran_${APP}_redis_0"
readonly VOLUMES="/var/lib/kadran/volumes/$APP"
readonly WAIT=60
# Var olmayan bir commit: sürüm geçişinde "eski sürüm" yerine geçer.
readonly OLD_SHA=0123456789abcdef0123456789abcdef01234567

die() {
    echo "HATA: $*" >&2
    exit 1
}
[[ $EUID -eq 0 ]] || die "root gerekli"
[[ $SHA =~ ^[0-9a-f]{40}$ ]] || die "commit 40 haneli olmalı: $SHA"
# Temizlik bu adları siliyor; önceden varsa başkasınındır.
[[ ! -e $VOLUMES ]] || die "$VOLUMES zaten var"
[[ -z "$(docker ps -aq --filter "name=^kadran_${APP}_")" ]] || die "$APP konteyneri zaten var"
! id "$RUN_USER" >/dev/null 2>&1 || die "$RUN_USER kullanıcısı zaten var"

WORK="$(mktemp -d /tmp/kadran-e2e-db.XXXXXX)"
EXEC_PID="" DAEMON_PID=""
fail=0

ok() { printf '  ✓ %s\n' "$1"; }
bad() {
    printf '  ✗ %s\n' "$1" >&2
    fail=1
}
check() { [[ "$2" == "$3" ]] && ok "$1" || bad "$1 — beklenen '$2', alınan '$3'"; }
contains() { [[ "$3" == *"$2"* ]] && ok "$1" || bad "$1 — '$2' yok: $3"; }
lacks() { [[ "$3" != *"$2"* ]] && ok "$1" || bad "$1 — '$2' var"; }

# wait_for <komut…>: komut başarılı olana kadar en çok $WAIT saniye dener.
wait_for() {
    local end=$((SECONDS + WAIT))
    until "$@"; do
        ((SECONDS < end)) || return 1
        sleep 0.5
    done
}

stop_process() {
    [[ -n "$1" ]] || return 0
    kill "$1" 2>/dev/null
    wait "$1" 2>/dev/null
}

cleanup() {
    stop_process "$DAEMON_PID"
    stop_process "$EXEC_PID"
    if ((fail)); then
        echo "── kadrand günlüğü" && tail -n 40 "$WORK/kadrand.log"
        echo "── yürütücü günlüğü" && tail -n 20 "$WORK/exec.log"
        echo "── Postgres günlüğü" && docker logs --tail 20 "$SERVER"
        echo "── Redis günlüğü" && docker logs --tail 20 "$REDIS"
    fi >&2 2>&1
    docker ps -aq --filter "name=^kadran_${APP}_" | xargs -r docker rm -f >/dev/null 2>&1
    docker network rm "kadran-$APP" >/dev/null 2>&1
    docker image rm "kadran/$APP:$SHA" "kadran/$APP:$OLD_SHA" "kadran/$APP:redis-$SHA" >/dev/null 2>&1
    rm -rf "$VOLUMES" "$WORK"
    userdel "$RUN_USER"
}
trap cleanup EXIT

# İşlev değil dizi: işlev `&` ile koşunca $! kadrand'ı değil ara kabuğu verir,
# kill de kadrand'ı açık bırakırdı.
AS_USER=(env "HOME=$WORK/state" setpriv --reuid "$RUN_USER" --regid "$RUN_USER" --clear-groups --no-new-privs)
kadran() { "${AS_USER[@]}" "$WORK/bin/kadran" "$@"; }

start_kadrand() {
    rm -f "$WORK/state/api.sock"
    "${AS_USER[@]}" "$WORK/bin/kadrand" -socket "$WORK/state/api.sock" -db "$WORK/state/kadran.db" \
        -client-group "$RUN_USER" -exec-socket "$WORK/exec/exec.sock" \
        -vault-recipient "$WORK/vault.pub" >>"$WORK/kadrand.log" 2>&1 &
    DAEMON_PID=$!
    wait_for test -S "$WORK/state/api.sock" || {
        fail=1
        die "kadrand soketi açılmadı"
    }
}

started_at() { docker inspect "$SERVER" --format '{{.Id}} {{.State.StartedAt}}' 2>/dev/null; }
running() { [[ "$(docker inspect "$SERVER" --format '{{.State.Running}}' 2>/dev/null)" == true ]]; }
restarted_since() { running && [[ "$(started_at)" != "$1" ]]; }
sql() {
    docker exec -e "PGPASSWORD=$password" "$SERVER" psql -X -w -Atq -h 127.0.0.1 -U app -d app -c "$1" 2>&1
}
data_intact() { [[ "$(sql 'SELECT x FROM kalici')" == 42 ]]; }

# came_back <ad> <önceki başlangıç>
came_back() {
    if wait_for restarted_since "$2" && wait_for data_intact; then
        ok "$1: kalktı, veri yerinde"
    else
        bad "$1: $WAIT sn içinde veriyle kalkmadı"
    fi
}

echo "== Hazırlık"
mkdir "$WORK/git" && git -C "$WORK/git" init -q
# PR koşusundaki commit birleşme commit'idir. GitHub'dan çekilemiyorsa hata
# aşağıda "imaj derlenemedi" diye görünür, sebebi anlaşılmazdı.
git -C "$WORK/git" fetch -q --depth 1 "$REPO_URL" "$SHA" || die "$SHA GitHub'dan çekilemiyor"
ok "commit GitHub'dan çekilebiliyor"

useradd --system --user-group --no-create-home --shell /usr/sbin/nologin "$RUN_USER" || die "kullanıcı açılamadı"
chmod 0755 "$WORK"
install -d -m 0755 "$WORK/bin"
install -d -m 0700 -o "$RUN_USER" -g "$RUN_USER" "$WORK/state"
install -d -m 0750 -o root -g "$RUN_USER" "$WORK/exec"
install -m 0755 "$BIN"/{kadrand,kadran-exec,kadran,kadran-vault} "$WORK/bin/" || die "ikililer eksik"
"$WORK/bin/kadran-vault" -key "$WORK/vault.key" >"$WORK/vault.pub" || die "kasa anahtarı üretilemedi"
chmod 0644 "$WORK/vault.pub"

"$WORK/bin/kadran-exec" --socket "$WORK/exec/exec.sock" --journal "$WORK/exec-audit.log" \
    --vault-key "$WORK/vault.key" --allow-user "$RUN_USER" --owner-group "$RUN_USER" >"$WORK/exec.log" 2>&1 &
EXEC_PID=$!
wait_for test -S "$WORK/exec/exec.sock" || {
    fail=1
    die "yürütücü soketi açılmadı"
}
start_kadrand
TARGET="unix://$WORK/state/api.sock"
kadran app create -repo github.com/kadran-e2e/blog "$APP" "$TARGET" >/dev/null || {
    fail=1
    die "uygulama açılamadı"
}

echo "== Kurulum"
kadran db create "$APP" "$TARGET" >"$WORK/create" 2>&1
check "db create çıkış kodu" 0 "$?"
if ((fail)); then
    tail -n 30 "$WORK/create" >&2
    exit 1
fi
contains "hazır dedi" "The database of $APP is ready" "$(<"$WORK/create")"
out="$(kadran db status "$APP" "$TARGET" 2>&1)"
contains "durum: hazır" "Status    : ready" "$out"
contains "durum: çalışıyor" "Container : running" "$out"
contains "imaj bu commit'ten" "Kadran commit ${SHA:0:7}" "$out"
contains "DATABASE_URL eklendi" "DATABASE_URL" "$(kadran app show "$APP" "$TARGET" 2>&1)"
check "yeniden başlatma politikası (kaldıran yalnız kadrand)" no \
    "$(docker inspect "$SERVER" --format '{{.HostConfig.RestartPolicy.Name}}')"

password="$(docker inspect "$SERVER" --format '{{range .Config.Env}}{{println .}}{{end}}' |
    sed -n 's/^KADRAN_DB_APP_PASSWORD=//p')"
admin_password="$(docker inspect "$SERVER" --format '{{range .Config.Env}}{{println .}}{{end}}' |
    sed -n 's/^KADRAN_DB_ADMIN_PASSWORD=//p')"
[[ ${#password} -ge 32 && ${#admin_password} -ge 32 ]] || {
    fail=1
    die "parolalar okunamadı"
}
sql 'CREATE TABLE kalici(x int); INSERT INTO kalici VALUES (42)' >/dev/null
data_intact && ok "uygulama rolüyle yazıldı ve okundu" || bad "yazılan veri okunamadı"

echo "== Düşünce kalkma"
before="$(started_at)"
docker stop -t 30 "$SERVER" >/dev/null
came_back "durdurulan konteyner" "$before"
before="$(started_at)"
docker rm -f "$SERVER" >/dev/null
came_back "silinen konteyner" "$before"

echo "== kadrand kapalıyken duran veritabanı"
stop_process "$DAEMON_PID"
DAEMON_PID=""
before="$(started_at)"
docker stop -t 30 "$SERVER" >/dev/null
sleep 5
running && bad "kadrand yokken kalktı; yukarıdaki yeşiller bir şey kanıtlamıyor" || ok "kadrand yokken durmuş kaldı"
start_kadrand
came_back "kadrand açılınca" "$before"

echo "== Yedek"
backup_files() { find "$VOLUMES" -path "*/$APP/pgdump/*.dump" 2>/dev/null; }
contains "henüz yedek yok" "NO BACKUPS" "$(kadran db backups "$APP" "$TARGET" 2>&1)"
out="$(kadran db backup "$APP" "$TARGET" 2>&1)"
check "db backup çıkış kodu" 0 "$?"
name="$(grep -oE '[0-9]{8}T[0-9]{6}Z' <<<"$out" | head -n 1)"
check "döküm diskte" "$name.dump" "$(basename "$(backup_files)")"
contains "listede" "$name" "$(kadran db backups "$APP" "$TARGET" 2>&1)"
contains "durum yedeği gösteriyor" "own disk" "$(kadran db status "$APP" "$TARGET" 2>&1)"
check "iş konteyneri kalmadı" 1 "$(docker ps -aq --filter "name=^kadran_${APP}_" | wc -l)"

echo "== Geri yükleme"
sql 'DELETE FROM kalici; CREATE TABLE sonradan(x int)' >/dev/null
data_intact && bad "veri silinmedi, geri yükleme ölçülmedi"
kadran db restore "$APP" 20200101T000000Z "$TARGET" >/dev/null 2>&1
check "olmayan yedek reddedildi" 1 "$?"
sleep 1 # yedek adları saniyelik
kadran db restore "$APP" "$name" "$TARGET" >"$WORK/restore" 2>&1
check "db restore çıkış kodu" 0 "$?"
data_intact && ok "veri yedekteki" || bad "veri dönmedi: $(tail -n 5 "$WORK/restore")"
contains "sonradan açılan tablo yok" "does not exist" "$(sql 'SELECT * FROM sonradan')"
check "önceki halin yedeği de var" 2 "$(backup_files | wc -l)"

echo "== DATABASE_URL onarımı"
kadran app update -env-rm DATABASE_URL "$APP" "$TARGET" >/dev/null 2>&1
lacks "adres silindi" "DATABASE_URL" "$(kadran app show "$APP" "$TARGET" 2>&1)"
kadran db create "$APP" "$TARGET" >/dev/null 2>&1
contains "adres geri geldi" "DATABASE_URL" "$(kadran app show "$APP" "$TARGET" 2>&1)"

echo "== Sürüm geçişi"
# Kaydı ve imajı eski bir sürümden gelmiş gibi göster.
stop_process "$DAEMON_PID"
DAEMON_PID=""
docker tag "kadran/$APP:$SHA" "kadran/$APP:$OLD_SHA"
"${AS_USER[@]}" python3 - "$WORK/state/kadran.db" "$APP" "$OLD_SHA" <<'EOF' || bad "kayıt değiştirilemedi"
import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
with db:
    n = db.execute("UPDATE app_databases SET source_commit = ? WHERE app_id = ?", (sys.argv[3], sys.argv[2])).rowcount
db.close()
sys.exit(n != 1)
EOF
start_kadrand
contains "durum eski sürümü gösteriyor" "Kadran commit ${OLD_SHA:0:7}" "$(kadran db status "$APP" "$TARGET" 2>&1)"
before="$(started_at)"
kadran db upgrade "$APP" "$TARGET" >"$WORK/upgrade" 2>&1
check "db upgrade çıkış kodu" 0 "$?"
contains "durum yeni sürümü gösteriyor" "Kadran commit ${SHA:0:7}" "$(kadran db status "$APP" "$TARGET" 2>&1)"
restarted_since "$before" && wait_for data_intact && ok "yeni konteyner veriyle çalışıyor" ||
    bad "yükseltme: $(tail -n 5 "$WORK/upgrade")"

echo "== İmajı da silinmiş veritabanı"
docker rm -f "$SERVER" >/dev/null
docker image rm -f "kadran/$APP:$SHA" "kadran/$APP:$OLD_SHA" >/dev/null 2>&1
docker rm -f "$SERVER" >/dev/null 2>&1 # gözetmen arada kurmuş olabilir
sleep 5
running && bad "imajsız kalktı, onarım ölçülmedi" || ok "gözetmen imajsız kaldıramadı"
kadran db upgrade "$APP" "$TARGET" >"$WORK/repair" 2>&1
check "onarım çıkış kodu" 0 "$?"
wait_for data_intact && ok "imaj yeniden derlendi, veri yerinde" || bad "onarım: $(tail -n 5 "$WORK/repair")"

echo "== Aynı uygulamaya Redis"
before="$(started_at)"
kadran redis create "$APP" "$TARGET" >"$WORK/redis-create" 2>&1
check "redis create çıkış kodu" 0 "$?"
contains "hazır dedi" "The Redis server of $APP is ready" "$(<"$WORK/redis-create")"
contains "durum: çalışıyor" "Container : running" "$(kadran redis status "$APP" "$TARGET" 2>&1)"
shown="$(kadran app show "$APP" "$TARGET" 2>&1)"
contains "REDIS_URL eklendi" "REDIS_URL" "$shown"
contains "DATABASE_URL duruyor" "DATABASE_URL" "$shown"
redis_env() { docker inspect "$REDIS" --format '{{range .Config.Env}}{{println .}}{{end}}' | sed -n "s/^$1=//p"; }
redis_password="$(redis_env KADRAN_DB_APP_PASSWORD)"
redis_admin="$(redis_env KADRAN_DB_ADMIN_PASSWORD)"
[[ ${#redis_password} -ge 32 && ${#redis_admin} -ge 32 ]] || {
    fail=1
    die "Redis parolaları okunamadı"
}
redis_cli() { docker exec -e "REDISCLI_AUTH=$redis_password" "$REDIS" valkey-cli "$@" 2>&1; }
redis_intact() { [[ "$(redis_cli get kalici)" == 42 ]]; }
redis_id() { docker inspect "$REDIS" --format '{{.Id}} {{.State.StartedAt}}' 2>/dev/null; }
redis_back() { [[ -n "$(redis_id)" && "$(redis_id)" != "$1" ]] && redis_intact; }
check "yazıldı" OK "$(redis_cli set kalici 42)"
docker exec "$SERVER" getent hosts redis >/dev/null && ok "uygulama ağında redis adıyla bulunuyor" ||
    bad "redis adı çözülmüyor"
sleep 2 # günlük saniyede bir diske işleniyor
was="$(redis_id)"
docker kill "$REDIS" >/dev/null
wait_for redis_back "$was" && ok "öldürülen Redis veriyle kalktı" || bad "öldürülen Redis kalkmadı"
was="$(redis_id)"
docker rm -f "$REDIS" >/dev/null
wait_for redis_back "$was" && ok "silinen Redis veriyle kalktı" || bad "silinen Redis kalkmadı"
contains "yeniden kurulan Redis de parola istiyor" NOAUTH "$(docker exec "$REDIS" valkey-cli ping 2>&1)"
contains "app delete doğru komutu söylüyor" "kadran db delete" \
    "$(kadran app delete "$APP" "$TARGET" 2>&1)"
redis_files() { find "$VOLUMES" -path "*/$APP/redisdump/*.rdb" 2>/dev/null; }
contains "henüz Redis yedeği yok" "NO BACKUPS" "$(kadran redis backups "$APP" "$TARGET" 2>&1)"
kadran redis backup "$APP" "$TARGET" >"$WORK/redis-backup" 2>&1
check "redis backup çıkış kodu" 0 "$?"
name="$(grep -oE '[0-9]{8}T[0-9]{6}Z' "$WORK/redis-backup" | head -n 1)"
check "Redis yedeği diskte" "$name.rdb" "$(basename "$(redis_files)")"
contains "Redis yedeği listede" "$name" "$(kadran redis backups "$APP" "$TARGET" 2>&1)"
redis_volume() { docker inspect "$REDIS" --format '{{range .Mounts}}{{println .Source .Name}}{{end}}' | grep -oE 'redisdata-[0-9a-f]{16}' | head -n 1; }
first_volume="$(redis_volume)"
check "yedekten sonra değişti" OK "$(redis_cli set kalici 7)"
was="$(redis_id)"
kadran redis restore "$APP" 20200101T000000Z "$TARGET" >/dev/null 2>&1
check "olmayan yedek reddedildi" 1 "$?"
check "reddedilen geri yükleme Redis'e dokunmadı" "$was" "$(redis_id)"
kadran redis restore "$APP" "$name" "$TARGET" >"$WORK/redis-restore" 2>&1
check "redis restore çıkış kodu" 0 "$?"
redis_intact && ok "Redis verisi yedekteki" || bad "Redis verisi dönmedi: $(tail -n 5 "$WORK/redis-restore")"
[[ -n "$first_volume" && "$(redis_volume)" != "$first_volume" ]] && ok "ikinci diske geçti" ||
    bad "disk değişmedi: '$first_volume' '$(redis_volume)'"
contains "eski verinin yeri söylendi" "$first_volume" "$(<"$WORK/redis-restore")"
previous="$(grep -oE 'to go back: kadran redis restore [^ ]+ [0-9TZ]+' "$WORK/redis-restore" | grep -oE '[0-9]{8}T[0-9]{6}Z$')"
kadran redis restore "$APP" "$previous" "$TARGET" >>"$WORK/redis-restore" 2>&1
check "önceki hale dönüldü" 7 "$(redis_cli get kalici)"
check "yalnız iki veri diski var" 2 "$(find "$VOLUMES" -maxdepth 4 -type d -name 'redisdata-*' 2>/dev/null | wc -l)"
kadran redis restore "$APP" "$name" "$TARGET" >>"$WORK/redis-restore" 2>&1
was="$(redis_id)"
docker rm -f "$REDIS" >/dev/null
wait_for redis_back "$was" && ok "geri yüklenen Redis silinince aynı veriyle kalktı" || bad "geri yüklenen Redis kalkmadı"
kadran redis upgrade "$APP" "$TARGET" >"$WORK/redis-upgrade" 2>&1
check "redis upgrade çıkış kodu" 0 "$?"
redis_intact && ok "yükseltmeden sonra veri yerinde" || bad "yükseltme: $(tail -n 5 "$WORK/redis-upgrade")"
kept="$(redis_files | wc -l)"
was="$(redis_id)"
dump_dir="$(dirname "$(redis_files | head -n 1)")"
chmod 0555 "$dump_dir" # yazılamayan yedek diski
out="$(kadran redis delete "$APP" "$TARGET" 2>&1)"
check "yedek alınamayınca Redis silinmedi" 1 "$?"
contains "sebebi söylendi" "nothing was deleted" "$out"
chmod 0755 "$dump_dir"
check "reddedilen silme Redis'e dokunmadı" "$was" "$(redis_id)"
kadran redis delete "$APP" "$TARGET" >"$WORK/redis-delete" 2>&1
check "redis delete çıkış kodu" 0 "$?"
check "son Redis yedeği alındı" $((kept + 1)) "$(redis_files | wc -l)"
sleep 6 # gözetmen silineni geri getirmemeli
check "yalnız Postgres kaldı" "$SERVER" "$(docker ps -a --filter "name=^kadran_${APP}_" --format '{{.Names}}')"
check "Redis verisi diskte" 2 "$(find "$VOLUMES" -path '*/redisdata-*' -name '*.manifest' 2>/dev/null | wc -l)"
shown="$(kadran app show "$APP" "$TARGET" 2>&1)"
lacks "REDIS_URL kaldırıldı" "REDIS_URL" "$shown"
# Belgelenen kurtarma yolu: sil, kur, eski yedeği yükle.
kadran redis create "$APP" "$TARGET" >>"$WORK/redis-create" 2>&1
check "Redis yeniden kuruldu" 0 "$?"
kadran redis restore "$APP" "$name" "$TARGET" >>"$WORK/redis-restore" 2>&1
new_password="$(redis_env KADRAN_DB_APP_PASSWORD)"
check "silinen Redis'in yedeği yenisine yüklendi" 42 \
    "$(docker exec -e "REDISCLI_AUTH=$new_password" "$REDIS" valkey-cli get kalici 2>&1)"
kadran redis delete "$APP" "$TARGET" >>"$WORK/redis-delete" 2>&1
check "yeniden silindi" 0 "$?"
shown="$(kadran app show "$APP" "$TARGET" 2>&1)"
contains "DATABASE_URL yine duruyor" "DATABASE_URL" "$shown"
[[ "$(started_at)" == "$before" ]] && data_intact && ok "Redis işleri Postgres'e dokunmadı" ||
    bad "Postgres yeniden başladı ya da verisi değişti"

echo "== Silme"
kept="$(backup_files | wc -l)"
before="$(started_at)"
dump_dir="$(dirname "$(backup_files | head -n 1)")"
chmod 0555 "$dump_dir" # yazılamayan yedek diski
kadran db delete "$APP" "$TARGET" >"$WORK/refused" 2>&1
check "yedek alınamayınca silinmedi" 1 "$?"
contains "sebebi söylendi" "nothing was deleted" "$(<"$WORK/refused")"
chmod 0755 "$dump_dir"
[[ "$(started_at)" == "$before" ]] && data_intact && ok "reddedilen silme konteynere dokunmadı" ||
    bad "reddedilen silmeden sonra veritabanı aynı değil"
out="$(kadran db delete "$APP" "$TARGET" 2>&1)"
check "db delete çıkış kodu" 0 "$?"
check "son yedek alındı" $((kept + 1)) "$(backup_files | wc -l)"
check "veritabanı silinince yedekler listede" $((kept + 1)) "$(kadran db backups "$APP" "$TARGET" 2>&1 | grep -cE '^[0-9]{8}T')"
contains "diskte kalan veri söylendi" "IS STILL ON DISK" "$out"
# Gözetmen iki saniyede bir bakıyor; silineni geri getirmemeli.
sleep 6
check "konteyner kalmadı" "" "$(docker ps -aq --filter "name=^kadran_${APP}_")"
check "veri dizini diskte" 1 "$(find "$VOLUMES" -path '*/pgdata-*/data/PG_VERSION' 2>/dev/null | wc -l)"
lacks "DATABASE_URL kaldırıldı" "DATABASE_URL" "$(kadran app show "$APP" "$TARGET" 2>&1)"
kadran db status "$APP" "$TARGET" >/dev/null 2>&1
check "durum artık veritabanı bulmuyor" 1 "$?"

echo "== Kayıtlar"
kadran audit verify "$TARGET" >"$WORK/verify" 2>&1
check "iki denetim zinciri de sağlam" 0 "$?"
if grep -aqF -e "$password" -e "$admin_password" -e "$redis_password" -e "$redis_admin" -e "$new_password" \
    "$WORK"/{create,redis-create,redis-backup,redis-restore,redis-upgrade,redis-delete,restore,upgrade,repair,kadrand.log,exec.log,exec-audit.log}; then
    bad "parola günlükte ya da çıktıda"
else
    ok "parola günlüklerde ve kurulum çıktısında yok"
fi

((fail == 0)) && echo "Veritabanı uçtan uca denetimi geçti."
exit "$fail"
