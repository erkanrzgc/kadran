#!/usr/bin/env bash
# deploy/postgres imajını, yürütücünün konteynere verdiği kısıtlarla sınar
# (K-171): kurulum, giriş, kapanış ve yarıda kesilen kurulumdan dönüş.
#
# Kullanım: bash scripts/check-postgres-image.sh [bağlam-dizini]
# Yalnız kendi etiketini taşıyan konteyner, disk ve ağları siler.
set -Eeuo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash konteyner yollarını çevirmesin

context="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
command -v cygpath >/dev/null && context="$(cygpath -m "$context")"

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

# start <ad>: sunucuyu kendi diski ve ağıyla başlatır (varsa aynılarını kullanır).
start() {
    docker volume create --label "$LABEL" "$NAME-$1" >/dev/null
    docker network inspect "$NAME-$1" >/dev/null 2>&1 ||
        docker network create --label "$LABEL" "$NAME-$1" >/dev/null
    docker run -d --name "$NAME-$1" --label "$LABEL" "${LIMITS[@]}" \
        --network "$NAME-$1" --network-alias db -v "$NAME-$1:$MOUNT" \
        -e KADRAN_DB_MODE=server -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" \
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

echo "== Bağlı istemci varken kapanış"
query ana 'CREATE TABLE kalici(x int); INSERT INTO kalici VALUES (42)' >/dev/null
query ana 'SELECT pg_sleep(300)' >/dev/null 2>&1 &
sleep 1
[[ "$(query ana "SELECT count(*) FROM pg_stat_activity WHERE query LIKE 'SELECT pg_sleep%'")" == 1 ]] ||
    bad "istemci bağlı değil, kapanış ölçülmedi"
SECONDS=0
docker stop -t 30 "$NAME-ana" >/dev/null
took=$SECONDS
wait || true
code="$(docker inspect "$NAME-ana" --format '{{.State.ExitCode}}')"
if [[ "$code" == 0 && $took -lt 15 ]] && docker logs "$NAME-ana" 2>&1 | grep -q "database system is shut down"; then
    ok "düzgün kapandı ($took sn)"
else
    bad "düzgün kapanmadı (çıkış $code, $took sn)"
fi
docker start "$NAME-ana" >/dev/null
[[ "$(login ana)" == "$token" && "$(query ana 'SELECT x FROM kalici')" == 42 ]] &&
    ok "yeniden başlayınca veri yerinde" || bad "veri kayboldu"
docker rm -f "$NAME-ana" >/dev/null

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
