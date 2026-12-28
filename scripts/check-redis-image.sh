#!/usr/bin/env bash
# deploy/redis imajını, yürütücünün konteynere verdiği kısıtlarla sınar
# (K-172): kurulum, giriş, çökme, dolu bellek, kaybolan veri, izinler, kuyruk, yedek,
# geri yükleme.
#
# Kullanım: bash scripts/check-redis-image.sh [bağlam-dizini]
# Yalnız kendi etiketini taşıyan konteyner, disk ve ağları siler.
set -Eeuo pipefail
export MSYS_NO_PATHCONV=1 # Git Bash konteyner yollarını çevirmesin

repo="$(cd "$(dirname "$0")/.." && pwd)"
context="${1:-$repo}"
if command -v cygpath >/dev/null; then
    context="$(cygpath -m "$context")"
    repo="$(cygpath -m "$repo")"
fi

readonly NAME="kadran-redischeck-$$"
readonly LABEL="kadran.redischeck=$NAME"
# internal/dockerdrv/container.go ile aynı kısıtlar; bellek ve CPU, `redis
# create` varsayılanları.
readonly LIMITS=(--cap-drop ALL --security-opt no-new-privileges:true
    --pids-limit 512 --memory 128m --cpus 0.5 --restart no)
readonly KILL_AFTER=(0.1 0.3 0.6 1 1.5)
# Ortasında öldürülecek işler yavaşlatılır: hızlı bir makinede öldürmeden
# bitiyorlardı.
readonly SLOW=(--cpus 0.05)
readonly NODE_IMAGE=node:22-slim BULLMQ=5.34.0

secret() { od -An -N16 -tx1 /dev/urandom | tr -d ' \n'; }
admin_password="$(secret)"
app_password="$(secret)"
token="$(secret)"
work="$(mktemp -d)"

ok() { echo "  ✓ $*"; }
bad() {
    echo "  ✗ $*"
    touch "$work/basarisiz" # bölümler ayrı süreçlerde koşuyor
}
# expect <ad> <beklenen> <gelen>
expect() { if [[ "$3" == "$2" ]]; then ok "$1"; else bad "$1: '$2' bekleniyordu, '$3' geldi"; fi; }

cleanup() {
    docker ps -aq --filter "label=$LABEL" | xargs -r docker rm -f >/dev/null 2>&1 || true
    docker volume ls -q --filter "label=$LABEL" | xargs -r docker volume rm >/dev/null 2>&1 || true
    docker network ls -q --filter "label=$LABEL" | xargs -r docker network rm >/dev/null 2>&1 || true
    docker image rm "$NAME" "$NAME-kuyruk" >/dev/null 2>&1 || true
    rm -rf "${work:?}"
}
trap cleanup EXIT

