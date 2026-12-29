#!/usr/bin/env bash
# Heal testlerinin GERÇEKTEN bir şey koruduğunu sınar.
#
# Her mutasyon korunan bir özelliği KASTEN bozar; test kırmızıya
# dönmezse o özellik korunmuyor demektir.
#
# ── K-071'in dersi ──────────────────────────────────────────────────
#
# Yeşil kalan bir mutasyon İKİ zıt sonuç doğurabilir: test zayıftır ya da
# MUTASYON zayıftır. Bu yüzden betik, mutasyonun dosyaya uygulanıp
# uygulanmadığını da ayrıca doğruluyor — uygulanamayan bir mutasyon
# sessizce "yeşil" raporlanırsa, hiç ölçmediğini ölçmüş gibi gösterir.
set -uo pipefail

cd "$(dirname "$0")/.."
SRC=internal/deploy/rollout.go
BAK=$(mktemp)
cp "$SRC" "$BAK"
restore() { cp "$BAK" "$SRC"; }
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

# mutate <ad> <beklenen-kirmizi-test> <python-ifadesi>
mutate() {
    local name="$1" want="$2" expr="$3"
    restore
    taban_yesil ./internal/deploy/ -run "$want"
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
p='$SRC'
s=_S(io.open(p,encoding='utf-8').read())
o=s
$expr
if s==o:
    sys.exit(9)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
"; then
        echo \"  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI\"
        fail=1
        return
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
    if ! build_out=$(go test ./internal/deploy/ -run '^$' -count=1 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI,"
        echo "     mutasyon derlenebilir olacak şekilde yazılmalı. Derleyici:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    if go test ./internal/deploy/ -run "$want" >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name  (test: $want)"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Heal mutasyonları =="

mutate "Reconcile cagrisi silindi" "TestHealRestartsStoppedContainerAndReroutes" \
    "s=s.replace('''	res, err := r.rec.Reconcile(ctx)
	if err != nil {
		return recreated, err
	}
	WarnSkippedRedirects(res.SkippedRedirects)
	// POZİTİF ÖLÇÜT (K-042)''','''	res := Result{Skipped: map[string]string{}}
	_ = res
	// POZİTİF ÖLÇÜT (K-042)''',1)"

mutate "atlanan-uygulama kontrolu silindi" "TestHealFailsWhenProxySkipsApp" \
    "s=s.replace('''	if why, skipped := res.Skipped[app.ID]; skipped {
		return recreated, fmt.Errorf(\"could not write to the reverse proxy: %s\", why)
	}
	return recreated, nil
}''','''	_ = res
	return recreated, nil
}''',1)"

mutate "iyilestirme kapisi dagitim kapisina cevrildi" "TestHealUsesShortGateNotDeployGate" \
    "s=s.replace('r.awaitReady(ctx, app, rel.ID, r.healGate)','r.awaitReady(ctx, app, rel.ID, r.gate)',1)"

mutate "kapi tamamen silindi (uzlastirma erken)" "TestHealFailsWhenContainerNeverAnswers" \
    "s=s.replace('''	if err := r.awaitReady(ctx, app, rel.ID, r.healGate); err != nil {
		return recreated, fmt.Errorf(\"stopped at the heal gate: %w\", err)
	}
''','',1)"

mutate "Heal switchTraffic'e baglandi (bosaltma yapar)" "TestHealDoesNotTouchTrafficOwnership" \
    "s=s.replace('''	if err := r.awaitReady(ctx, app, rel.ID, r.healGate); err != nil {
		return recreated, fmt.Errorf(\"stopped at the heal gate: %w\", err)
	}
''','''	if err := r.switchTraffic(ctx, app, rel.ID); err != nil {
		return recreated, err
	}
''',1)"

mutate "dagitim kapisi ardisik sayaci sifirlamiyor" "TestReadyStreakResetsOnAnyFailedProbe|TestFailedProbeResetsTheReadyStreak" \
    "s=s.replace('''			// SIFIRLANIYOR: aralıklı bir başarı, sağlıklı sayılmaz.
			streak = 0''','''			// SIFIRLANIYOR: aralıklı bir başarı, sağlıklı sayılmaz.''',1)"

# ── Ağı silinmiş konteyner yeniden kurulur (K-206) ───────────────────
mutate "agi silinen kopya onarilmiyor" "TestHealRebuildsAReplicaWhoseNetworkIsGone" \
    "s=s.replace('if execclient.NetworkGone(err) {','if false && execclient.NetworkGone(err) {',1)"

mutate "agi silinen kopya silinmeden kuruluyor" "TestHealRebuildsAReplicaWhoseNetworkIsGone" \
    "s=s.replace('if err := r.lifecycle.RemoveReplica(ctx, app.ID, rel.ID, i); err != nil {','if err := ctx.Err(); err != nil {',1)"

# ── Başlayan uygulama rotaya erken girmez (K-169) ────────────────────
mutate "baslayan uygulama isaretlenmiyor" "TestNeighbourDoesNotRouteAppThatIsStillStarting" \
    "s=s.replace('defer r.rec.markStarting(app.ID)()','_ = r.rec.markStarting',1)"

mutate "isaret hic kalkmiyor" "TestFailedHealStopsHidingTheApp" \
    "s=s.replace('defer r.rec.markStarting(app.ID)()','r.rec.markStarting(app.ID)',1)"

restore
echo
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutasyon yakalanmadı."
    exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
