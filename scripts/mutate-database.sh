#!/usr/bin/env bash
# Uygulama veritabanının (K-171) mutasyon koşusu: kaynak kasten bozulur ve
# testlerin KIRMIZI olması beklenir. Kaynağı geçici değiştirir.
set -uo pipefail
cd "$(dirname "$0")/.."
D=internal/store/appdatabase.go
C=internal/dbsetup/create.go
J=internal/dbsetup/job.go
X=internal/dbsetup/delete.go
G=internal/dbsetup/manager.go
A=internal/api/appdatabase.go
I=internal/cli/db.go
P=internal/dbsetup/probe.go
V=internal/dbsetup/revive.go
H=internal/health/database.go
Y=internal/api/deploy.go
U=internal/health/supervisor.go
B=internal/dbsetup/backup.go
N=internal/dbsetup/nightly.go
K=internal/store/databasebackup.go
R=internal/dbsetup/restore.go
W=internal/dbsetup/upgrade.go
YEDEK=$(mktemp -d)
for f in "$D" "$C" "$J" "$X" "$G" "$A" "$I" "$P" "$V" "$H" "$U" "$Y" "$B" "$N" "$K" "$R" "$W"; do cp "$f" "$YEDEK/${f//\//_}"; done
restore() { for f in "$D" "$C" "$J" "$X" "$G" "$A" "$I" "$P" "$V" "$H" "$U" "$Y" "$B" "$N" "$K" "$R" "$W"; do cp "$YEDEK/${f//\//_}" "$f"; done; }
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

echo "== Veritabanı mutasyonları =="

FC=TestFinishDatabaseCreate
DD=TestDeleteDatabaseRemovesOnlyItsOwnURL

mutate "kayit acilirken var olan DATABASE_URL gorulmuyor" "$D" ./internal/store/ \
    "TestCreateDatabaseRefusals" \
    "a,b=s.split('func (s *Databases) FinishDatabaseCreate',1); a=_S(a).replace('if _, taken := env[s.kind.urlKey]; taken {','if _, taken := env[s.kind.urlKey]; taken && len(env) > 1000 {',1); s=a+'func (s *Databases) FinishDatabaseCreate'+b"

mutate "kurulum bitince kullanicinin DATABASE_URL i eziliyor" "$D" ./internal/store/ "$FC" \
    "a,b=s.split('func (s *Databases) FinishDatabaseCreate',1); b=_S(b).replace('if _, taken := env[s.kind.urlKey]; taken {','if _, taken := env[s.kind.urlKey]; taken && len(env) > 1000 {',1); s=a+'func (s *Databases) FinishDatabaseCreate'+b"

mutate "DATABASE_URL yazilmadan hazir oluyor" "$D" ./internal/store/ "$FC" \
    "a,b=s.split('// RestoreDatabaseURL,',1); a=_S(a).replace('next := map[string]string{s.kind.urlKey: db.Secrets[s.kind.urlKey]}','next := map[string]string{}',1); s=a+'// RestoreDatabaseURL,'+b"

mutate "silinmekte olan veritabani yeniden hazir oluyor" "$D" ./internal/store/ "$FC" \
    "s=s.replace('if db.Status != DatabaseCreating {','if false {',1)"

mutate "yarim kurulum gozetim listesinde" "$D" ./internal/store/ "$FC|$DD" \
    "s=s.replace('WHERE status = ? ORDER BY app_id\`), DatabaseReady)','WHERE status != ? ORDER BY app_id\`), DatabaseDeleting)',1)"

mutate "silme kullanicinin DATABASE_URL ini kaldiriyor" "$D" ./internal/store/ "$DD" \
    "s=s.replace('ok && url == db.Secrets[s.kind.urlKey]','ok && url != \"\"',1)"

mutate "silme baslamadan kayit silinebiliyor" "$D" ./internal/store/ "$DD" \
    "s=s.replace('if db.Status != DatabaseDeleting {','if false {',1)"

mutate "yazma hatasinda islem geri alinmiyor" "$D" ./internal/store/ "TestCreateDatabaseRefusals|$FC" \
    "s=s.replace('	if err := fn(tx); err != nil {\n\t\treturn err\n\t}','	if err := fn(tx); err != nil {\n\t\t_ = tx.Commit()\n\t\treturn nil\n\t}',1)"