# start <ad> [tür] [ek docker seçeneği…]: sunucuyu kendi diski ve ağıyla
# başlatır (varsa aynılarını kullanır). Yalnız `ana` bu makinenin yerel
# adresinde port açar: yoklama testi dışarıdan bağlanıyor.
start() {
    local name="$1" mode="${2:-server}" publish=()
    shift $(($# < 2 ? $# : 2))
    [[ "$name" != ana ]] || publish=(-p 127.0.0.1::6379)
    docker volume create --label "$LABEL" "$NAME-$name" >/dev/null
    docker network inspect "$NAME-$name" >/dev/null 2>&1 ||
        docker network create --label "$LABEL" "$NAME-$name" >/dev/null
    docker run -d --name "$NAME-$name" --label "$LABEL" "${LIMITS[@]}" \
        --network "$NAME-$name" --network-alias redis -v "$NAME-$name:/data" \
        ${publish[@]+"${publish[@]}"} -e "KADRAN_DB_MODE=$mode" -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" \
        -e "KADRAN_DB_APP_PASSWORD=$app_password" "$@" "$NAME" >/dev/null
}

# login <ad> [parola]: iş konteyneri; gerçek giriş başarılıysa iş değerini yazar.
login() {
    docker run --rm --label "$LABEL" "${LIMITS[@]}" --network "$NAME-$1" \
        -e KADRAN_DB_MODE=check -e "KADRAN_DB_APP_PASSWORD=$app_password" \
        -e "KADRAN_DB_JOB_TOKEN=$token" "$NAME" 2>"$work/$1.err" | tail -n 1
}

# cli <ad> <komut…>: uygulama kullanıcısıyla koşar. admin aynısı, yöneticiyle.
# Reddedilen komutta valkey-cli'nin çıkış kodu komuta göre değişiyor; yanıta bakılır.
cli() { docker exec -e "REDISCLI_AUTH=$app_password" "$NAME-$1" timeout 30 valkey-cli "${@:2}" 2>&1 || true; }
admin() { docker exec -e "REDISCLI_AUTH=$admin_password" "$NAME-$1" timeout 30 valkey-cli --user kadran_admin "${@:2}" 2>&1 || true; }

# fill <ad>: belleği doldurur, son yanıtı yazar. Her yazma ayrı komut: sınıra
# komut başlarken bakılıyor, tek bir Lua betiği onu aşabilir ve çekirdek
# sunucuyu öldürür (ölçüldü).
fill() {
    docker exec -e "REDISCLI_AUTH=$app_password" "$NAME-$1" bash -c '
        value="$(printf "%010000d" 0)"
        for ((i = 0; i < 10000; i++)); do printf "SET d:%d %s\n" "$i" "$value"; done | valkey-cli' 2>&1 |
        grep . | tail -n 1
}

# ready <ad>: uygulama yazıp okuyabilene kadar bekler, 60 sn'de vazgeçer.
ready() {
    for _ in {1..300}; do
        [[ "$(cli "$1" ping)" != PONG ]] || return 0
        sleep 0.2
    done
    return 1
}
# gone <ad>: konteyner kendisi kapandıysa çıkış kodunu yazar.
gone() { timeout 60 docker wait "$NAME-$1" 2>/dev/null || echo "kapanmadı"; }

echo "== İmaj"
docker build -q -t "$NAME" -f "$context/deploy/redis/Dockerfile" "$context" >/dev/null
ok "derlendi"

# Sunucunun kendisi: adımlar aynı veriyi sırayla kullanıyor.
server_checks() {
    echo "== Kurulum ve giriş"
    start ana
    expect "iş konteyneri giriş yaptı" "$token" "$(login ana)"
    expect "etkin yetenek yok" 0000000000000000 \
        "$(docker exec "$NAME-ana" sed -n 's/^CapEff:\t//p' /proc/1/status)"
    expect "bellek sınırı konteynerinkinin %62,5'i" 83886080 \
        "$(admin ana config get maxmemory | tail -n 1)"
    expect "dolunca silme yok" noeviction "$(admin ana config get maxmemory-policy | tail -n 1)"
    expect "günlük açık" yes "$(admin ana config get appendonly | tail -n 1)"
    expect "parolasız giriş yok" "NOAUTH Authentication required." "$(docker exec "$NAME-ana" valkey-cli ping 2>&1)"
    if { docker logs "$NAME-ana"; docker exec "$NAME-ana" bash -c 'cat /proc/1/environ /proc/1/cmdline /tmp/kadran-*'; } 2>&1 |
        grep -aqe "$admin_password" -e "$app_password"; then
        bad "parola günlükte, ortamda ya da yapılandırmada"
    else
        ok "parola günlükte, ortamda ve yapılandırmada yok"
    fi

    echo "== İzinler"
    for command in "config set maxmemory 0" "shutdown nosave" "replicaof 10.0.0.1 6379" "sync" "acl list" \
        "monitor" "module list" "debug sleep 0" "save" "migrate 10.0.0.1 6379 k 0 100" "failover" \
        "restore k 0 x" "restore-asking k 0 x"; do
        # shellcheck disable=SC2086 # komut sözcüklerine ayrılmalı
        out="$(cli ana $command)"
        # debug yapılandırmayla kapalı; yanıtı yetkiden önce geliyor.
        if [[ "$out" == *"NOPERM "* || "$out" == *"DEBUG command not allowed"* ]]; then ok "reddedildi: $command"; else bad "$command: $out"; fi
    done
    expect "Lua ve bilgi komutları açık" "1 noeviction" \
        "$(cli ana eval 'return 1' 0) $(cli ana config get maxmemory-policy | tail -n 1)"

    echo "== Sağlık yoklaması"
    # Testin koştuğu çıktıdan aranıyor: atlanan test de "ok" yazar.
    if KADRAN_REDIS_ADDR="$(docker port "$NAME-ana" 6379/tcp | head -n 1)" \
        go test -C "$repo" -count=1 -v -run '^TestProbeRealRedis$' ./internal/dbsetup/ >"$work/probe" 2>&1 &&
        grep -q '^--- PASS: TestProbeRealRedis' "$work/probe"; then
        ok "yoklama parola sorusunu tanıdı"
    else
        bad "yoklama: $(tail -n 5 "$work/probe")"
    fi

    echo "== Çökme"
    cli ana eval "for i=1,50000 do redis.call('set','k:'..i,i) end return 'tamam'" 0 >/dev/null
    sleep 1.5 # günlük saniyede bir diske işleniyor
    docker kill "$NAME-ana" >/dev/null
    docker start "$NAME-ana" >/dev/null
    ready ana || bad "çökmeden sonra açılmadı"
    expect "SIGKILL sonrası anahtarlar yerinde" 50000 "$(cli ana dbsize)"
    docker stop -t 50 "$NAME-ana" >/dev/null
    expect "durdurma sinyaliyle düzgün kapandı" 0 "$(docker inspect "$NAME-ana" --format '{{.State.ExitCode}}')"
    docker rm "$NAME-ana" >/dev/null
    start ana existing
    ready ana || bad "yeni konteyner açılmadı"
    expect "yeni konteyner aynı veriyle açıldı" 50000 "$(cli ana dbsize)"
    expect "yeni konteyner de parola istiyor" "NOAUTH Authentication required." \
        "$(docker exec "$NAME-ana" valkey-cli ping 2>&1)"

    echo "== Dolu bellek"
    out="$(fill ana)"
    [[ "$out" == *OOM* ]] && ok "dolunca yazma reddedildi" || bad "dolu bellekte yanıt: ${out:0:120}"
    full="$(cli ana dbsize)"
    admin ana bgrewriteaof >/dev/null
    for _ in {1..100}; do
        [[ "$(admin ana info persistence)" == *aof_rewrite_in_progress:1* ]] || break
        sleep 0.2
    done
    [[ "$(admin ana info persistence)" == *aof_last_bgrewrite_status:ok* ]] && ok "doluyken günlük küçültüldü" ||
        bad "doluyken günlük küçültülemedi"
    expect "anahtar kaybı yok" "$full" "$(cli ana dbsize)"
    expect "çekirdek konteyneri öldürmedi" "false true" \
        "$(docker inspect "$NAME-ana" --format '{{.State.OOMKilled}} {{.State.Running}}')"
    echo "  · vm.overcommit_memory=$(docker exec "$NAME-ana" cat /proc/sys/vm/overcommit_memory)"

}

data_checks() {
    echo "== Ağ"
    # Hedef `ana` değil: Docker, dışarı port açılan bir konteynere başka ağlardan
    # da izin veriyor (ölçüldü). Kadran hiç port açmıyor.
    start komsu
    start yabanci
    ready komsu && ready yabanci || bad "ağ denetiminin sunucuları açılmadı"
    address="$(docker inspect "$NAME-komsu" --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}')"
    reach() { docker exec "$NAME-$1" timeout 3 valkey-cli -h "$address" ping 2>&1 || true; }
    expect "aynı ağdan ulaşılıyor (kontrol)" "NOAUTH Authentication required." "$(reach komsu)"
    expect "başka ağdan ulaşılmıyor" "" "$(reach yabanci)"

    echo "== Kaybolan veri"
    start bos existing
    expect "boş diskte existing açılmıyor" 1 "$(gone bos)"
    start kayip
    ready kayip || bad "kurulum bitmedi"
    docker exec "$NAME-kayip" rm -r /data/appendonlydir
    docker kill "$NAME-kayip" >/dev/null
    docker start "$NAME-kayip" >/dev/null
    expect "verisi kaybolan sunucu boş açılmıyor" 1 "$(gone kayip)"
    start parolasiz server -e KADRAN_DB_APP_PASSWORD=
    expect "parola verilmezse açılmıyor" 1 "$(gone parolasiz)"

    echo "== Yarıda kesilen kurulum"
    for after in "${KILL_AFTER[@]}"; do
        start "kes$after"
        sleep "$after"
        docker kill "$NAME-kes$after" >/dev/null 2>&1 || true
        docker rm "$NAME-kes$after" >/dev/null
        start "kes$after"
        if ready "kes$after"; then ok "$after sn'de kesildi, yeniden kalktı"; else bad "$after sn'de kesilince kalkmadı"; fi
    done

}

queue_checks() {
    echo "== Gerçek kuyruk kitaplığı (BullMQ $BULLMQ)"
    start kuyruk
    ready kuyruk || bad "kuyruk sunucusu açılmadı"
    docker build -q -t "$NAME-kuyruk" - >/dev/null <<DOCKER
FROM $NODE_IMAGE
WORKDIR /app
RUN npm init -y >/dev/null && npm install --no-audit --no-fund --ignore-scripts bullmq@$BULLMQ >/dev/null
DOCKER
    cat >"$work/kuyruk.js" <<'JS'
const { Queue, Worker, QueueEvents } = require('bullmq');
const connection = { host: 'redis', port: 6379, password: process.env.PAROLA, maxRetriesPerRequest: null };
(async () => {
  const queue = new Queue('is', { connection });
  const events = new QueueEvents('is', { connection });
  const worker = new Worker('is', async (job) => job.data.n * 2, { connection });
  await Promise.all([events.waitUntilReady(), worker.waitUntilReady()]);
  const job = await queue.add('kat', { n: 21 }, { delay: 200, attempts: 2 });
  const result = await job.waitUntilFinished(events, 20000);
  const workers = await queue.getWorkers();
  const counts = await queue.getJobCounts('completed', 'failed');
  console.log(`sonuc=${result} isci=${workers.length} biten=${counts.completed} hatali=${counts.failed}`);
  await Promise.all([worker.close(), events.close(), queue.close()]);
  process.exit(0);
})().catch((err) => { console.log('HATA ' + err.message); process.exit(1); });
JS
    expect "iş kuyruğa girdi, işlendi, işçi görüldü" "sonuc=42 isci=1 biten=1 hatali=0" \
        "$(docker run --rm -i --label "$LABEL" --network "$NAME-kuyruk" -e "PAROLA=$app_password" \
            "$NAME-kuyruk" timeout 60 node - <"$work/kuyruk.js" 2>&1 | tail -n 1)"
}

# backup <ad> <yedek-adı> [docker seçeneği…]: yedek işi, kendi diskiyle.
backup() {
    docker run --rm --label "$LABEL" "${LIMITS[@]}" --network "$NAME-$1" -v "$NAME-$1-yedek:/data" \
        -e KADRAN_DB_MODE=backup -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" \
        -e "KADRAN_DB_JOB_TOKEN=$token" -e "KADRAN_DB_BACKUP_NAME=$2" "${@:3}" "$NAME" 2>"$work/$1.yedek"
}
finished() { [[ "$(tail -n 1 <<<"$1")" == "$token" ]]; }
# on_dumps <ad> <komut>: yedek diskinde kabuk komutu.
on_dumps() { docker run --rm --label "$LABEL" --network none -v "$NAME-$1-yedek:/data" --entrypoint bash "$NAME" -c "cd /data; $2"; }

# Bütün anahtarların adından ve değerinden tek özet.
readonly DIGEST='local keys = redis.call("keys", "*") table.sort(keys) local sum = ""
for _, k in ipairs(keys) do
  local t, v = redis.call("type", k).ok, nil
  if t == "string" then v = redis.call("get", k) else v = table.concat(redis.call("lrange", k, 0, -1), ",") end
  sum = redis.sha1hex(sum .. k .. "=" .. v)
end return #keys .. " " .. sum'
# loaded <ad> <yedek-adı> <komut…>: yedeği boş bir sunucuya yükler ve orada sorar.
loaded() {
    docker run --rm --label "$LABEL" --network none -v "$NAME-$1-yedek:/data:ro" --entrypoint bash "$NAME" -c '
        cp "/data/$1.rdb" /tmp/dump.rdb
        valkey-server --port 7000 --dir /tmp --save "" --appendonly no --daemonize yes >/dev/null
        for _ in {1..100}; do [[ "$(valkey-cli -p 7000 ping 2>&1)" == PONG ]] && break; sleep 0.1; done
        valkey-cli -p 7000 "${@:2}"' - "${@:2}"
}

backup_checks() {
    echo "== Yedek"
    start yedek
    ready yedek || bad "yedeklenecek sunucu açılmadı"
    docker volume create --label "$LABEL" "$NAME-yedek-yedek" >/dev/null
    local out before line real i
    out="$(backup yedek 20251231T000000Z || true)"
    finished "$out" && ok "boş Redis yedeklendi" || bad "boş yedek: $(tail -n 3 "$work/yedek.yedek")"
    cli yedek eval "for i=1,20000 do redis.call('set','k:'..i,'deger '..i) end redis.call('rpush','liste','bir','iki')" 0 >/dev/null
    before="$(cli yedek eval "$DIGEST" 0)"
    out="$(backup yedek 20260101T000000Z || true)"
    line="$(grep " 20260101T000000Z " <<<"$out" || true)"
    real="$(on_dumps yedek 'echo "$(stat -c %s 20260101T000000Z.rdb) $(sha256sum <20260101T000000Z.rdb | cut -d " " -f 1)"')"
    finished "$out" && [[ "$line" == "$token 20260101T000000Z $real" ]] && ok "alındı, boyutu ve özeti doğru" ||
        bad "yedek: '$line' / '$real' $(tail -n 3 "$work/yedek.yedek")"
    [[ "$before" == 20001\ * ]] || bad "tohum verisi yazılamadı: $before"
    expect "yeni sunucuya yüklenen veri aynı" "$before" "$(loaded yedek 20260101T000000Z eval "$DIGEST" 0)"

    out="$(backup yedek 20260101T000000Z || true)"
    ! finished "$out" && grep -q "already exists" "$work/yedek.yedek" && ok "aynı adın üstüne yazılmıyor" || bad "aynı ad: '$out'"
    out="$(backup yedek ../kotu || true)"
    ! finished "$out" && ok "kötü ad reddedildi" || bad "kötü ad kabul edildi"
    out="$(backup yedek 20260102T000000Z -e KADRAN_DB_ADMIN_PASSWORD=yanlis || true)"
    ! finished "$out" && grep -q WRONGPASS "$work/yedek.yedek" && ok "yanlış parolayla başarısız" || bad "yanlış parola: '$out'"
    out="$(docker run --rm --label "$LABEL" "${LIMITS[@]}" --network "$NAME-yedek" \
        --tmpfs /data:size=100k,uid=999,gid=999 -e KADRAN_DB_MODE=backup \
        -e "KADRAN_DB_ADMIN_PASSWORD=$admin_password" -e "KADRAN_DB_JOB_TOKEN=$token" \
        -e KADRAN_DB_BACKUP_NAME=20260102T000000Z "$NAME" 2>&1 || true)"
    ! finished "$out" && grep -qE "short write|No space left on device" <<<"$out" && ok "dolu diskte başarısız" || bad "dolu disk: '$out'"

    # Birlikte artan iki sayaç: yedek tek bir ana aitse eşittirler.
    docker exec -d -e "REDISCLI_AUTH=$app_password" "$NAME-yedek" bash -c '
        while :; do echo "EVAL \"redis.call(\\\"incr\\\",\\\"a\\\") return redis.call(\\\"incr\\\",\\\"b\\\")\" 0"; done | valkey-cli >/dev/null'
    sleep 1
    out="$(backup yedek 20260102T000000Z || true)"
    finished "$out" || bad "yazılırken yedek: $(tail -n 3 "$work/yedek.yedek")"
    read -r -d '' a b < <(loaded yedek 20260102T000000Z mget a b; printf '\0') || true
    now="$(cli yedek get a)"
    [[ "$a" =~ ^[0-9]+$ && "$a" == "$b" && "$now" -gt "$a" ]] && ok "yazılırken alınan yedek tutarlı ($a, sonra $now)" ||
        bad "sayaçlar: '$a' '$b', şimdi '$now'"
    docker exec "$NAME-yedek" pkill -f 'while :' >/dev/null 2>&1 || true
    docker restart -t 50 "$NAME-yedek" >/dev/null
    ready yedek || bad "yeniden başlamadı"

    before="$(on_dumps yedek 'sha256sum *.rdb')"
    local killed=0 status
    for after in 0.3 0.6 0.9; do
        backup yedek 20260103T000000Z "${SLOW[@]}" --name "$NAME-is$after" >/dev/null 2>&1 &
        sleep "$after"
        docker kill "$NAME-is$after" >/dev/null 2>&1 || true
        status=0
        wait "$!" || status=$?
        ((status != 137)) || killed=$((killed + 1))
        [[ "$(on_dumps yedek 'sha256sum $(ls *.rdb | grep -v 20260103)')" == "$before" ]] ||
            bad "$after sn'de öldürülen iş eski yedekleri bozdu"
        on_dumps yedek 'rm -f 20260103*.rdb 20260103*.sha256'
    done
    ((killed > 0)) && ok "öldürülen $killed iş eski yedeklere dokunmadı" || bad "hiçbir iş öldürülemedi"
    # Öldürülen işten kalan yarım dosya; aşağıdaki sayım silindiğini gösterir.
    on_dumps yedek 'echo yarim >20260103T000000Z.rdb.tmp'

    out="$(fill yedek)"
    [[ "$out" == *OOM* ]] || bad "bellek dolmadı: ${out:0:120}"
    for i in 3 4 5 6 7; do
        finished "$(backup yedek "2026010${i}T000000Z")" || bad "dolu bellekte $i. yedek: $(tail -n 3 "$work/yedek.yedek")"
    done
    expect "bellek doluyken yedeklendi, çekirdek öldürmedi" "false true" \
        "$(docker inspect "$NAME-yedek" --format '{{.State.OOMKilled}} {{.State.Running}}')"
    expect "en yeni yedi yedek kaldı, artık yok" \
        "20260101T000000Z 20260102T000000Z 20260103T000000Z 20260104T000000Z 20260105T000000Z 20260106T000000Z 20260107T000000Z 14" \
        "$(on_dumps yedek 'ls *.rdb | sed s/.rdb// | tr "\n" " "; ls -A | wc -l')"
    out="$(backup yedek 20250101T000000Z -e KADRAN_DB_KEEP_BACKUP=20260101T000000Z || true)"
    expect "saati geri kalmış yeni yedek ve korunan yedek silinmedi" "2" \
        "$(grep -cE " (20250101|20260101)T000000Z " <<<"$out")"
}

# load_into <disk> <yedek-adı> <özet> [seçenek…]: `donus` sunucusunun yedeğini
# <disk> adlı sunucunun diskine kurar.
load_into() {
    docker volume create --label "$LABEL" "$NAME-$1" >/dev/null
    docker run --rm --label "$LABEL" "${LIMITS[@]}" --network none -v "$NAME-$1:/data" \
        -v "$NAME-donus-yedek:/backups:ro" -e KADRAN_DB_MODE=load -e "KADRAN_DB_JOB_TOKEN=$token" \
        -e "KADRAN_DB_BACKUP_NAME=$2" -e "KADRAN_DB_BACKUP_SHA256=$3" "${@:4}" "$NAME" 2>"$work/$1.yukle"
}
sum_of() { on_dumps donus "sha256sum <$1.rdb | cut -d ' ' -f 1"; }

restore_checks() {
    echo "== Geri yükleme"
    start donus
    ready donus || bad "yedeklenecek sunucu açılmadı"
    docker volume create --label "$LABEL" "$NAME-donus-yedek" >/dev/null
    local out before dumps sum after killed=0 status reason
    finished "$(backup donus 20251231T000000Z)" || bad "boş yedek alınamadı"
    finished "$(load_into bosyedek 20251231T000000Z "$(sum_of 20251231T000000Z)")" && ok "boş yedek yüklendi" ||
        bad "boş yedek: $(tail -n 2 "$work/bosyedek.yukle")"

    cli donus eval "for i=1,20000 do redis.call('set','k:'..i,'deger '..i) end redis.call('rpush','liste','bir','iki')" 0 >/dev/null
    cli donus function load "#!lua name=benim
redis.register_function('benim', function() return 7 end)" >/dev/null
    before="$(cli donus eval "$DIGEST" 0)"
    [[ "$before" == 20001\ * ]] || bad "tohum verisi yazılamadı: $before"
    # Süresi 40 sn boyunca sürekli dolan anahtarlar: bir kısmı yüklemeden önce,
    # bir kısmı yükleme sürerken dolar. İkinci veritabanı da sayılmalı.
    cli donus -n 1 eval "for i=1,8000 do redis.call('set','e:'..i,i,'px',i*5) end redis.call('set','kalan','bir')" 0 >/dev/null
    finished "$(backup donus 20260101T000000Z)" || bad "yedek alınamadı"
    sum="$(sum_of 20260101T000000Z)"
    dumps="$(on_dumps donus 'sha256sum *')"

    for after in 0.7 1.5 2.5; do
        load_into yeni 20260101T000000Z "$sum" "${SLOW[@]}" --name "$NAME-yukle$after" >/dev/null 2>&1 &
        sleep "$after"
        docker kill "$NAME-yukle$after" >/dev/null 2>&1 || true
        status=0
        wait "$!" || status=$?
        ((status != 137)) || killed=$((killed + 1))
    done
    ((killed > 0)) || bad "hiçbir yükleme öldürülemedi"
    out="$(load_into yeni 20260101T000000Z "$sum" || true)"
    finished "$out" && ok "$killed kez öldürüldükten sonra yüklendi" || bad "yükleme: $(tail -n 3 "$work/yeni.yukle")"
    expect "yedekler ve çalışan sunucu değişmedi" "$dumps $before" "$(on_dumps donus 'sha256sum *') $(cli donus eval "$DIGEST" 0)"

    start yeni existing
    ready yeni || bad "geri yüklenen veri açılmadı: $(docker logs --tail 5 "$NAME-yeni" 2>&1)"
    expect "geri yüklenen veri aynı" "$before" "$(cli yeni eval "$DIGEST" 0)"
    expect "ikinci veritabanı ve işlevler de geldi" "bir 7" "$(cli yeni -n 1 get kalan) $(cli yeni fcall benim 0)"
    cli yeni set sonra 1 >/dev/null
    sleep 2
    docker kill "$NAME-yeni" >/dev/null
    docker start "$NAME-yeni" >/dev/null
    ready yeni || bad "geri yüklenen sunucu çökmeden sonra açılmadı"
    expect "geri yüklenen sunucu yazdığını koruyor" 1 "$(cli yeni get sonra)"

    # Bozuk dosyaların özeti doğru verilir: reddeden özet değil, okuma olmalı.
    on_dumps donus 'head -c 200000 20260101T000000Z.rdb >20260102T000000Z.rdb
        cp 20260101T000000Z.rdb 20260103T000000Z.rdb
        printf BOZUK | dd of=20260103T000000Z.rdb bs=1 seek=150000 conv=notrunc 2>/dev/null'
    # Yükleme diskinde önceki verinin durduğu geri yükleme.
    in_red() { docker run --rm --label "$LABEL" --network none -v "$NAME-red:/data" --entrypoint bash "$NAME" -c "$1"; }
    docker volume create --label "$LABEL" "$NAME-red" >/dev/null
    in_red 'echo eski >/data/onceki'
    refused() { # <ad> <yedek> <özet> <beklenen sebep>
        out="$(load_into red "$2" "$3" || true)"
        # Boş çıktı: diski boşaltmaya başladığını bildirmedi.
        [[ -z "$out" ]] && grep -q "$4" "$work/red.yukle" && ok "$1 reddedildi" ||
            bad "$1: '$out' $(tail -n 2 "$work/red.yukle")"
    }
    refused "yanlış özet" 20260101T000000Z "$(sum_of 20260102T000000Z)" "does not match its checksum"
    refused "yarım yedek" 20260102T000000Z "$(sum_of 20260102T000000Z)" "is damaged"
    refused "bozuk yedek" 20260103T000000Z "$(sum_of 20260103T000000Z)" "is damaged"
    refused "olmayan yedek" 20200101T000000Z "$sum" "is not on disk"
    expect "reddedilen yedek önceki veriyi silmedi" eski "$(in_red 'cat /data/*')"
    out="$(docker run --rm --label "$LABEL" "${LIMITS[@]}" --network none -v "$NAME-red:/data" \
        -e KADRAN_DB_MODE=discard -e "KADRAN_DB_JOB_TOKEN=$token" "$NAME")"
    expect "vazgeçilen yükleme boşaltıldı" "$token 0" \
        "$out $(in_red 'ls -A /data | wc -l')"

    out="$(fill donus)"
    [[ "$out" == *OOM* ]] || bad "bellek dolmadı: ${out:0:120}"
    finished "$(backup donus 20260104T000000Z)" || bad "dolu sunucu yedeklenemedi"
    finished "$(load_into dolu 20260104T000000Z "$(sum_of 20260104T000000Z)")" && ok "sınırına kadar dolu yedek yüklendi" ||
        bad "dolu yedek: $(tail -n 3 "$work/dolu.yukle")"

    # Yedeğin bir buçuk katı yer: kopya sığar, günlüğe çevrilmişi sığmaz.
    # Sunucu çevirmeyi durmadan yeniden denediği için iş saatlerce sürerdi.
    # Bellekteki disk de sınıra sayıldığından bellek burada geniş.
    status=0
    out="$(timeout 60 docker run --rm --name "$NAME-dardisk" --label "$LABEL" "${LIMITS[@]}" --memory 1g --network none \
        --tmpfs "/data:mode=1777,size=$(($(on_dumps donus 'stat -c %s 20260104T000000Z.rdb') * 3 / 2))" \
        -v "$NAME-donus-yedek:/backups:ro" -e KADRAN_DB_MODE=load -e "KADRAN_DB_JOB_TOKEN=$token" \
        -e KADRAN_DB_BACKUP_NAME=20260104T000000Z -e "KADRAN_DB_BACKUP_SHA256=$(sum_of 20260104T000000Z)" \
        "$NAME" 2>"$work/dardisk.yukle")" || status=$?
    [[ "$status" == 1 && "$out" == "$token emptied" ]] && grep -q "is the disk full" "$work/dardisk.yukle" && ok "dolan diskte yükleme hemen durdu" ||
        bad "dolan disk (çıkış $status): $(tail -n 3 "$work/dardisk.yukle")"
}

# Verisini 60 denemeden uzun sürede okuyan sunucu; key-load-delay mikrosaniyedir.
loading_checks() {
    echo "== Yavaş açılış"
    docker network create --label "$LABEL" "$NAME-yavas" >/dev/null
    docker run -d --name "$NAME-yavas" --label "$LABEL" --network "$NAME-yavas" --network-alias redis \
        --entrypoint bash "$NAME" -c '
            cd /tmp; valkey-server --port 7000 --enable-debug-command local --daemonize yes >/dev/null
            until [[ "$(valkey-cli -p 7000 ping 2>&1)" == PONG ]]; do sleep 0.1; done
            valkey-cli -p 7000 debug populate 20000; valkey-cli -p 7000 save; valkey-cli -p 7000 shutdown nosave
            exec valkey-server --requirepass "$1" --key-load-delay 3500' - "$app_password" >/dev/null
    local began=$SECONDS out
    out="$(login yavas)"
    ((SECONDS - began > 62)) || bad "sunucu yavaş açılmadı ($((SECONDS - began)) sn)"
    expect "veri okunurken vazgeçilmedi" "$token" "$out"
}

# Bölümler birbirinin sunucusuna ve diskine dokunmuyor; aynı anda koşuyorlar.
sections=(server_checks data_checks queue_checks backup_checks restore_checks loading_checks)
declare -A pids
for section in "${sections[@]}"; do
    "$section" >"$work/$section" 2>&1 &
    pids[$section]=$!
done
for section in "${sections[@]}"; do
    status=0
    wait "${pids[$section]}" || status=$?
    cat "$work/$section"
    ((status == 0)) || bad "$section yarıda kaldı (çıkış $status)"
done

echo
[[ ! -e "$work/basarisiz" ]] || { echo "BAŞARISIZ"; exit 1; }
echo "Redis imajı denetimi geçti."
