#!/usr/bin/env bash
# Silme testlerinin gerçekten bir şey koruduğunu sınar.
set -uo pipefail
cd "$(dirname "$0")/.."
A=internal/api/appdelete.go
S=internal/store/appdelete.go
C=internal/execclient/container.go
N=internal/appdb/names.go
D=internal/deploy/reconcile.go
BA=$(mktemp); BS=$(mktemp); BC=$(mktemp); BN=$(mktemp); BD=$(mktemp)
cp "$A" "$BA"; cp "$S" "$BS"; cp "$C" "$BC"; cp "$N" "$BN"; cp "$D" "$BD"
restore() { cp "$BA" "$A"; cp "$BS" "$S"; cp "$BC" "$C"; cp "$BN" "$N"; cp "$BD" "$D"; }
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

echo "== Silme mutasyonları =="

mutate "konteyner hatasina ragmen kayitlar siliniyor" "$A" ./internal/api/ \
    "TestDeleteKeepsRecordsWhenContainerRemovalFails" \
    "s=s.replace('''	removed, err := s.removeContainers(ctx, appID)
	params[\"containers_removed\"] = strconv.FormatUint(uint64(removed), 10)
	if err != nil {
		// Kayıtlara DOKUNULMADI: komut yeniden çalıştırılabilir.
		return nil, s.completed(ctx, action, tgt, params, err)
	}''','''	removed, _ := s.removeContainers(ctx, appID)
	params[\"containers_removed\"] = strconv.FormatUint(uint64(removed), 10)''',1)"

mutate "API canlilik kontrolu silindi" "$A" ./internal/api/ \
    "TestDeleteRefusesLiveApp|TestDeleteRefusalsKeepTheCode" \
    "s=s.replace('if live != \"\" && !allowLive {','if false && !allowLive {',1)"

# Canlı uygulamayı silme (K-181)
mutate "canli uygulama 8 saatlik oturumda kodsuz siliniyor" "$A" ./internal/api/ \
    "TestDeleteLiveAppNeedsCode" \
    "s=s.replace('if !live && st.Policy == totp.PolicyEightHours {','if st.Policy == totp.PolicyEightHours {',1)"

mutate "7 gunluk oturum canli olmayani kodsuz siliyor" "$A" ./internal/api/ \
    "TestDeleteIdleAppKeepsTheSignInRules" \
    "s=s.replace('if !live && st.Policy == totp.PolicyEightHours {','if !live && (st.Policy == totp.PolicyEightHours || true) {',1)"

mutate "TOTP kapaliyken canli uygulama siliniyor" "$A" ./internal/api/ \
    "TestDeleteLiveAppRefusedWithoutTOTP" \
    "s=s.replace('\t\tif live {\n','\t\tif false {\n',1)"

mutate "sira beklerken dusen oturum gecerli sayiliyor" "$A" ./internal/api/ \
    "TestDeleteRechecksTheSessionAfterWaiting|TestDeleteWaitingInTheQueue" \
    "s=s.replace('FullMethodName, st); err != nil {','FullMethodName, st); false {',1)"

mutate "rota dururken konteynerler siliniyor" "$A" ./internal/api/ \
    "TestDeleteKeepsTheAppLiveUntilTheRouteIsGone" \
    "s=s.replace('closeRelease); err != nil {','closeRelease); err != nil && closeRelease(ctx) != nil {',1)"

mutate "alan adi bos kayitta eski rota vekilde kaliyor" "$A" ./internal/api/ \
    "TestDeleteWithoutDomainStillClearsTheProxy" \
    "s=s.replace('\tif err := s.reconciler.TakeOffline(','\tif app.Domain == \"\" {\n\t\treturn closeRelease(ctx)\n\t}\n\tif err := s.reconciler.TakeOffline(',1)"

mutate "silmede yalniz ilk replika durduruluyor" "$A" ./internal/api/ \
    "TestDeleteStopsReplicasOneByOne" \
    "s=s.replace('range replicas[relID] {','range replicas[relID][:1] {',1)"

mutate "silinen uygulamanin alarmi acik kaliyor" "$A" ./internal/api/ \
    "TestDeleteLiveAppNeedsCode" \
    "s=s.replace('if s.alarms != nil {','if false {',1)"

mutate "yayindan kaldirma rotayi yerinde birakiyor" "$D" ./internal/deploy/ \
    "TestTakeOffline" \
    "s=s.replace('rc.apply(ctx, appID)','rc.apply(ctx, \"\")',1)"

mutate "vekil hatasina ragmen kayit kapaniyor" "$D" ./internal/deploy/ \
    "TestTakeOffline" \
    "s=s.replace('rc.apply(ctx, appID); err != nil {','rc.apply(ctx, appID); err != nil && closeRelease(ctx) != nil {',1)"

# Veritabanı korunuyor (K-171)
mutate "veritabani varken silme reddedilmiyor" "$A" ./internal/api/ \
    "TestDeleteRefusesWhileDatabaseExists" \
    "s=s.replace('if len(services) > 0 && !withServices {','if len(services) > 99 && !withServices {',1)"

mutate "veritabani listesi hatasi yutuluyor" "$A" ./internal/api/ \
    "TestDeleteRefusesWhileDatabaseExists" \
    "s=s.replace('s.exec.ListDatabase(ctx, appID)\n\tif err != nil {\n\t\treturn nil, err','s.exec.ListDatabase(ctx, appID)\n\tif err != nil {\n\t\treturn nil, nil',1)"

mutate "API yalniz konteynere bakiyor, kayda degil" "$A" ./internal/api/ \
    "TestDeleteRefusesWhileDatabaseExists" \
    "s=s.replace('if err == nil || running {','if (err == nil && kind.redis) || running {',1)"

mutate "DEPO veritabani kaydini silmeye engel saymiyor" "$S" ./internal/store/ \
    "TestDeleteAppRefusesWhileDatabaseRecordExists" \
    "s=s.replace('if err := refuseAppWithDatabases(ctx, tx, appID); err != nil {','if err := refuseAppWithDatabases(ctx, tx, appID); err != nil && !errors.Is(err, ErrAppHasDatabase) {',1)"

mutate "veritabani dagitima ve budamaya replika gorunuyor" "$C" ./internal/execclient/ \
    "TestDatabaseContainersAreNotReplicas" \
    "s=s.replace('return !appdb.ReservedRelease(releaseID)','return !appdb.ReservedRelease(\"\")',1)"

mutate "tek seferlik is konteyneri ayrilmis sayilmiyor" "$N" ./internal/execclient/ \
    "TestDatabaseContainersAreNotReplicas" \
    "s=s.replace('case ReleaseID, JobReleaseID, RedisReleaseID','case ReleaseID, RedisReleaseID',1)"

mutate "veri dizini deseni sonda sabitlenmemis" "$N" ./internal/appdb/ \
    "TestReservedVolume" \
    "s=s.replace('{16}\$','{16}',1)"

mutate "durdurma atlandi (dogrudan kaldir)" "$A" ./internal/api/ \
    "TestDeleteRemovesContainersThenRecords" \
    "s=s.replace('range replicas[relID] {','range replicas[relID][:0] {',1)"

mutate "DEPO canlilik kontrolu silindi" "$S" ./internal/store/ \
    "TestDeleteAppRefusesWhileLive" \
    "s=s.replace('	case err == nil:','	case false:',1)"

mutate "silme sirasi ters (apps once)" "$S" ./internal/store/ \
    "TestDeleteAppRemovesEveryTrace|TestDeleteAppLeavesOtherAppsAlone" \
    "s=s.replace('''	deployments, err := deleteRows(ctx, tx,
		\`DELETE FROM deployments WHERE app_id = ?\`, appID)''','''	if _, err := deleteRows(ctx, tx, \`DELETE FROM apps WHERE id = ?\`, appID); err != nil {
		return out, err
	}
	deployments, err := deleteRows(ctx, tx,
		\`DELETE FROM deployments WHERE app_id = ?\`, appID)''',1)"

mutate "WHERE app_id unutuldu (hepsini siler)" "$S" ./internal/store/ \
    "TestDeleteAppLeavesOtherAppsAlone" \
    "s=s.replace('\`DELETE FROM releases WHERE app_id = ?\`, appID','\`DELETE FROM releases WHERE ? IS NOT NULL\`, appID',1)"

restore
echo
[ "$fail" -ne 0 ] && { echo 'SONUÇ: en az bir mutasyon yakalanmadı.'; exit 1; }
echo "SONUÇ: tüm mutasyonlar yakalandı."