mutate "calisan konteyner durdurulmadan kaldiriliyor" "$G" ./internal/dbsetup/ \
    "TestCreate|TestDelete" \
    "s=s.replace('''	if _, err := m.exec.StopRelease(ctx, appID, releaseID, grace); err != nil {
		return err
	}
''','''	_ = grace
''',1)"

mutate "eski konteyner kaldirilmadan yenisi kuruluyor" "$G" ./internal/dbsetup/ \
    "TestCreateResumes" \
    "s=s.replace('if err := m.remove(ctx, db.AppID, releaseID); err != nil {','if err := ctx.Err(); err != nil {',1)"

mutate "durmus veritabani calisiyor gosteriliyor" "$G" ./internal/dbsetup/ \
    "TestStatus" \
    "s=s.replace('Running: found && c.Running()','Running: found || c.Running()',1)"

mutate "kayit imajdan sonra yeniden acilmiyor, plan parolasi kullaniliyor" "$C" ./internal/dbsetup/ \
    "TestCreate" \
    "s=s.replace('if db, err = m.dbs.CreateDatabase(ctx, db); err != nil {','if _, err = m.dbs.CreateDatabase(ctx, db); err != nil {',1)"

mutate "surdurmede kota farki yok sayiliyor" "$C" ./internal/dbsetup/ \
    "TestResume" \
    "s=s.replace('limits.MemoryBytes != 0 && limits.MemoryBytes != db.MemoryBytes','false',1)"

mutate "ayrilmis disk adi reddedilmiyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusesUnsafe" \
    "s=s.replace('if m.engine.ownsVolume(v.Name) {','if m.engine.ownsVolume(app.ID) {',1)"

mutate "kayitsiz konteynerin ustune kuruluyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusals" \
    "s=s.replace('if len(containers) > 0 {','if len(containers) > 1000 {',1)"

mutate "bos bellek denetlenmiyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusals" \
    "s=s.replace('if l.MemoryBytes > free {','if l.MemoryBytes > free*1000 {',1)"

mutate "imaj kimligi olmadan devam ediliyor" "$C" ./internal/dbsetup/ \
    "TestBuildFailure" \
    "s=s.replace('if imageID == \"\" {','if imageID == \"x\" {',1)"

mutate "is degeri satirin icinde de sayiliyor" "$J" ./internal/dbsetup/ \
    "TestLoginNeeds" \
    "s=s.replace('if line == o.token {','if strings.HasPrefix(line, o.token) {',1)"

mutate "stderr de kanit sayiliyor" "$J" ./internal/dbsetup/ \
    "TestLoginNeeds" \
    "s=s.replace('if !isStderr {','if len(data) > 0 {',1)"

mutate "iptalde is konteyneri kaliyor" "$J" ./internal/dbsetup/ \
    "TestCancelled|TestLoginNeeds" \
    "s=s.replace('	defer m.removeJob(ctx, db.AppID)\n','',1)"

mutate "kanit satiri olmadan basarili" "$C" ./internal/dbsetup/ \
    "TestLoginNeeds" \
    "s=s.replace('	if !works {','	if !works && db.AppID == \"\" {',1)"

mutate "yedeksiz silme sormadan calisiyor" "$X" ./internal/dbsetup/ \
    "TestDeleteRemoves" \
    "s=s.replace('if !skipBackup && db.Status','if !skipBackup && !recorded && db.Status',1)"

mutate "kayitsiz konteyner silinemiyor" "$X" ./internal/dbsetup/ \
    "TestDeleteCleansUp" \
    "s=s.replace('if len(containers) == 0 {','if len(containers) < 1000 {',1)"

mutate "kurulum uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestDatabaseChangesHold" \
    "a,b=s.split('// restoreDatabase, servisi',1); a=_S(a).replace('	defer release()','	release()',1); s=a+'// restoreDatabase, servisi'+b"

mutate "geri yukleme uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestRestoreAndUpgrade" \
    "a,b=s.split('// upgradeDatabase, servisi',1); c,d=a.split('// restoreDatabase, servisi',1); d=_S(d).replace('	defer release()','	release()',1); s=c+'// restoreDatabase, servisi'+d+'// upgradeDatabase, servisi'+b"

mutate "yukseltme uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestRestoreAndUpgrade" \
    "a,b=s.split('// upgradeDatabase, servisi',1); c,d=b.split('// UpgradeDatabase, veri',1); c=_S(c).replace('	defer release()','	release()',1); s=a+'// upgradeDatabase, servisi'+c+'// UpgradeDatabase, veri'+d"

mutate "silme uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestDatabaseChangesHold" \
    "a,b=s.split('// deleteDatabase, uygulamanın',1); b=_S(b).replace('	defer release()','	release()',1); s=a+'// deleteDatabase, uygulamanın'+b"

mutate "CLI kanitsiz bitisi basarili sayiyor" "$I" ./internal/cli/ \
    "TestDBCreateNeeds" \
    "s=s.replace('if last == nil || last.GetCreated() == nil {','if last == nil {',1)"

mutate "acilan postgres kabul ediyor sayiliyor" "$P" ./internal/dbsetup/ \
    "TestProbe$" \
    "s=s.replace('return Starting, ','return Accepting, ',1)"

mutate "dolu baglanti siniri ariza sayiliyor" "$P" ./internal/dbsetup/ \
    "TestProbe$" \
    "s=s.replace('case codeTooManyConnections:\n			return Accepting, ','case codeTooManyConnections:\n			return Silent, ',1)"

mutate "parola sormayan sunucu kabul ediliyor" "$P" ./internal/dbsetup/ \
    "TestProbe$" \
    "s=s.replace(' || binary.BigEndian.Uint32(body) == 0','',1)"

mutate "yoklama susan sunucuda takiliyor" "$P" ./internal/dbsetup/ \
    "TestProbeGivesUp" \
    "s=s.replace('conn.SetDeadline(deadline)','conn.SetDeadline(deadline.Add(probeTimeout * 4))',1)"

mutate "silinen veritabani yeniden baslatiliyor" "$V" ./internal/dbsetup/ \
    "TestReviveLeaves" \
    "s=s.replace('cur.Status != store.DatabaseReady || ','',1)"

mutate "baska diskli yeni kurulum eskisi saniliyor" "$V" ./internal/dbsetup/ \
    "TestReviveLeaves" \
    "s=s.replace(' || cur.DataVolume != db.DataVolume','',1)"

mutate "kaybolan konteyner bos disk kurabiliyor" "$V" ./internal/dbsetup/ \
    "TestReviveRecreates" \
    "s=s.replace('envMode, modeExisting','envMode, modeServer',1)"

mutate "is konteyneri veritabani saniliyor" "$V" ./internal/dbsetup/ \
    "TestCheckReports" \
    "s=s.replace('if c.ReleaseID == m.engine.releaseID {','if c.ReleaseID != '+chr(34)*2+' {',1)"

mutate "kisa sureli yanit sayaci sifirliyor" "$H" ./internal/health/ \
    "TestCrashLooping" \
    "s=s.replace('if s.clock.Now().Sub(st.lastStart) < databaseStable {','if false {',1)"

mutate "acilirken gorunen veritabani duzeldi sayiliyor" "$H" ./internal/health/ \
    "TestCrashLooping" \
    "s=s.replace('case dbsetup.Starting:\n','case dbsetup.Starting:\n		st.starts = 0\n',1)"

mutate "yanit vermeyen veritabani yeniden baslatiliyor" "$H" ./internal/health/ \
    "TestSilentDatabase" \
    "s=s.replace('	s.databaseSilent(ctx, db, st, why)\n		return true','	return s.startDatabase(ctx, db, st, why)',1)"

mutate "okunamayan durum durmus sayiliyor" "$H" ./internal/health/ \
    "TestUnreadable" \
    "s=s.replace('st.unreadable = true\n		return false','st.unreadable = true\n		return s.startDatabase(ctx, db, st, why)',1)"

mutate "kilit alinmadan baslatiliyor" "$H" ./internal/health/ \
    "TestBusyApp" \
    "s=s.replace('postponed\x22, \x22service\x22, s.name, \x22app\x22, db.AppID, \x22error\x22, err)\n		return true\n	}\n	defer release()','postponed\x22, \x22service\x22, s.name, \x22app\x22, db.AppID, \x22error\x22, err)\n		release = func() {}\n	}\n	defer release()',1)"

mutate "degisen veritabani deneme sayiliyor" "$H" ./internal/health/ \
    "TestChangedDatabase" \
    "s=s.replace('if errors.Is(err, dbsetup.ErrChanged) {','if errors.Is(err, context.Canceled) {',1)"

mutate "silinen veritabaninin alarmi acik kaliyor" "$H" ./internal/health/ \
    "TestDeletedDatabase" \
    "s=s.replace('if st.alarmed {','if st.alarmed && false {',1)"

mutate "yeni kurulum eski sayaclari devraliyor" "$H" ./internal/health/ \
    "TestNewDatabase" \
    "s=s.replace(' || st.volume != db.DataVolume','',1)"

mutate "acilista veritabani beklenmiyor" "$H" ./internal/health/ \
    "TestStartupWaits" \
    "s=s.replace('for w.visitDatabase(ctx, db) {','if w.visitDatabase(ctx, db) {',1)"

mutate "bozuk veritabani acilisi sinirsiz tutuyor" "$H" ./internal/health/ \
    "TestBrokenDatabase" \
    "s=s.replace('context.WithTimeout(ctx, databaseStartupWait)','context.WithTimeout(ctx, 10*databaseStartupWait)',1)"

mutate "uygulamalar veritabanlarindan once basliyor" "$U" ./internal/health/ \
    "TestStartupWaits" \
    "s=s.replace('	s.startDatabases(ctx)\n	s.cycle(ctx, 1, startupParallel)','	s.cycle(ctx, 1, startupParallel)\n	s.startDatabases(ctx)',1)"

mutate "silme alarmi kapatmiyor" "$A" ./internal/api/ \
    "TestDeleteDatabaseCloses" \
    "s=s.replace('s.alarms.Clear(ctx, kind+','_ = (kind+',1)"

mutate "bitmeyen acilis bildirilmiyor" "$H" ./internal/health/ \
    "TestRecoveringDatabase" \
    "s=s.replace('		s.databaseStarting(ctx, db, st)\n','',1)"

mutate "acilis suresi araya giren yanitla sifirlanmiyor" "$H" ./internal/health/ \
    "TestStartingTime" \
    "s=s.replace('		st.startingSince = time.Time{}\n','		st.unreadable = false\n',1)"

mutate "kadran catali dagitilmis uygulamaya kuruluyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusesUnsafe" \
    "s=s.replace('	if taken {','	if taken && appID == \"\" {',1)"

mutate "veritabaninin commiti dagitilabiliyor" "$Y" ./internal/api/ \
    "TestDeployRefusesTheDatabase" \
    "s=s.replace('if db.SourceCommit == sha {','if db.SourceCommit == appID {',1)"

BT="TestBackup|TestUnproven|TestOneJob|TestDelete|TestInterrupted|TestFinished"

mutate "bitti satiri olmayan yedek basarili" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('if !out.done {','if !out.done && len(out.lines) == 0 {',1)"

mutate "ayni saniyedeki ikinci yedek ayni adi aliyor" "$B" ./internal/dbsetup/ "TestBackupsInTheSameSecondGetTheirOwnNames" \
    "s=s.replace('return b.Name == store.DatabaseBackupName(at)','return false',1)"

mutate "bildirilmeyen yeni yedek basarili" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('if taken.Name == \"\" {','if len(list) == 0 {',1)"

mutate "bos yedek dosyasi basarili" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace(' || size == 0','',1)"

mutate "kopan istemci alinan yedegi kayitsiz birakiyor" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('context.WithoutCancel(ctx)','ctx',1)"

mutate "ayni anda iki is" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('if _, ok := l.busy[appID]; ok {','if _, ok := l.busy[appID]; ok && appID == \"\" {',1)"

mutate "is kilidi birakilmiyor" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('		delete(l.busy, appID)\n','',1)"

mutate "yedek diski salt okunur" "$B" ./internal/dbsetup/ "$BT" \
    "s=s.replace('secrets: []string{envAdminPassword}, timeout','secrets: []string{envAdminPassword}, readOnly: true, timeout',1)"

mutate "son yedek dusunce yine siliniyor" "$X" ./internal/dbsetup/ "$BT" \
    "s=s.replace('if _, err := m.backup(ctx, db, \"\"); err != nil {','if _, err := m.backup(ctx, db, \"\"); err != nil && !recorded {',1)"

mutate "yarim silme yeniden yedek istiyor" "$X" ./internal/dbsetup/ "$BT" \
    "s=s.replace('if !skipBackup && db.Status == store.DatabaseReady {','if !skipBackup {',1)"

mutate "kapanis suren yedegi kesmiyor" "$G" ./internal/dbsetup/ "TestShutdown" \
    "s=s.replace('context.AfterFunc(m.stopping, cancel)','context.AfterFunc(context.WithoutCancel(m.stopping), cancel)',1)"

NT="TestFuture|TestDeletedDatabaseRaises|TestBackupDue|TestNightly|TestFailing|TestOneFailed|TestBusy|TestStale|TestLong"

mutate "kapali gecen gece atlaniyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('	if night.After(now) {\n		night = night.AddDate(0, 0, -1)\n	}\n','',1)"

mutate "dusen yedek her bakista yineleniyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace(' && now.Sub(lastTry) >= nightlyRetry','',1)"

mutate "mesgul veritabani bir saat bekletiliyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('		return false\n	default:','		return true\n	default:',1)"

mutate "gelecekteki yedek zamanlayiciyi susturuyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('if at.After(covered) && !at.After(now) {','if at.After(covered) {',1)"

mutate "silinen veritabanina alarm aciliyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('err != nil || db.Status != store.DatabaseReady {','err != nil || db.Status == store.DatabaseCreating {',1)"

mutate "eskiyen yedek sessiz" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('if now.Sub(covered) > backupStale {','if now.Sub(covered) > 100*backupStale {',1)"

mutate "basarili yedek alarmi kapatmiyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('		n.alarms.Clear(ctx, n.m.engine.backupAlarmID(appID))\n','',1)"

mutate "uzun yedek nabzi durduruyor" "$N" ./internal/dbsetup/ "$NT" \
    "s=s.replace('			go func() {','			func() {',1)"

mutate "yarim degistirme eski listeyi goturuyor" "$K" ./internal/store/ "TestDatabaseBackupList" \
    "s=s.replace('				appID, b.Name, b.SizeBytes, b.SHA256); err != nil {\n				return err','				appID, b.Name, b.SizeBytes, b.SHA256); err != nil {\n				return nil',1)"

mutate "budanan yedek listede kaliyor" "$K" ./internal/store/ "TestDatabaseBackupList" \
    "s=s.replace('DELETE FROM {backups} WHERE app_id = ?','DELETE FROM {backups} WHERE app_id = ? AND size_bytes < 0',1)"

RT="TestRestore"

mutate "secilen yedek korunmuyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('m.backup(ctx, db, name)','m.backup(ctx, db, \"\")',1)"

mutate "yuklenmeyen yedek yerine konuyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('	if !out.done {\n		return refuse(\"the backup could','	if !out.done && db.AppID == \"\" {\n		return refuse(\"the backup could',1)"

mutate "kanitsiz degistirme basarili" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('if out.done {','if out.done || err == nil {',1)"

mutate "sonucu bilinmeyen is veri ayni diyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('if slices.Contains(out.lines, jobUnchanged) {','if err == nil {',1)"

mutate "kopan istemci degistirmeyi yarida birakiyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('context.WithTimeout(context.WithoutCancel(ctx), swapTimeout)','context.WithTimeout(ctx, swapTimeout)',1)"

mutate "basarisiz yukleme diskte kaliyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('	if err := m.load(ctx, db, chosen, p); err != nil {\n		m.discard(ctx, db)','	if err := m.load(ctx, db, chosen, p); err != nil {',1)"

mutate "yedegin ozeti ise verilmiyor" "$R" ./internal/dbsetup/ "$RT" \
    "s=s.replace('envBackupSHA256: b.SHA256','envBackupSHA256: b.Name',1)"

UT="TestUpgrade|TestFailedUpgrade|TestDisconnect|TestSameVersion"

mutate "acilmayan yeni surumde kaliniyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('back, err := m.restartWith(ctx, old, p)','back, err := m.restartWith(ctx, next, p)',1)"

mutate "yeni surum kayda gecmiyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('return m.dbs.SetDatabaseCommit(ctx, next.AppID, next.SourceCommit)','return m.dbs.SetDatabaseCommit(ctx, next.AppID, old.SourceCommit)',1)"

mutate "kopan istemci veritabanini durmus birakiyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('context.WithTimeout(context.WithoutCancel(ctx), replaceTimeout)','context.WithTimeout(ctx, replaceTimeout)',1)"

mutate "yedeksiz yukseltiliyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('if _, err := m.backup(ctx, db, \"\"); err != nil {','if _, err := m.backup(ctx, db, \"\"); err != nil && db.AppID == \"\" {',1)"

mutate "uygulamanin commitine yukseltiliyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('if err := m.checkSource(ctx, appID); err != nil {','if err := m.checkSource(ctx, appID); err != nil && db.AppID == \"\" {',1)"

mutate "kaybolan konteyner kurulmuyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('	if !found {','	if !found && db.AppID == \"\" {',1)"

mutate "girisi bozuk veritabani yukseltiliyor" "$W" ./internal/dbsetup/ "$UT" \
    "s=s.replace('	if works {\n		return nil','	if works || !works {\n		return nil',1)"

mutate "adres onarimi kullanicinin degerini eziyor" "$D" ./internal/store/ "TestRestoreDatabaseURL" \
    "a,b=s.split('func (s *Databases) RestoreDatabaseURL',1); b=_S(b).replace('if _, ok := env[s.kind.urlKey]; ok {','if _, ok := env[s.kind.urlKey]; ok && len(env) > 1000 {',1); s=a+'func (s *Databases) RestoreDatabaseURL'+b"

# ── İki servis aynı uygulamada (K-172) ──
ST="TestTwoServices|TestNightlyServices|TestPostgresContract"
WT="TestServicesOfOneApp|TestStartupDoesNot"

mutate "komsu servisin konteyneri kendininki saniliyor" "$V" ./internal/dbsetup/ "$ST" \
    "s=s.replace('return c.ReleaseID != m.engine.releaseID && c.ReleaseID != m.engine.jobReleaseID','return false',1)"

mutate "servislerin yedekleri ayni anda" "$N" ./internal/dbsetup/ "$ST" \
    "s=s.replace('\t\tn.tick(ctx)\n','\t\tgo n.tick(ctx)\n',1)"

mutate "is ortak yedek diskini kullaniyor" "$J" ./internal/dbsetup/ "$ST" \
    "s=s.replace('VolumeName: m.engine.dumpVolume','VolumeName: '+chr(34)+'pgdump'+chr(34),1)"

mutate "ikinci servis Postgres kotasiyla kuruluyor" "$C" ./internal/dbsetup/ "$ST" \
    "s=s.replace('l.MemoryBytes = m.engine.minimum.MemoryBytes','l.MemoryBytes = DefaultMemoryBytes',1)"

mutate "veritabani is konteyneri suresiyle durduruluyor" "$G" ./internal/dbsetup/ "$ST" \
    "s=s.replace('if releaseID == m.engine.jobReleaseID {','if releaseID != m.engine.jobReleaseID {',1)"

mutate "servisler ayni alarm kimligini kullaniyor" "$H" ./internal/health/ "$WT" \
    "s=s.replace('return s.alarmKind + ','return alarm.KindDatabaseDown + ',1)"

mutate "takilan servis otekini bekletiyor" "$H" ./internal/health/ "$WT" \
    "s=s.replace('services.Go(func() { run(w) })','run(w)',1)"

mutate "kilidi bekleyen servis acilista atlaniyor" "$H" ./internal/health/ "TestStartupStartsBoth" \
    "a,b=s.split('start postponed',1); b=_S(b); s=a+'start postponed'+str.replace(b,'return true','return false',1)"

mutate "izleyiciler durumu paylasiyor" "$H" ./internal/health/ "$WT" \
    "s=s.replace('st, ok := s.databaseStates[db.AppID]','s.databaseStates = s.services[0].databaseStates; st, ok := s.databaseStates[db.AppID]',1)"

mutate "ikinci servisin yoklamasi Postgres kapisina" "$V" ./internal/dbsetup/ "$ST" \
    "s=s.replace('uint64(m.engine.port)','uint64(postgresPort)',1)"

mutate "ikinci servisin yedegi Postgres alarmini kapatiyor" "$N" ./internal/dbsetup/ "$ST" \
    "s=s.replace('n.alarms.Clear(ctx, n.m.engine.backupAlarmID(appID))','n.alarms.Clear(ctx, postgres.backupAlarmID(appID))',1)"

restore
echo
if [[ $fail -ne 0 ]]; then
    echo "SONUÇ: en az bir mutasyon yakalanmadı ya da uygulanamadı."; exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
