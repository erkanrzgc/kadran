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
YEDEK=$(mktemp -d)
for f in "$D" "$C" "$J" "$X" "$G" "$A" "$I"; do cp "$f" "$YEDEK/${f//\//_}"; done
restore() { for f in "$D" "$C" "$J" "$X" "$G" "$A" "$I"; do cp "$YEDEK/${f//\//_}" "$f"; done; }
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
    "a,b=s.split('func (s *Store) FinishDatabaseCreate',1); a=_S(a).replace('if _, taken := env[DatabaseURLKey]; taken {','if _, taken := env[DatabaseURLKey]; taken && len(env) > 1000 {',1); s=a+'func (s *Store) FinishDatabaseCreate'+b"

mutate "kurulum bitince kullanicinin DATABASE_URL i eziliyor" "$D" ./internal/store/ "$FC" \
    "a,b=s.split('func (s *Store) FinishDatabaseCreate',1); b=_S(b).replace('if _, taken := env[DatabaseURLKey]; taken {','if _, taken := env[DatabaseURLKey]; taken && len(env) > 1000 {',1); s=a+'func (s *Store) FinishDatabaseCreate'+b"

mutate "DATABASE_URL yazilmadan hazir oluyor" "$D" ./internal/store/ "$FC" \
    "s=s.replace('next := map[string]string{DatabaseURLKey: db.Secrets[DatabaseURLKey]}','next := map[string]string{}',1)"

mutate "silinmekte olan veritabani yeniden hazir oluyor" "$D" ./internal/store/ "$FC" \
    "s=s.replace('if db.Status != DatabaseCreating {','if false {',1)"

mutate "yarim kurulum gozetim listesinde" "$D" ./internal/store/ "$FC|$DD" \
    "s=s.replace('WHERE status = ? ORDER BY app_id\`, DatabaseReady)','WHERE status != ? ORDER BY app_id\`, DatabaseDeleting)',1)"

mutate "silme kullanicinin DATABASE_URL ini kaldiriyor" "$D" ./internal/store/ "$DD" \
    "s=s.replace('ok && url == db.Secrets[DatabaseURLKey]','ok && url != \"\"',1)"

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

mutate "is konteyneri db yerine calisiyor sayiliyor" "$G" ./internal/dbsetup/ \
    "TestStatus" \
    "s=s.replace('c.ReleaseID == appdb.ReleaseID && c.Running()','c.Running()',1)"

mutate "kayit imajdan sonra yeniden acilmiyor, plan parolasi kullaniliyor" "$C" ./internal/dbsetup/ \
    "TestCreate" \
    "s=s.replace('if db, err = m.store.CreateDatabase(ctx, db); err != nil {','if _, err = m.store.CreateDatabase(ctx, db); err != nil {',1)"

mutate "surdurmede kota farki yok sayiliyor" "$C" ./internal/dbsetup/ \
    "TestResume" \
    "s=s.replace('limits.MemoryBytes != 0 && limits.MemoryBytes != db.MemoryBytes','false',1)"

mutate "kadran deposundan derlenen uygulama reddedilmiyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusesUnsafe" \
    "s=s.replace('strings.EqualFold(app.GitOwner, sourceOwner)','app.GitOwner == sourceOwner',1)"

mutate "ayrilmis disk adi reddedilmiyor" "$C" ./internal/dbsetup/ \
    "TestCreateRefusesUnsafe" \
    "s=s.replace('if appdb.ReservedVolume(v.Name) {','if v.Name == app.ID {',1)"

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
    "s=s.replace('string(l.line) == l.want','(len(l.line) >= len(l.want) && string(l.line[:len(l.want)]) == l.want)',1)"

mutate "stderr de kanit sayiliyor" "$J" ./internal/dbsetup/ \
    "TestLoginNeeds" \
    "s=s.replace('if !isStderr {','if len(data) > 0 {',1)"

mutate "iptalde is konteyneri kaliyor" "$J" ./internal/dbsetup/ \
    "TestCancelled|TestLoginNeeds" \
    "s=s.replace('	defer m.removeJob(ctx, db.AppID)\n','',1)"

mutate "kanit satiri olmadan basarili" "$J" ./internal/dbsetup/ \
    "TestLoginNeeds" \
    "s=s.replace('	return refuse(\"the database started','	if db.AppID != \"\" {\n\t\treturn nil\n\t}\n	return refuse(\"the database started',1)"

mutate "yedeksiz silme sormadan calisiyor" "$X" ./internal/dbsetup/ \
    "TestDeleteRemoves" \
    "s=s.replace('if !skipBackup {','if !skipBackup && !recorded {',1)"

mutate "kayitsiz konteyner silinemiyor" "$X" ./internal/dbsetup/ \
    "TestDeleteCleansUp" \
    "s=s.replace('if len(containers) == 0 {','if len(containers) < 1000 {',1)"

mutate "kurulum uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestDatabaseChangesHold" \
    "a,b=s.split('// GetDatabase, veri',1); a=_S(a).replace('	defer release()','	release()',1); s=a+'// GetDatabase, veri'+b"

mutate "silme uygulama kilidini almiyor" "$A" ./internal/api/ \
    "TestDatabaseChangesHold" \
    "a,b=s.split('// GetDatabase, veri',1); b=_S(b).replace('	defer release()','	release()',1); s=a+'// GetDatabase, veri'+b"

mutate "CLI kanitsiz bitisi basarili sayiyor" "$I" ./internal/cli/ \
    "TestDBCreateNeeds" \
    "s=s.replace('	if created == nil {','	if created == nil && c == nil {',1)"

restore
echo
if [[ $fail -ne 0 ]]; then
    echo "SONUÇ: en az bir mutasyon yakalanmadı ya da uygulanamadı."; exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
