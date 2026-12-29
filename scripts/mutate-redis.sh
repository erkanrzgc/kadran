#!/usr/bin/env bash
# Uygulama Redis'inin (K-172) mutasyon koşusu: kaynak kasten bozulur ve
# testlerin KIRMIZI olması beklenir. Kaynağı geçici değiştirir. Paylaşılan
# akışın mutantları mutate-database.sh'ta.
set -uo pipefail
cd "$(dirname "$0")/.."
DOSYALAR=(
    internal/api/appdelete.go
    internal/api/appredis.go
    internal/api/server.go
    internal/appdb/names.go
    internal/api/appdatabase.go
    internal/cli/dbservice.go
    internal/dbsetup/create.go
    internal/dbsetup/engine.go
    internal/dbsetup/probe_redis.go
    internal/dbsetup/redis.go
    internal/dbsetup/restore_volume.go
    internal/dbsetup/revive.go
    internal/health/database.go
    internal/health/supervisor.go
    internal/store/appdatabase.go
)
YEDEK=$(mktemp -d)
for f in "${DOSYALAR[@]}"; do cp "$f" "$YEDEK/${f//\//_}"; done
restore() { for f in "${DOSYALAR[@]}"; do cp "$YEDEK/${f//\//_}" "$f"; done; }
trap restore EXIT
fail=0

# ── Taban YEŞİL olmalı ───────────────────────────────────────────────
#
# Mutasyonsuz kodda düşen bir test her mutantı "yakalandı" gösterirdi:
# SESSİZ sahte geçiş. Her farklı test komutu, ilk mutantından önce bir kez
# mutasyonsuz kodda koşturuluyor.
declare -A TABAN=()
taban_yesil() {
    local key="$*"
    [[ -n "${TABAN[$key]:-}" ]] && return 0
    restore
    if ! go test "$@" >/dev/null 2>&1; then
        echo "!! TABAN KIRMIZI: mutasyonsuz kodda 'go test $*' düşüyor — ölçüm YAPILMADI"
        exit 1
    fi
    TABAN[$key]=1
}

mutate() {
    local name="$1" file="$2" pkg="$3" want="$4" expr="$5"
    restore
    taban_yesil "$pkg" -run "$want"
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart: aranan metin bir yorumda da geçiyorsa
        # replace(…,1) İLKİNİ, yani yorumu değiştirir ve kod hiç mutasyona
        # uğramadan ölçülür (K-127).
        n=self.count(a)
        if n!=1:
            sys.stderr.write('REPLACE '+str(n)+' KEZ ESLESTI (1 olmali): '+repr(a[:70])+chr(10))
            sys.exit(8)
        return _S(str.replace(self,a,b,*r))
p='$file'
s=_S(io.open(p,encoding='utf-8').read()); o=s
$expr
if s==o: sys.exit(9)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
"; then
        echo "  !! MUTASYON UYGULANAMADI: $name — ölçüm YAPILMADI"; fail=1; return
    fi
    # ── MUTANT DERLENMELİ ───────────────────────────────
    #
    # Derlenmeyen bir mutant `go test`'i düşürür ve betik bunu
    # "yakalandı" diye okur — yani testin iddiası hiç sınanmadan YEŞİL
    # rapor üretilir. K-092'de `mutate-alarm.sh`'ın EN ÖNEMLİ dört
    # mutasyonu tam olarak böyle sahte çıktı; K-096 kapıyı bütün
    # betiklere yaydı.
    #
    # `-run '^$'` seçildi çünkü paketi VE test dosyalarını derler ama
    # hiçbir test koşmaz. `go build` yalnızca üretim kodunu derlerdi;
    # test kodunun derlenmesini bozan bir mutasyon yine sahte
    # "yakalandı" verirdi.
    local build_out
    if ! build_out=$(go test "$pkg" -run '^$' -count=1 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI,"
        echo "     mutasyon derlenebilir olacak şekilde yazılmalı. Derleyici:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    if go test "$pkg" -run "$want" >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name  (test: $want)"; fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Redis mutasyonları =="

mutate "yeniden kurulan Redis parolasiz" internal/dbsetup/revive.go ./internal/dbsetup/ \
    "TestRedisKeepsItsPasswords" \
    "s=s.replace('env[key] = db.Secrets[key]','_ = db.Secrets[key]',1)"

mutate "agi silinen sunucu bir daha acilmiyor" internal/dbsetup/revive.go ./internal/dbsetup/ \
    "TestReviveRebuildsAContainerWhoseNetworkIsGone" \
    "s=s.replace('if execclient.NetworkGone(err) {','if false && execclient.NetworkGone(err) {',1)"

mutate "Redis motoru parolalarini bildirmiyor" internal/dbsetup/redis.go ./internal/dbsetup/ \
    "TestRedisKeepsItsPasswords" \
    "s=s.replace('[]string{envAdminPassword, envAppPassword}','[]string{envAppPassword}',1)"

mutate "Redis yedegi Postgres in diskine yaziliyor" internal/dbsetup/redis.go ./internal/dbsetup/ \
    "TestRedisBackupAndDelete" \
    "s=s.replace('dumpVolume: appdb.RedisDumpVolume','dumpVolume: appdb.DumpVolume',1)"

mutate "BackupRedis Postgres i yedekliyor" internal/api/appredis.go ./internal/api/ \
    "TestRedisCallsNever|TestFailedRedisBackup" \
    "s=s.replace('s.backupDatabase(ctx, s.redis','s.backupDatabase(ctx, s.databases',1)"

mutate "ListRedisBackups Postgres i listeliyor" internal/api/appredis.go ./internal/api/ \
    "TestRedisCallsNever|TestFailedRedisBackup" \
    "s=s.replace('databaseBackups(ctx, s.redis','databaseBackups(ctx, s.databases',1)"

mutate "elle Redis yedegi Postgres alarmini kapatiyor" internal/api/server.go ./internal/api/ \
    "TestRedisCallsNever" \
    "s=s.replace('backupAlarm: alarm.KindRedisBackup','backupAlarm: alarm.KindDatabaseBackup',1)"

mutate "basarisiz yedek alarmi kapatiyor" internal/api/appdatabase.go ./internal/api/ \
    "TestFailedRedisBackup" \
    "s=s.replace('	taken, err := svc.Backup(ctx, appID)','	s.alarms.Clear(ctx, svc.backupAlarm)\n	taken, err := svc.Backup(ctx, appID)',1)"

mutate "kayit konteynerden sonra degisiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRecordMoves" \
    "s=s.replace('	cur, err := m.dbs','	works, err := m.restartWith(ctx, db, p)\n	if err != nil {\n		return false, err\n	}\n	cur, err := m.dbs',1).replace('	return m.restartWith(ctx, db, p)\n}','	return works, nil\n}',1)"

mutate "bozuk sunucunun eski diski siliniyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreKeeps" \
    "s=s.replace('	if !works {','	if !works && false {',1)"

mutate "kurulamayan donuste eski disk soylenmiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreSays" \
    "s=s.replace('reason, old.DataVolume, backup','reason, next.DataVolume, backup',1)"

mutate "acilmayan donuste eski disk soylenmiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreSays" \
    "s=s.replace('m.engine.name, old.DataVolume, backup','m.engine.name, next.DataVolume, backup',1)"

mutate "disk kaydi hic degismiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreMoves|TestRedisRecordMoves" \
    "s=s.replace('cur.DataVolume != db.DataVolume','false',1)"

mutate "acilmayan veriden geri donulmuyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreRefusals" \
    "s=s.replace('m.moveToVolume(ctx, old, p)','m.moveToVolume(ctx, next, p)',1)"

mutate "calisan diske yukleniyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreMoves|TestSiblingVolume" \
    "s=s.replace('digit^1','digit',1)"

mutate "reddedilen yedek onceki veriyi siliyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreRefusals" \
    "s=s.replace('!out.done && slices.Contains(out.lines, jobEmptied)','!out.done && (true || slices.Contains(out.lines, jobEmptied))',1)"

mutate "yarim yukleme diskte kaliyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreRefusals" \
    "s=s.replace('!out.done && slices.Contains(out.lines, jobEmptied)','false && slices.Contains(out.lines, jobEmptied)',1)"

mutate "kullanilmayan yukleme diskte kaliyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreRefusals" \
    "s=s.replace('	m.discardVolume(ctx, next)\n	return refuse(\"the restored','	return refuse(\"the restored',1)"

mutate "bos bellek denetlenmiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreRefusals" \
    "s=s.replace('db.MemoryBytes > free','false',1)"

mutate "kopan istemci gecisi yarida birakiyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreAndDisconnect" \
    "s=s.replace('context.WithTimeout(context.WithoutCancel(ctx), replaceTimeout)','context.WithTimeout(ctx, replaceTimeout)',1)"

mutate "yedek diski yazilabilir baglaniyor" internal/dbsetup/restore_volume.go ./internal/dbsetup/ \
    "TestRedisRestoreMoves" \
    "s=s.replace('MountPath: backupMount, ReadOnly: true','MountPath: backupMount',1)"

mutate "Redis verinin icine yukleniyor" internal/dbsetup/redis.go ./internal/dbsetup/ \
    "TestRedisRestoreMoves" \
    "s=s.replace('restoresToVolume: true','restoresToVolume: false',1)"

mutate "hazir olmayan kaydin diski degisiyor" internal/store/appdatabase.go ./internal/store/ \
    "TestSetDatabaseVolume" \
    "s=s.replace('AND status = ? AND data_volume = ?\`),\n		to, time.Now().UnixNano(), appID, DatabaseReady, from)','AND data_volume = ?\`),\n		to, time.Now().UnixNano(), appID, from)',1)"

mutate "baska diski gosteren kayit degisiyor" internal/store/appdatabase.go ./internal/store/ \
    "TestSetDatabaseVolume" \
    "s=s.replace('	if n != 1 {','	if n > 1 {',1)"

mutate "RestoreRedis Postgres e gidiyor" internal/api/appredis.go ./internal/api/ \
    "TestRestoreAndUpgradeRedis" \
    "s=s.replace('s.restoreDatabase(stream.Context(), s.redis','s.restoreDatabase(stream.Context(), s.databases',1)"

mutate "UpgradeRedis Postgres e gidiyor" internal/api/appredis.go ./internal/api/ \
    "TestRestoreAndUpgradeRedis" \
    "s=s.replace('s.upgradeDatabase(stream.Context(), s.redis','s.upgradeDatabase(stream.Context(), s.databases',1)"

mutate "eski verinin yeri soylenmiyor" internal/cli/dbservice.go ./internal/cli/ \
    "TestRedisRestoreAndUpgrade" \
    "s=s.replace('r.GetOldDataVolume()','\"\"',1)"

mutate "Redis komsusunun disk adini reddediyor" internal/dbsetup/engine.go ./internal/dbsetup/ \
    "TestEachServiceGuards|TestRedisCreate" \
    "s=s.replace(' && (name == e.dumpVolume || strings.HasPrefix(name, e.volumePrefix))',' || strings.HasPrefix(name, e.volumePrefix)',1)"

mutate "servis kendi disk adini korumuyor" internal/dbsetup/engine.go ./internal/dbsetup/ \
    "TestEachServiceGuards" \
    "s=s.replace('(name == e.dumpVolume || strings','(strings',1)"

mutate "ayni commit li surum Redis i engelliyor" internal/dbsetup/create.go ./internal/dbsetup/ \
    "TestRedisCreate" \
    "s=s.replace('if !m.engine.sharesImageName {','if false {',1)"

mutate "Redis yanlis imaj dosyasindan" internal/dbsetup/redis.go ./internal/dbsetup/ \
    "TestRedisCreate" \
    "s=s.replace('deploy/redis/Dockerfile','deploy/postgres/Dockerfile',1)"

mutate "REDIS_URL yanlis parolayla" internal/dbsetup/redis.go ./internal/dbsetup/ \
    "TestRedisCreate" \
    "s=s.replace('url.UserPassword(\"\", password)','url.UserPassword(\"\", password[1:])',1)"

mutate "yoklama her yerde NOAUTH ariyor" internal/dbsetup/probe_redis.go ./internal/dbsetup/ \
    "TestProbeRedis" \
    "s=s.replace('kind == \"-NOAUTH\"','strings.Contains(line, \"NOAUTH\")',1)"

mutate "parola sormayan sunucu saglikli" internal/dbsetup/probe_redis.go ./internal/dbsetup/ \
    "TestProbeRedis" \
    "s=s.replace('return Silent, \"the server did not','return Accepting, \"the server did not',1)"

mutate "yukleniyor yaniti bozuk sayiliyor" internal/dbsetup/probe_redis.go ./internal/dbsetup/ \
    "TestProbeRedis" \
    "s=s.replace('return Starting,','return Silent,',1)"

mutate "baglantisi dolu sunucu bozuk sayiliyor" internal/dbsetup/probe_redis.go ./internal/dbsetup/ \
    "TestProbeRedis" \
    "s=s.replace(', line == \"-ERR max number of clients reached\"','',1)"

mutate "CreateRedis Postgres e gidiyor" internal/api/appredis.go ./internal/api/ \
    "TestRedisCallsNever" \
    "s=s.replace('s.createDatabase(stream.Context(), s.redis','s.createDatabase(stream.Context(), s.databases',1)"

mutate "GetRedis Postgres i okuyor" internal/api/appredis.go ./internal/api/ \
    "TestRedisCallsNever" \
    "s=s.replace('s.databaseStatus(ctx, s.redis','s.databaseStatus(ctx, s.databases',1)"

mutate "DeleteRedis Postgres i siliyor" internal/api/appredis.go ./internal/api/ \
    "TestRedisCallsNever" \
    "s=s.replace('s.deleteDatabase(ctx, s.redis','s.deleteDatabase(ctx, s.databases',1)"

mutate "API iki servise ayni yoneticiyi veriyor" internal/api/server.go ./internal/api/ \
    "TestNewServerKeeps" \
    "s=s.replace('Databases: opts.Redis','Databases: opts.Databases',1)"

mutate "API Redis yoneticisini istemiyor" internal/api/server.go ./internal/api/ \
    "TestNewServerKeeps" \
    "s=s.replace('checkNotTypedNil(opts.Redis,','checkNotTypedNil(opts.Databases,',1)"

mutate "silinen Redis in alarmi acik kaliyor" internal/api/server.go ./internal/api/ \
    "TestRedisCallsNever" \
    "s=s.replace('downAlarm: alarm.KindRedisDown','downAlarm: alarm.KindDatabaseDown',1)"

mutate "app delete Redis kaydini gormuyor" internal/api/appdelete.go ./internal/api/ \
    "TestDeleteRefusesWhile" \
    "s=s.replace('return redis, removeRedis, nil\n\t} else','return \"\", \"\", nil\n\t} else',1)"

mutate "app delete kayitsiz Redis icin db delete diyor" internal/appdb/names.go ./internal/api/ \
    "TestDeleteRefusesWhile" \
    "s=s.replace('return id == RedisReleaseID || id == RedisJobReleaseID','return id == RedisJobReleaseID',1)"

mutate "Redis izleyicisi Postgres e bakiyor" internal/health/supervisor.go ./internal/health/ \
    "TestNewWatches" \
    "s=s.replace('newRedisWatch(s, redis)','newRedisWatch(s, dbs)',1)"

mutate "Redis arizasi Postgres alarmi aciyor" internal/health/database.go ./internal/health/ \
    "TestServicesOfOneApp" \
    "s=s.replace('alarm.KindRedisDown','alarm.KindDatabaseDown',1)"

mutate "Redis silme istegi yedegi atlamiyor" internal/cli/dbservice.go ./internal/cli/ \
    "TestRedisCommands" \
    "s=s.replace('DeleteRedisRequest{AppId: app, SkipBackup: skipBackup}','DeleteRedisRequest{AppId: app}',1)"

restore
echo
if [[ $fail -ne 0 ]]; then
    echo "SONUÇ: en az bir mutasyon yakalanmadı ya da uygulanamadı."; exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
