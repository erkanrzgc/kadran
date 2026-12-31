#!/usr/bin/env bash
# Masaüstünün korumalarını sınayan testlerin GERÇEKTEN bir şey koruduğunu
# ölçer (K-142, K-165).
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Güven sınırı (Go, desktop/internal): doğrulama, yerel onay, işlem
#     kapısı, hata arıtma. Ele geçmiş bir arayüz sunucuya istediğini yaptırır.
#   - İzinler: kamera, mikrofon, konum sessizce açılır (Permissions-Policy).
#   - CSP: satır içi betik çalışır.
#   - Audit penceresi: "son kayıtlar" en ESKİ kayıtları gösterir.
#   - Dil dosyaları: Türkçesi eksik ekran ya da İngilizcede Türkçe.
#
# İki ölçüm: arayüz (TypeScript, npm test) ve masaüstünün Go paketleri
# (go test ./internal/...). İkisi de birim düzeyinde; pencere açılmıyor. Tek
# koşuda 26 dakika sürüyorlardı (28 Aralık), bu yüzden ayrı işlerde koşarlar:
# bu betik arayüzü, mutate-desktop-go.sh aynı dosyanın Go mutantlarını ölçer.
# Düzenek diğer betiklerle aynı: tek eşleşme şartı (K-127), yeşil taban
# şartı, derleme kapısı (K-096).
#
# kapsam: desktop/
set -uo pipefail

cd "$(dirname "$0")/../desktop"

OLCUM="${KADRAN_MUTASYON:-ts}"
case "$OLCUM" in
    ts | go) ;;
    *) echo "!! KADRAN_MUTASYON ts ya da go olmalı — ölçüm YAPILMADI"; exit 1 ;;
esac

# Mutantların yarısı: tek sıradakiler burada, çift sıradakiler -even betiklerinde.
# Tek betik 21 dakika sürüyordu ve CI bir betiği bölemiyor (K-164).
YARI="${KADRAN_YARI:-1}"
case "$YARI" in
    1 | 2) ;;
    *) echo "!! KADRAN_YARI 1 ya da 2 olmalı — ölçüm YAPILMADI"; exit 1 ;;
esac

if [ "$OLCUM" = ts ] && [ ! -d node_modules ]; then
    echo "!! desktop/node_modules yok — önce 'npm ci'. Ölçüm YAPILMADI"
    exit 1
fi

FILES=(
    internal/bridge/vercel.go
    internal/vercel/read.go
    internal/vercel/run.go
    src/renderer/lib/vercel.ts
    internal/bridge/railway.go
    internal/railway/read.go
    internal/railway/run.go
    src/renderer/lib/railway.ts
    src/renderer/lib/operations.ts
    src/renderer/index.html
    src/renderer/i18n/tr.json
    src/renderer/i18n/en.json
    src/renderer/toast/Toast.tsx
    src/renderer/styles/tokens.css
    src/renderer/styles/layout.css
    src/renderer/styles/base.css
    src/renderer/styles/controls.css
    src/renderer/lib/theme-switch.ts
    src/renderer/lib/fleet.ts
    src/renderer/lib/providers.ts
    src/renderer/lib/databases.ts
    internal/bridge/databases.go
    src/renderer/lib/consoleTarget.ts
    src/renderer/lib/consoleHistory.ts
    src/renderer/lib/audit-window.ts
    src/renderer/lib/health.ts
    src/renderer/lib/fleet-follow.ts
    src/renderer/lib/fonts.ts
    src/renderer/lib/i18n.ts
    src/renderer/lib/single-flight.ts
    src/renderer/lib/serial.ts
    src/renderer/lib/profile-store.ts
    src/renderer/lib/audit-view.ts
    src/renderer/lib/verification-state.ts
    src/renderer/lib/management-results.ts
    src/renderer/lib/resources.ts
    src/renderer/lib/resource-chart.ts
    src/renderer/lib/format.ts
    internal/guard/ipc.go
    internal/guard/payload.go
    internal/confirm/confirm.go
    internal/confirm/box.go
    internal/redact/redact.go
    internal/appearance/appearance.go
    internal/appearance/look.go
    internal/win/policy.go
    internal/headers/headers.go
    internal/bridge/bridge.go
    internal/bridge/management.go
    internal/bridge/servers.go
    internal/bridge/github.go
    src/renderer/lib/github.ts
    src/renderer/lib/github-poll.ts
    src/renderer/hooks/useGitHub.ts
    internal/fleet/model.go
    internal/fleet/store.go
    internal/bridge/fleet.go
    internal/site/site.go
    internal/updates/updates.go
    internal/bridge/updates.go
    internal/notify/notify.go
    internal/notify/text.go
    internal/bridge/notify.go
    src/renderer/lib/applications.ts
    src/renderer/lib/overview.ts
    src/renderer/lib/overview-detail.ts
    src/renderer/lib/connect.ts
    src/renderer/lib/search.ts
    src/renderer/lib/updates.ts
    src/renderer/lib/traffic.ts
    src/renderer/lib/traffic-poll.ts
    src/renderer/lib/management.ts
    src/renderer/components/settings/UpdateSettings.tsx
    src/renderer/lib/auto-deploy.ts
    src/renderer/lib/integrations.ts
    src/renderer/lib/security.ts
    src/renderer/lib/consoleSession.ts
    src/renderer/lib/consoleRedact.ts
    src/renderer/lib/consoleBuffer.ts
    src/renderer/lib/consoleBlocks.ts
    src/renderer/lib/consoleSuggest.ts
    src/renderer/lib/consoleLayout.ts
    src/renderer/hooks/useSuggestions.ts
    src/renderer/hooks/useConsole.ts
)
BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap restore EXIT

compiles() { npx tsc --noEmit >/dev/null 2>&1 && npx tsc --noEmit -p tsconfig.renderer.json >/dev/null 2>&1; }
# Test başına süre sınırı: bir mutant testi ASIP bırakırsa (bekleyen bir
# söz hiç çözülmezse) ölçüm saatlerce takılmasın; asılı test kırmızıdır.
tests_pass() { node --test --test-timeout=120000 "test/*.test.ts" >/dev/null 2>&1; }

fail=0
sira=0
olculen=0

go_compiles() { go vet ./internal/... >/dev/null 2>&1; }
go_tests_pass() { go test -count=1 -timeout 120s ./internal/... >/dev/null 2>&1; }

# mutate_in <dosya> <ad> <python-ifadesi>: arayüz (TypeScript) ölçümü.
mutate_in() { HARNESS=ts mutate "$@"; }
# mutate_go <dosya> <ad> <python-ifadesi>: masaüstünün Go paketleri.
mutate_go() { HARNESS=go mutate "$@"; }

mutate() {
    local file="$1" name="$2" expr="$3"
    [ "$HARNESS" = "$OLCUM" ] || return 0
    sira=$((sira + 1))
    [ $((sira % 2)) -eq $((YARI % 2)) ] || return 0
    olculen=$((olculen + 1))
    # Listede olmayan dosya geri yüklenmez: mutasyonlar birikir ve betikten sonra da kalır.
    if [[ " ${FILES[*]} " != *" $file "* ]]; then
        echo "  !! DOSYA LISTEDE YOK: $file ($name) — ölçüm YAPILMADI"
        fail=1
        return
    fi
    restore
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart: aranan metin bir yorumda da geçiyorsa
        # replace(…,1) İLKİNİ değiştirir ve kod mutasyonsuz ölçülür (K-127).
        n=self.count(a)
        if n!=1:
            sys.stderr.write('REPLACE '+str(n)+' KEZ ESLESTI (1 olmali): '+repr(a[:70])+chr(10))
            sys.exit(8)
        return _S(str.replace(self,a,b,*r))
p='$file'
s=_S(io.open(p,encoding='utf-8').read())
o=s
$expr
if s==o:
    sys.exit(9)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
"; then
        echo "  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI"
        fail=1
        return
    fi

    # ── MUTANT DERLENMELİ ───────────────────────────────
    # Derlenmeyen bir mutant testleri düşürür ve betik bunu "yakalandı"
    # diye okur (K-096).
    local build=compiles pass=tests_pass
    if [ "$HARNESS" = go ]; then build=go_compiles pass=go_tests_pass; fi
    if ! "$build"; then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI"
        fail=1
        return
    fi

    if "$pass"; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

# Taban YEŞİL olmalı: kırmızı bir taban her mutantı "yakalandı" gösterirdi.
if [ "$OLCUM" = ts ]; then taban() { compiles && tests_pass; }; else taban() { go_compiles && go_tests_pass; }; fi
if ! taban; then
    echo "!! TABAN KIRMIZI: mutasyonsuz kodda derleme ya da testler düşüyor — ölçüm YAPILMADI"
    exit 1
fi

echo "== CSP ve HTML =="
mutate_in src/renderer/index.html "CSP'ye unsafe-inline" \
    "s=s.replace(\"script-src 'self';\",\"script-src 'self' 'unsafe-inline';\",1)"
mutate_in src/renderer/toast/Toast.tsx "bildirim HTML olarak işleniyor" \
    "s=s.replace('<p className=\"toast-text\">{t(message.key, message.params)}</p>','<p className=\"toast-text\" dangerouslySetInnerHTML={{ __html: t(message.key, message.params) }} />',1)"

echo "== Dil =="
mutate_in src/renderer/i18n/tr.json "Türkçede eksik anahtar" \
    "s=s.replace('  \"nav.audit\": \"Denetim\",\n','',1)"
mutate_in src/renderer/i18n/en.json "İngilizcede Türkçe metin" \
    "s=s.replace('\"nav.settings\": \"Settings\"','\"nav.settings\": \"Ayarlar\"',1)"
mutate_in src/renderer/lib/i18n.ts "çoğul ters" \
    "s=s.replace('=== 1 ? \"one\" : \"other\"','=== 1 ? \"other\" : \"one\"',1)"

echo "== Cam yalnız çerçevede (stil) =="
mutate_in src/renderer/styles/tokens.css "malzemesiz sistemde çerçeve saydam kalıyor" \
    "s=s.replace(':root[data-material=\"none\"] { --shell: var(--frame-solid); }\n','',1)"
mutate_in src/renderer/styles/tokens.css "saydamlık kapalıyken çerçeve cam kalıyor" \
    "s=s.replace('  :root { --shell: var(--frame-solid); }\n','',1)"
mutate_in src/renderer/styles/layout.css "içerik paneli saydam (masaüstü içerikte görünüyor)" \
    "s=s.replace('.main > .stage { background: var(--sheet);','.main > .stage { background: transparent;',1)"
mutate_in src/renderer/styles/layout.css "kapat düğmesi köşeden içeride (boşluk üst çubuğu da kapsıyor)" \
    "s=s.replace('.main { position: relative; flex: 1; min-width: 0; display: flex; flex-direction: column; }','.main { position: relative; flex: 1; min-width: 0; display: flex; flex-direction: column; padding: 0 var(--frame-gap) var(--frame-gap) 0; }',1)"

echo "== Tema geçişi =="
mutate_in src/renderer/lib/theme-switch.ts "tema kaydı bekliyor (cam arayüzden geç döner)" \
    "s=s.replace('next.theme !== prev.theme || ','',1)"
mutate_in src/renderer/lib/theme-switch.ts "geçişte animasyonlar kapanmıyor (ekran parça parça döner)" \
    "s=s.replace('  root.classList.add(SWITCHING_CLASS);\n','',1)"
mutate_in src/renderer/lib/theme-switch.ts "animasyonlar hiç geri açılmıyor" \
    "s=s.replace('  later(() => root.classList.remove(SWITCHING_CLASS));\n','',1)"
mutate_in src/renderer/lib/theme-switch.ts "renkler animasyonsuz hesaplanmadan sınıf kalkıyor" \
    "s=s.replace('  settle();\n','',1)"
mutate_in src/renderer/styles/base.css "geçiş sınıfı animasyonu kapatmıyor" \
    "s=s.replace(':root.theme-switching *::after { transition: none !important; }',':root.theme-switching *::after { }',1)"
mutate_in src/renderer/styles/layout.css "açık sayfa menüde belli değil" \
    "s=s.replace('.nav-item.is-active { color: var(--fg); background-color: var(--flat-on); }','.nav-item.is-active { color: var(--fg); }',1)"
mutate_in src/renderer/styles/layout.css "seçili satır fare üstüne gelince sönüyor" \
    "s=s.replace('.nav-item:not(:disabled):not(.is-active):hover { color','.nav-item:not(:disabled):hover { color',1)"
mutate_in src/renderer/styles/layout.css "menü ışığı solmadan, bir anda değişiyor" \
    "s=s.replace('transition: color var(--fade), background-color var(--fade);','',1)"
mutate_in src/renderer/styles/controls.css "düğme basınca yine aşağı iniyor" \
    "s=s.replace('.btn:not(:disabled):active { filter: brightness(0.94); }','.btn:not(:disabled):active { transform: translateY(2px); }',1)"
mutate_in src/renderer/styles/layout.css "KADRAN panelle hizasız (şerit yüksekliği kadar değil)" \
    "s=s.replace('padding: 48px 16px 0;','padding: 0 16px;',1)"

echo "== Filo doğruluğu =="
mutate_in src/renderer/lib/fleet.ts "bilinmeyen toplam sıfır" \
    "s=s.replace('counts.length === 0 ? null','counts.length === 0 ? 0',1)"
mutate_in src/renderer/lib/fleet.ts "eksik toplam tam görünüyor" \
    "s=s.replace('counts.length > 0 && counts.length < cards.length','false',1)"
mutate_in src/renderer/lib/fleet.ts "okunamayan liste boş görünüyor" \
    "s=s.replace('if (!unread.length)','if (unread.length >= 0)',1)"
mutate_in src/renderer/lib/fleet.ts "denetim hatasının sebebi kayboluyor" \
    "s=s.replace('message: errorText(r.reason)','message: \"\"',1)"
mutate_in src/renderer/lib/fleet.ts "listeye özel giriş hatası kayboluyor" \
    "s=s.replace('c.appsFailure : c.alarmsFailure','null : c.alarmsFailure',1)"

mutate_in src/renderer/lib/fleet.ts "bozuk kurulum yeşil görünüyor" \
    "s=s.replace('state === \"unreachable\" || isBrokenInstall(data.status)','state === \"unreachable\"',1)"
mutate_in src/renderer/lib/fleet.ts "okunamayan alarm listesi sağlıklı sayılıyor" \
    "s=s.replace(' && data.alarms !== undefined && data.alarms.alarms.length === 0',' && (data.alarms?.alarms.length ?? 0) === 0',1)"
mutate_in src/renderer/lib/fleet.ts "okunamayan sunucu toplu listede gizleniyor" \
    "s=s.replace('c.state !== \"loading\" && c[list] === null','c.state !== \"loading\" && c[list] !== null',1)"
mutate_in src/renderer/lib/fleet.ts "adında totp geçen sunucu giriş istiyor sanılıyor" \
    "s=s.replace('message.includes(\"kadran login\")','/totp|kadran login/i.test(message)',1)"
mutate_in src/renderer/lib/providers.ts "__proto__ sağlayıcı nesneye düşüyor" \
    "s=s.replace('return PROVIDERS.get(provider) ??','return (Object.fromEntries(PROVIDERS) as Record<string, ProviderView | undefined>)[provider] ??',1)"
mutate_in src/renderer/lib/consoleTarget.ts "giriş düğmesi geçmişin altındaki taslağı siliyor" \
    "s=s.replace('[state.line, state.draft]','[state.line]',1)"

mutate_in src/renderer/lib/consoleHistory.ts "eski sunucunun geçmişi yeni sunucuda çalışıyor" \
    "s=s.replace('{ ...createHistory([]), ...place,','{ ...state, ...place,',1)"
mutate_in src/renderer/lib/consoleHistory.ts "hazırlanan silme satırı adın yeni sahibine geçiyor" \
    "s=s.replace(' && a.target === b.target','',1)"
mutate_in src/renderer/lib/consoleHistory.ts "geç gelen geçmiş başka sunucuya yazılıyor" \
    "s=s.replace('  if (!same(state, place)) return state;\\n','',1)"
mutate_in src/renderer/lib/consoleHistory.ts "geç gelen geçmiş seçili satırı değiştiriyor" \
    "s=s.replace('if (state.cursor === state.entries.length) return { ...state, entries','if (true) return { ...state, entries',1)"

mutate_go internal/bridge/vercel.go "geç iptal yeni okumayı bozuyor" \
    "s=s.replace('if seq >= p.seq','if seq > 0',1)"
mutate_go internal/bridge/vercel.go "eski liste yeni okumayı eziyor" \
    "s=s.replace('if seq <= p.seq','if seq == 0',1)"
mutate_go internal/bridge/vercel.go "önceki listede olmayan hedef" \
    "s=s.replace('rollback && previous != id','rollback && previous == id',1)"
mutate_go internal/bridge/vercel.go "uygunluk yeniden denetlenmiyor" \
    "s=s.replace('row.ID == id && row.RollbackEligible','row.ID == id',1)"
mutate_go internal/bridge/vercel.go "canlı hedef değişikliği gizleniyor" \
    "s=s.replace('fresh.Production.ID != site.Production.ID || ','',1)"
mutate_go internal/bridge/vercel.go "okunmayan ayar kapalı sayılıyor" \
    "s=s.replace('site.AutoAssignCustomDomains != nil &&','site.AutoAssignCustomDomains == nil ||',1)"
mutate_go internal/bridge/vercel.go "tamamlanmamış yayın canlıya alınıyor" \
    "s=s.replace('row.State != \"READY\"','false',1)"
mutate_go internal/bridge/vercel.go "eşit zamanlı adaydan biri seçiliyor" \
    "s=s.replace('tied = true','tied = false',1)"
mutate_go internal/bridge/vercel.go "onay reddi yok sayılıyor" \
    "s=s.replace('err != nil || !ok','err != nil || ok',1)"
mutate_go internal/vercel/run.go "sonucu belirsiz işlem reddedildi sayılıyor" \
    "s=s.replace('return nil, ErrUnknown','return nil, ErrRefused',1)"
mutate_go internal/vercel/run.go "seçenek gibi kimlik geçiyor" \
    "s=s.replace('if !validID(id, \"dpl_\") {\n\t\treturn ErrInvalidName\n\t}\n\t_, err := run(ctx, \"redeploy\"','if id == \"\" {return ErrInvalidName}\n _, err := run(ctx, \"redeploy\"',1)"
mutate_go internal/vercel/read.go "seçenek gibi ad geçiyor" \
    "s=s.replace('!projectPattern.MatchString(projectName)','false',1)"
mutate_go internal/vercel/read.go "eksik liste gizleniyor" \
    "s=s.replace('seen[\"/\"+w.ID] {\n\t\t\tout.Incomplete = true','seen[\"/\"+w.ID] {\n\t\t\tout.Incomplete = false',1)"
mutate_go internal/vercel/read.go "geçersiz adres geçiyor" \
    "s=s.replace(' || !ValidHost(a)','',1)"
mutate_go internal/vercel/read.go "commit ikinci satırı sızıyor" \
    "s=s.replace('msg = msg[:i]','msg = msg[:len(msg)]',1)"
mutate_go internal/vercel/run.go "geçersiz oturum tanınmıyor" \
    "s=s.replace('The specified token is not valid','Token rejected',1)"
mutate_go internal/bridge/vercel.go "adres denetimi yok" \
    "s=s.replace('!vercel.ValidHost(host)','len(host) == 0',1)"
mutate_go internal/bridge/vercel.go "eski yayınlar dönüyor" \
    "s=s.replace('if ctx.Err() != nil {\n\t\treturn nil, vercel.ErrCancelled','if false {\n\t\treturn nil, vercel.ErrCancelled',1)"
mutate_in src/renderer/lib/vercel.ts "adres doğrulanmıyor" \
    "s=s.replace('host.test(v.address)','host.test(v.address) || true',1)"
mutate_in src/renderer/lib/vercel.ts "zaman doğrulanmıyor" \
    "s=s.replace('v.createdAt > 0','v.createdAt >= 0',1)"

mutate_go internal/bridge/railway.go "Railway: onay reddi yok sayılıyor" \
    "s=s.replace('if e != nil || !ok {','if e != nil || !ok && false {',1)"
mutate_go internal/bridge/railway.go "Railway: yeniden adlandırılan ortam onaylanıyor" \
    "s=s.replace(' ||\n\t\tfresh.Project != known.Project || fresh.Environment != known.Environment','',1)"
mutate_go internal/bridge/railway.go "Railway: onaydan sonra yeniden bakılmıyor" \
    "s=s.replace('\t\tif e := b.unchanged(ctx, known); e != nil {\n\t\t\treturn false, e\n\t\t}\n','',1)"
mutate_go internal/bridge/railway.go "Railway: değişen yayına işlem yapılıyor" \
    "s=s.replace('fresh.DeploymentID != known.DeploymentID || ','',1)"
mutate_go internal/bridge/railway.go "Railway: eski liste yeni okumayı eziyor" \
    "s=s.replace('if seq <= p.seq {','if false {',1)"
mutate_go internal/bridge/railway.go "Railway: yeniden başlatma yerine yayın" \
    "s=s.replace('run = b.deps.Railway.Restart','run = b.deps.Railway.DeployLatest',1)"
mutate_go internal/railway/run.go "Railway: belirsiz sonuç başarısız sayılıyor" \
    "s=s.replace('\t\treturn ErrRefused\n\t}\n\treturn ErrUnknown','\t\treturn ErrRefused\n\t}\n\treturn ErrFailed',1)"
mutate_go internal/railway/run.go "Railway: erişim yokluğu oturum yokluğu sayılıyor" \
    "s=s.replace('please run \`railway login\` again','run \`railway login\` again',1)"
mutate_go internal/railway/read.go "Railway: eski derleme yayınlanıyor" \
    "s=s.replace('\"redeploy\", \"--from-source\"','\"redeploy\"',1)"
mutate_go internal/railway/read.go "Railway: okunamayan ortam gizleniyor" \
    "s=s.replace('failed++\n\t\t\tout.Incomplete = true','failed++',1)"
mutate_in src/renderer/lib/railway.ts "Railway: adres doğrulanmıyor" \
    "s=s.replace('host.test(v.address)','(host.test(v.address) || true)',1)"
mutate_in src/renderer/lib/railway.ts "Railway: belirsiz sonuç bağlantı hatası oluyor" \
    "s=s.replace('return key === \"rw.error\" ? \"rw.unknown\" : key;','return key;',1)"
mutate_in src/renderer/lib/operations.ts "sayfa kapalıyken biten işlemin sonucu kayboluyor" \
    "s=s.replace('this.unread.push(notice);','',1)"
mutate_in src/renderer/lib/operations.ts "aynı hedefte ikinci işlem başlıyor" \
    "s=s.replace('if (this.pending.has(key)) return;','',1)"

mutate_in src/renderer/lib/databases.ts "yeni ekran eski okumayı kullanıyor" \
    "s=s.replace('previous.then(start, start)','previous',1)"
mutate_in src/renderer/lib/databases.ts "geri yükleme adı denetlenmiyor" \
    "s=s.replace('if (action === \"restore\") backupDate(name);','',1)"
mutate_in src/renderer/lib/databases.ts "uygulama adı denetlenmiyor" \
    "s=s.replace('!validID(id) || ','',1)"
mutate_in src/renderer/lib/consoleTarget.ts "elle yazılan satırın üzerine yazılıyor" \
    "s=s.replace('text === state.prepared','true',1)"
mutate_go internal/bridge/databases.go "bilinmeyen veritabanı türü geçiyor" \
    "s=s.replace('if engine != \"db\" && engine != \"redis\" {','if false {',1)"

echo "== Ekran mantığı =="
mutate_in src/renderer/lib/audit-window.ts "son kayıtlar en eskiyi gösteriyor" \
    "s=s.replace('return { afterSeq: Math.max(0, latestSeq - limit), limit };','return { afterSeq: 0, limit };',1)"
mutate_in src/renderer/lib/health.ts "executor zincirinin kırılması görmezden geliniyor" \
    "s=s.replace('(verify.daemon_status === \"CHAIN_STATUS_INVALID\" || verify.executor_status === \"CHAIN_STATUS_INVALID\")','(verify.daemon_status === \"CHAIN_STATUS_INVALID\")',1)"
mutate_in src/renderer/lib/fonts.ts "italik yüzler kalınlık listesine giriyor" \
    "s=s.replace('faces.filter((f) => !f.italic).map((f) => f.weight)','faces.map((f) => f.weight)',1)"

echo "== Güvenlik düzeltmeleri =="
mutate_in src/renderer/lib/audit-window.ts "bozuk latest_seq kabul ediliyor" \
    "s=s.replace(' || !/^(0|[1-9][0-9]*)\$/.test(raw)','',1)"
mutate_in src/renderer/lib/audit-window.ts "eksik en yeni sayfa kabul ediliyor" \
    "s=s.replace('return records.some((r) => r.seq === head);','return true;',1)"
mutate_in src/renderer/lib/health.ts "bayat veri Healthy gösteriyor" \
    "s=s.replace('if (!stale || !status) return h;','return h;',1)"
mutate_in src/renderer/lib/health.ts "bayatken kötü haber gizleniyor" \
    "s=s.replace(': [\"status.meta_stale\", \"status.meta_down\"]',': [\"status.meta_stale\"]',1)"
mutate_in src/renderer/lib/fleet-follow.ts "filo düşüşü rozete iletilmiyor (R6)" \
    "s=s.replace('return card.failure !== null;','return false;',1)"
mutate_in src/renderer/lib/fleet-follow.ts "başka sunucunun okuması yenileme tetikliyor" \
    "s=s.replace('before.target === now.target &&','',1)"
mutate_in src/renderer/lib/fleet-follow.ts "değişmeyen okuma her turda yeniliyor (bildirim yağmuru)" \
    "s=s.replace('before.failed !== now.failed','true',1)"
mutate_in src/renderer/lib/single-flight.ts "aynı sunucuya üst üste istek" \
    "s=s.replace('if (existing) return existing;','void existing;',1)"
mutate_in src/renderer/lib/single-flight.ts "yenileme süren eski okumanın cevabını alıyor" \
    "s=s.replace('running.get(key)?.then(next, next) ?? next()','next()',1)"
mutate_in src/renderer/lib/serial.ts "profil yazmaları sırasız" \
    "s=s.replace('const result = tail.then(job, job);','const result = job();',1)"
mutate_in src/renderer/lib/profile-store.ts "odakta yeniden okumuyor (CLI'ın eklediği görünmez)" \
    "s=s.replace('reload: () => serial(read),','reload: () => serial(async () => { if (!loaded) await read(); }),',1)"
mutate_in src/renderer/lib/profile-store.ts "CLI'da silinmiş sunucu kaldırılınca kart kalıyor" \
    "s=s.replace('if (serverListReason(err) !== \"not_found\") throw err;','if (serverListReason(err) !== \"not_found_x\") throw err;',1)"
mutate_in src/renderer/lib/profile-store.ts "CLI'da silinmiş sunucu düzenlenince liste tazelenmiyor" \
    "s=s.replace('if (serverListReason(err) === \"not_found\") await read()','if (serverListReason(err) === \"not_found_x\") await read()',1)"
mutate_in src/renderer/lib/audit-view.ts "yükleme hatası 'kayıt yok' gösteriyor" \
    "s=s.replace('if (failed) return \"audit.load_failed\";','void failed;',1)"

echo "== Yönetim yanıtları (arayüz) =="
mutate_in src/renderer/lib/management-results.ts "validateManagementResult her şeyi geçiriyor" \
    "s=s.replace('if (!valid)','if (false)',1)"
# Sidecar'ın iptal taklidi: sunucuda koşmuş iş "vazgeçildi" diye gösterilir.
mutate_in src/renderer/lib/management-results.ts "sidecar'ın {cancelled:true} yanıtı iptal sayılıyor" \
    "s=s.replace('  let valid = false;','  if (JSON.stringify(value) === JSON.stringify({ cancelled: true })) return value;\n  let valid = false;',1)"
mutate_in src/renderer/lib/verification-state.ts "başarısız doğrulama kırık zincir kanıtını siliyor" \
    "s=s.replace('? previous : null','? null : null',1)"

echo "== Güven sınırı: girdi doğrulama (Go) =="
# İğnelerdeki ters bölü chr(92), dolar chr(36) ile kuruluyor: kabuk/Python
# kaçış katmanlarına takılmasın.
mutate_go internal/guard/ipc.go "hedefte biçim karakteri (bidi) kabul ediliyor" \
    "s=s.replace(chr(92)+'p{Cc}'+chr(92)+'p{Cf}]',chr(92)+'p{Cc}]',1)"
mutate_go internal/guard/ipc.go "'-' ile başlayan hedef kabul ediliyor" \
    "s=s.replace('if strings.HasPrefix(trimmed, \"-\") {','if strings.HasPrefix(trimmed, \"--\") {',1)"
mutate_go internal/guard/ipc.go "pencere eylemi beyaz listesi yok" \
    "s=s.replace('if value == a {','if value == a || value != \"\" {',1)"
mutate_go internal/guard/ipc.go "onay metni her şeyi kabul ediyor" \
    "s=s.replace('if value != appID {','if false && value != appID {',1)"
mutate_go internal/guard/payload.go "update'te null skaler geçiyor (kutu ile sunucu farklı anlar)" \
    "s=s.replace('if update.Has(key) && field(update, key) == nil {','if false && update.Has(key) && field(update, key) == nil {',1)"
mutate_go internal/guard/payload.go "yasak bağlama kökü /dev kabul ediliyor" \
    "s=s.replace('[]string{\"/proc\", \"/sys\", \"/dev\"}','[]string{\"/proc\", \"/sys\"}',1)"
mutate_go internal/guard/payload.go "yükte bilinmeyen alan geçiyor" \
    "s=s.replace('if !slices.Contains(fields, key) {','if false && !slices.Contains(fields, key) {',1)"

echo "== Güven sınırı: yerel onay ve kapı (Go) =="
mutate_go internal/bridge/management.go "onay kutusu atlanıyor" \
    "s=s.replace('ok, err := b.confirmed(req)','ok, err := true, error(nil)',1)"
mutate_go internal/bridge/management.go "vazgeç onay sayılıyor" \
    "s=s.replace('if !ok {','if false && !ok {',1)"
mutate_go internal/bridge/management.go "fake@test koşulu gevşetilmiş (her hedefte atlanıyor)" \
    "s=s.replace('if b.deps.Fixture && req.Target == fixtureTarget {','if b.deps.Fixture {',1)"
mutate_go internal/bridge/management.go "tek kutu sınırı devre dışı (kutu yağmuru)" \
    "s=s.replace('if b.dialogOpen {','if b.dialogOpen && false {',1)"
mutate_go internal/bridge/management.go "kapı devre dışı (aynı işi iki kez başlatır)" \
    "s=s.replace('if b.active[key] {','if false && b.active[key] {',1)"
# Her durum değiştiren yöntemin onaylı akışı AYRI ayrı atlatılır: biri
# doğrudan dağıtıcıya giderse öbürlerinin testi onu örtemez.
mutate_go internal/bridge/management.go "oluşturma onaysız gidiyor" \
    "s=s.replace('return b.mutateWith(app, confirm.Request{Kind: confirm.KindCreate, Target: t, Spec: s}, \"apps.create\",','_ = app; return b.unasked(\"apps.create\",',1)+'\nfunc (b *Bridge) unasked(m string, f func() (map[string]any, error)) (any, error) { p, e := f(); if e != nil { return nil, e }; return b.dispatch(m, p) }\n'"
mutate_go internal/bridge/management.go "güncelleme onaysız gidiyor" \
    "s=s.replace('return b.mutateWith(id, confirm.Request{Kind: confirm.KindUpdate, Target: t, App: id, Update: u}, \"apps.update\",','_ = u; return b.unasked(\"apps.update\",',1)+'\nfunc (b *Bridge) unasked(m string, f func() (map[string]any, error)) (any, error) { p, e := f(); if e != nil { return nil, e }; return b.dispatch(m, p) }\n'"
mutate_go internal/bridge/management.go "dağıtım onaysız gidiyor" \
    "s=s.replace('return b.mutate(id, confirm.Request{Kind: confirm.KindDeploy, Target: t, App: id, Ref: r}, \"apps.deploy\",','return b.dispatch(\"apps.deploy\",',1)"
mutate_go internal/bridge/management.go "silme ve geri alma onaysız gidiyor" \
    "s=s.replace('return b.mutate(id, confirm.Request{Kind: kind, Target: t, App: id}, method,','_ = kind; return b.dispatch(method,',1)"
mutate_go internal/bridge/management.go "yedek onaysız gidiyor" \
    "s=s.replace('return b.mutate(\"'+chr(36)+'backup\", confirm.Request{Kind: confirm.KindBackup, Target: t}, \"backups.create\",','return b.dispatch(\"backups.create\",',1)"
mutate_go internal/bridge/bridge.go "arayüze beyaz listede olmayan yöntem açılıyor" \
    "s=s+chr(10)+'func (b *Bridge) Debug() string { return \"x\" }'+chr(10)"
mutate_go internal/bridge/bridge.go "cam diske yazıldıktan sonra değişiyor (geç döner)" \
    "s=s.replace('	b.deps.Host.SetLook(appearance.Look(appearance.Sanitize(raw).Theme, b.deps.Material()))'+chr(10)+'	return b.deps.Settings.Save(raw)','	saved, err := b.deps.Settings.Save(raw)'+chr(10)+'	b.deps.Host.SetLook(appearance.Look(appearance.Sanitize(raw).Theme, b.deps.Material()))'+chr(10)+'	return saved, err',1)"

echo "== Güven sınırı: onay kutusunun metni (Go) =="
mutate_go internal/confirm/box.go "update kutusuna env DEĞERİ giriyor" \
    "s=s.replace('if keys := record(get(u, \"env\")).Keys(); len(keys) > 0 {','if keys := withValues(record(get(u, \"env\"))); len(keys) > 0 {',1); s=s+chr(10)+'func withValues(o *jsonv.Object) []string {'+chr(10)+'	var out []string'+chr(10)+'	for _, k := range o.Keys() {'+chr(10)+'		v, _ := o.Get(k)'+chr(10)+'		out = append(out, k+\"=\"+jsString(v))'+chr(10)+'	}'+chr(10)+'	return out'+chr(10)+'}'+chr(10)"
mutate_go internal/confirm/box.go "oluşturma kutusuna derleme argümanı DEĞERİ giriyor" \
    "s=s.replace('if keys := record(get(s, \"build_args\")).Keys(); len(keys) > 0 {','if keys := withValues(record(get(s, \"build_args\"))); len(keys) > 0 {',1); s=s+chr(10)+'func withValues(o *jsonv.Object) []string {'+chr(10)+'	var out []string'+chr(10)+'	for _, k := range o.Keys() {'+chr(10)+'		v, _ := o.Get(k)'+chr(10)+'		out = append(out, k+\"=\"+jsString(v))'+chr(10)+'	}'+chr(10)+'	return out'+chr(10)+'}'+chr(10)"
mutate_go internal/confirm/box.go "oluşturma kutusunda kopya sayısı yok" \
    "s=s.replace('lines = append(lines, t(\"line.replicas\", params{\"count\": count(get(s, \"replicas\"))}))','_ = s',1)"
mutate_go internal/confirm/box.go "oluşturma kutusunda kaynak sınırları yok" \
    "s=s.replace('lines = append(lines, t(\"line.limits\", params{','_ = append(lines, t(\"line.limits\", params{',1)"
mutate_go internal/confirm/confirm.go "kutu JSON sayısı biçimindeki sınırı boş gösteriyor (onaylanan ≠ gönderilen)" \
    "s=s.replace('if err == nil && f >= 0 && f == math.Trunc(f)','if err == nil && f < 0 && f == math.Trunc(f)',1)"
mutate_go internal/confirm/confirm.go "kutuda uzun değer baştan kesiliyor (host gizlenir)" \
    "s=s.replace('return append(out, parts[j:]...)','return out',1)"
mutate_go internal/confirm/confirm.go "kesme kaçışsız uzunluğu sayıyor (değer ~6 kat büyür)" \
    "s=s.replace('for i < len(parts) && headLen+units(parts[i]) <= half {','for i < len(parts) && i < half {',1)"
mutate_go internal/confirm/confirm.go "U+2000 üstü görünmezler kaçışlanmıyor (bidi, U+2028, U+3000)" \
    "s=s.replace('func invisible(r rune) bool {','func invisible(r rune) bool {'+chr(10)+'	if r >= 0x2000 {'+chr(10)+'		return false'+chr(10)+'	}',1)"
mutate_go internal/confirm/confirm.go "birleşik işaretler kaçışlanmıyor" \
    "s=s.replace('unicode.Cn, unicode.M, ','unicode.Cn, ',1)"
mutate_go internal/confirm/confirm.go "boş görünen Hangul dolgusu kaçışlanmıyor" \
    "s=s.replace('0x3164: true, ','',1)"
mutate_go internal/confirm/confirm.go "değerdeki … kaçışlanmıyor (sahte kesme)" \
    "s=s.replace(', ellipsis: true}','}',1)"

echo "== Güven sınırı: hata metni (Go) =="
mutate_go internal/redact/redact.go "gerçek sebep (data) atılıyor, yalnız 'call failed' kalıyor" \
    "s=s.replace('raw = message + \": \" + data','raw = message',1)"
mutate_go internal/redact/redact.go "URL kimlik bilgisi silinmiyor" \
    "s=s.replace('text = urlUserinfo.ReplaceAllString(text,','text = noop(text,',1); s=s+chr(10)+'func noop(s, _ string) string { return s }'+chr(10)"
mutate_go internal/redact/redact.go "x-access-token silinmiyor" \
    "s=s.replace('text = xAccessToken.ReplaceAllString(text,','text = noop(text,',1); s=s+chr(10)+'func noop(s, _ string) string { return s }'+chr(10)"
mutate_go internal/redact/redact.go "github_pat_ jetonu silinmiyor" \
    "s=s.replace('text = githubPAT.ReplaceAllString(text,','text = noop(text,',1); s=s+chr(10)+'func noop(s, _ string) string { return s }'+chr(10)"
mutate_go internal/redact/redact.go "ghp_/gho_/ghu_/ghs_/ghr_ jetonu silinmiyor" \
    "s=s.replace('return githubToken.ReplaceAllString(text, redacted)','return text',1)"
mutate_go internal/redact/redact.go "biçim (bidi) karakterleri geçiyor" \
    "s=s.replace(chr(92)+'p{Cc}'+chr(92)+'p{Cf}]',chr(92)+'p{Cc}]',1)"
mutate_go internal/redact/redact.go "uzunluk sınırı yok" \
    "s=s.replace('if len(runes) <= MaxErrorChars {','if len(runes) <= MaxErrorChars*1000 {',1)"
mutate_go internal/redact/redact.go "redaksiyon karakter temizliğinden ÖNCE (bölünmüş jeton kaçar)" \
    "s=s.replace('return limit(Secrets(stripUnsafe(raw)))','return limit(stripUnsafe(Secrets(raw)))',1)"
mutate_go internal/bridge/bridge.go "yöntemler ham dağıtıcı hatasını geçiriyor" \
    "s=s.replace('errors.New(redact.Text(failure.Message, failure.Data))','errors.New(redact.Text(failure.Message, \"\") + \": \" + failure.Data)',1)"
mutate_go internal/bridge/servers.go "sunucu listesi ham dağıtıcı hatasını geçiriyor" \
    "s=s.replace('errors.New(redact.Text(failure.Message, failure.Data))','errors.New(redact.Text(failure.Message, \"\") + \": \" + failure.Data)',1)"
mutate_go internal/bridge/servers.go "bilinen sebep sabit koda çevrilmiyor" \
    "s=s.replace('if reasons[failure.Data] {','if false && reasons[failure.Data] {',1)"

echo "== İzinler ve görünüm (Go) =="
mutate_go internal/headers/headers.go "kamera izni açık" \
    "s=s.replace('\"camera\", \"microphone\",','\"microphone\",',1)"
mutate_go internal/headers/headers.go "yazı tipi listesi her kökene açık" \
    "s=s.replace('\"local-fonts=(self)\"','\"local-fonts=*\"',1)"
mutate_go internal/appearance/look.go "Windows 10'a cam veriliyor" \
    "s=s.replace('windowsBuild >= win11Build','windowsBuild > 0',1)"
mutate_go internal/appearance/look.go "malzemesiz sistemde pencere saydam açılıyor" \
    "s=s.replace('if material == None {','if material == \"x\" {',1)"
mutate_go internal/appearance/look.go "açık temada cam kapanıyor (cam yalnız koyuda)" \
    "s=s.replace('if material == None {','if material == None || theme == \"light\" {',1)"
mutate_go internal/appearance/look.go "açık tema yerel koyuda kalıyor" \
    "s=s.replace('Background: RGBA{}, Scheme: theme}','Background: RGBA{}, Scheme: \"dark\"}',1)"
mutate_go internal/appearance/look.go "tema değişince camın tonu yeniden verilmiyor" \
    "s=s.replace('next.Material == Accent && next.Scheme != prev.Scheme','false',1)"
mutate_go internal/appearance/look.go "yazı tipi kaydı camı yeniden kuruyor (titreme)" \
    "s=s.replace('next.Material == Accent && next.Scheme != prev.Scheme','next.Material == Accent',1)"
mutate_go internal/appearance/look.go "zemin rengi her kayıtta yeniden veriliyor" \
    "s=s.replace('Background: prev.Background != next.Background,','Background: true,',1)"
mutate_go internal/appearance/look.go "koyu tonun saydamlığı sıfır (simsiyah)" \
    "s=s.replace('return 0x30181816','return 0x00181816',1)"
mutate_go internal/appearance/look.go "açık temada koyu ton (cam film)" \
    "s=s.replace('return 0xa0f7f4f4','return 0x30181816',1)"
mutate_go internal/appearance/look.go "ton temaya bakmıyor" \
    "s=s.replace('if scheme == \"dark\" {','if true {',1)"
mutate_go internal/win/policy.go "cam kapatılınca efekt kalıyor" \
    "s=s.replace('state := int32(accentDisabled)','state := int32(accentEnableAcrylicBlurBehind)',1)"
mutate_go internal/win/policy.go "düz bulanıklık (Electron'da arka siyah)" \
    "s=s.replace('accentEnableAcrylicBlurBehind = 4','accentEnableAcrylicBlurBehind = 3',1)"
mutate_go internal/win/policy.go "ton bayrağı yok (renk yok sayılır)" \
    "s=s.replace('Flags: accentFlagGradientColor','Flags: 0',1)"
mutate_go internal/appearance/appearance.go "eski sürümün yazı tipi taşınıyor" \
    "s=s.replace('!isNumber || version != Version','!isNumber && version != Version',1)"
mutate_go internal/appearance/appearance.go "yazı tipi kalınlığı sınırsız" \
    "s=s.replace('return int(math.Min(900, math.Max(100, r)))','return int(r)',1)"
mutate_go internal/appearance/appearance.go "bilinmeyen tema dosyadan geçiyor" \
    "s=s.replace('[]string{\"dark\", \"light\"}','[]string{\"dark\", \"light\", \"glass\", \"mica\", \"__proto__\"}',1)"
mutate_go internal/appearance/appearance.go "varsayılan tema koyu" \
    "s=s.replace('Theme:    \"light\",','Theme:    \"dark\",',1)"

echo "== Canlı kaynak kullanımı (K-166) =="
mutate_in src/renderer/lib/resources.ts "sayaç geri gidince hız eksi (host yeniden başladı)" \
    "s=s.replace('if (prev === null || next === null || next < prev) return null;','if (prev === null || next === null) return null;',1)"
mutate_in src/renderer/lib/resources.ts "yeniden başlayan konteynerin CPU'su eksi" \
    "s=s.replace('if (prev === null || next === null || next < prev || total <= 0) return null;','if (prev === null || next === null || total <= 0) return null;',1)"
mutate_in src/renderer/lib/resources.ts "replika değişince uygulama hızı hesaplanıyor" \
    "s=s.replace('if (!prev || prev.containers !== next.containers) return EMPTY_APP;','if (!prev) return EMPTY_APP;',1)"
mutate_in src/renderer/lib/resources.ts "uygulama CPU'su çekirdek sayısını yok sayıyor" \
    "s=s.replace('const hostNs = seconds * 1e9 * cores;','const hostNs = seconds * 1e9;',1)"
mutate_in src/renderer/lib/resources.ts "CPU boşta oranını gösteriyor" \
    "s=s.replace('? null : 100 - idle,','? null : idle,',1)"
mutate_in src/renderer/lib/resources.ts "aynı anlı iki ölçüm sonsuz hız veriyor" \
    "s=s.replace('if (!prev || seconds <= 0) {','if (!prev) {',1)"
mutate_in src/renderer/lib/resources.ts "eski sunucu hata sayılıyor (yükseltin demiyor)" \
    "s=s.replace('? \"unsupported\" : \"failed\";','? \"failed\" : \"failed\";',1)"
mutate_in src/renderer/lib/resources.ts "ölçülemeyen alan 0 oluyor" \
    "s=s.replace('=== null ? null : read(raw[key]);','=== null ? 0 : read(raw[key]);',1)"
mutate_in src/renderer/lib/resources.ts "eksi sayaç metni kabul ediliyor" \
    "s=s.replace('/^'+chr(92)+'d+\$/.test(value)','/^-?'+chr(92)+'d+\$/.test(value)',1)"
mutate_in src/renderer/lib/resources.ts "ölçülemeyen uygulamalar 'uygulama yok' sayılıyor" \
    "s=s.replace('if (r.apps_measured === true) {','if (r.apps_measured !== undefined) {',1)"
mutate_in src/renderer/lib/resources.ts "hızı bilinmeyen uygulama tablonun üstünde" \
    "s=s.replace('if (cx === null) return 1;','if (cx === null) return -1;',1)"
mutate_in src/renderer/lib/resources.ts "grafik geçmişi sınırsız büyüyor" \
    "s=s.replace('return next.length > max ? next.slice(next.length - max) : next;','return next;',1)"
mutate_in src/renderer/lib/resources.ts "bozuk ölçüm eksi yüzde veriyor" \
    "s=s.replace('return Math.max(0, ((total - available) / total) * 100);','return ((total - available) / total) * 100;',1)"
mutate_in src/renderer/lib/resource-chart.ts "ölçülemeyen aralık çizgiyle bağlanıyor" \
    "s=s.replace('      pen = false;','      pen = pen;',1)"
mutate_in src/renderer/lib/resource-chart.ts "ölçeği aşan değer kutudan taşıyor" \
    "s=s.replace('(Math.min(v, max) / max)','(v / max)',1)"
mutate_in src/renderer/lib/resource-chart.ts "boş grafikte ölçek sıfır (sıfıra bölme)" \
    "s=s.replace('return top > 0 ? top * 1.2 : 1;','return top * 1.2;',1)"
mutate_in src/renderer/lib/format.ts "küçük yüzde ondalıksız" \
    "s=s.replace('< 10 ? 1 : 0, locale)','< 10 ? 0 : 0, locale)',1)"
mutate_in src/renderer/lib/format.ts "yüzde arayüz dilinde yazılmıyor" \
    "s=s.replace('return value.toLocaleString(locale, {','return value.toLocaleString(\"en\", {',1)"
mutate_in src/renderer/i18n/tr.json "Türkçe yüzde işareti sonda" \
    "s=s.replace('\"unit.percent\": \"%{value}\",','\"unit.percent\": \"{value}%\",',1)"

echo "== GitHub bağlantısı (K-167) =="
mutate_in src/renderer/lib/github.ts "kullanıcı kodu biçimi yanlışken de gösteriliyor" \
    "s=s.replace('typeof code === \"string\" && USER_CODE.test(code) ? code : null','typeof code === \"string\" ? code : null',1)"
mutate_go internal/bridge/github.go "bağlantı kesme onay sözcüğü denetlenmeden gidiyor" \
    "s=s.replace('GitHubDisconnectConfirmation(confirmation); err != nil {','GitHubDisconnectConfirmation(confirmation); false && err != nil {',1)"
mutate_in src/renderer/lib/github.ts "yoklama pencere gizliyken de sürüyor" \
    "s=s.replace('return state === \"pending\" && !hidden;','return state === \"pending\";',1)"
mutate_go internal/bridge/github.go "bağlantı kesme yerel kutu olmadan gidiyor" \
    "s=s.replace('return b.mutate(\"'+chr(36)+'github\", confirm.Request{Kind: confirm.KindGitHubDisconnect, Target: t}, \"github.disconnect\",','_ = confirm.KindGitHubDisconnect; return b.dispatch(\"github.disconnect\",',1)"
mutate_go internal/guard/ipc.go "GitHub onay sözcüğü her şeyi kabul ediyor" \
    "s=s.replace('if value != GitHubDisconnectWord {','if false && value != GitHubDisconnectWord {',1)"
mutate_go internal/guard/ipc.go "tarayıcıda her adres açılıyor (GitHub beyaz listesi yok)" \
    "s=s.replace('if githubFixedURLs[value] || githubInstallURL.MatchString(value) {','if value != \"\" {',1)"
mutate_in src/renderer/lib/github.ts "kesme düğmesi sözcük yazılmadan açılıyor" \
    "s=s.replace('return typed === DISCONNECT_WORD;','return typed.length > 0;',1)"
mutate_in src/renderer/lib/github.ts "eski sunucu hata sayılıyor (yükseltin demiyor)" \
    "s=s.replace('? \"unsupported\" : \"failed\";','? \"failed\" : \"failed\";',1)"

mutate_in src/renderer/lib/github-poll.ts "yoklama durunca zamanlayici temizlenmiyor" \
    "s=s.replace('env.clearInterval(timer);','',1)"
mutate_in src/renderer/lib/github-poll.ts "yoklama ust uste biniyor (calisan okuma beklenmiyor)" \
    "s=s.replace('if (running || !shouldPoll(state, env.hidden())) return;','if (!shouldPoll(state, env.hidden())) return;',1)"
mutate_in src/renderer/hooks/useGitHub.ts "kanca yoklama temizligini React a vermiyor" \
    "s=s.replace('return startGitHubPolling(','void startGitHubPolling(',1)"
mutate_in src/renderer/lib/github.ts "dusen baglanti bildirimi CONNECTED disinda gizli" \
    "s=s.replace('c.reconnectRequired && c.state !==','c.reconnectRequired && c.state ===',1)"
mutate_in src/renderer/lib/github.ts "kod suresi dolunca yeniden baglan cikmiyor" \
    "s=s.replace('return left === 0;','return false;',1)"
mutate_in src/renderer/lib/github.ts "hata kesme penceresinin arkasinda da tekrarlaniyor" \
    "s=s.replace('hasConnection && !dialogOpen ? error','hasConnection ? error',1)"
mutate_go internal/bridge/github.go "GitHubConnect islem kapisi yok (cift cagri gecer)" \
    "s=s.replace('release, err := b.enter(t, githubConnectGate)','release, err := func() {}, error(nil)',1)"
mutate_go internal/bridge/github.go "OpenGitHub debounce yok" \
    "s=s.replace('if t.Sub(b.lastOpen) < gap {','if gap < 0 {',1)"
mutate_go internal/bridge/github.go "OpenGitHub son acisi kaydedilmiyor" \
    "s=s.replace('b.lastOpen, b.lastOpenURL = t, u','_, _ = t, u',1)"
mutate_go internal/bridge/github.go "OpenGitHub son acilan adres kaydedilmiyor" \
    "s=s.replace('b.lastOpen, b.lastOpenURL = t, u','b.lastOpen = t',1)"
mutate_go internal/bridge/github.go "OpenGitHub ayni adresi ayirmiyor (cift tiklama iki sekme)" \
    "s=s.replace('if u == b.lastOpenURL {','if false {',1)"
mutate_go internal/bridge/github.go "OpenGitHub farkli adres tabani yok (sekme yagmuru)" \
    "s=s.replace('gap := openGitHubMinGap','gap := time.Duration(0)',1)"

echo "== Son görülen listeler (K-179) =="
mutate_go internal/fleet/model.go "yarım kalan yanıt saklanıyor" \
    "s=s.replace('json.Unmarshal(raw, &header) != nil || header.Incomplete','json.Unmarshal(raw, &header) != nil',1)"
mutate_go internal/fleet/model.go "eksik liste boş liste sayılıyor" \
    "s=s.replace('json.Unmarshal(raw, &v) != nil || v.Alarms == nil','json.Unmarshal(raw, &v) != nil',1)"
mutate_go internal/fleet/store.go "31 günlük kayıt silinmiyor" \
    "s=s.replace('cutoff := now.Add(-30 * 24 * time.Hour)','cutoff := now.Add(-300 * 24 * time.Hour)',1)"
mutate_go internal/fleet/store.go "eski veritabanı listesi silinmiyor" \
    "s=s.replace('v.Databases.Seen.Before(cutoff)','v.Databases.Seen.Before(time.Time{})',1)"
mutate_go internal/fleet/store.go "kaldırılan sunucu geri yazılıyor" \
    "s=s.replace('!v.project(method, b, now) || !listed()','!v.project(method, b, now) || listed == nil',1)"
mutate_go internal/fleet/store.go "kapatınca dosya duruyor" \
    "s=s.replace('\\treturn remove(s.path)\\n}\\n\\nfunc (s *Store) Clear()','\\treturn nil\\n}\\n\\nfunc (s *Store) Clear()',1)"
mutate_go internal/fleet/store.go "fazladan alan taşıyan dosya kabul ediliyor" \
    "s=s.replace('e != nil || !bytes.Equal(b, canonical)','e != nil || bytes.Equal(nil, canonical)',1)"
mutate_go internal/bridge/fleet.go "temizlenirken yoldaki yanıt saklanıyor" \
    "s=s.replace('\\tp.discard()\\n\\tif p.store.Clear()','\\tif p.store.Clear()',1)"
mutate_go internal/bridge/fleet.go "kapalıyken istenen liste saklanıyor" \
    "s=s.replace('\\tp.discard()\\n\\tif p.store.Enable(on)','\\tif p.store.Enable(on)',1)"
mutate_go internal/bridge/fleet.go "saklama değişince canlı alan adı da atılıyor" \
    "s=s.replace('\\tif !current {\\n','\\tif !current || mine.discard {\\n',1)"
mutate_go internal/bridge/fleet.go "listede olmayan sunucunun kaydı okunuyor" \
    "s=s.replace('\\tif !b.listed(t) {\\n\\t\\treturn fleet.Snapshot{}, nil','\\tif false {\\n\\t\\treturn fleet.Snapshot{}, nil',1)"
mutate_go internal/bridge/fleet.go "ekrandakinden başka site açılıyor" \
    "s=s.replace('\\tif host != shown {','\\tif shown == \"\" {',1)"
mutate_go internal/bridge/servers.go "yönetici hedefi olmayan sunucu var sanılıyor" \
    "s=s.replace('HasAdmin: s.Admin != \"\"','HasAdmin: true',1)"

echo "== Site ölçümü (K-179) =="
mutate_go internal/site/site.go "özel adrese bağlanılıyor" \
    "s=s.replace('\\t\\t\\tif !public(ip) {\\n\\t\\t\\t\\tcontinue','\\t\\t\\tif false {\\n\\t\\t\\t\\tcontinue',1)"
mutate_go internal/site/site.go "eşlenmiş IPv4 özel adres sayılmıyor" \
    "s=s.replace('\\tip = ip.Unmap()\\n\\tif !ip.IsGlobalUnicast()','\\tif !ip.IsGlobalUnicast()',1)"
mutate_go internal/site/site.go "443 dışında kapıya bağlanılıyor" \
    "s=s.replace('err != nil || p != \"443\" || !Valid(h)','err != nil || !Valid(h)',1)"
mutate_go internal/site/site.go "yanıtsız adres ikincisine süre bırakmıyor" \
    "s=s.replace('const dialTimeout = 2 * time.Second','const dialTimeout = 60 * time.Second',1)"
mutate_go internal/site/site.go "yarım kalan TLS bağlantısı açık kalıyor" \
    "s=s.replace('if deadline, ok := ctx.Deadline(); ok {','if deadline, ok := ctx.Deadline(); ok && deadline.IsZero() {',1)"
mutate_go internal/site/site.go "sorulamayan DNS \"kayıt yok\" oluyor" \
    "s=s.replace('errors.As(err, &dns) && dns.IsNotFound','errors.As(err, &dns)',1)"
mutate_go internal/site/site.go "sertifika hatası yanıt yok görünüyor" \
    "s=s.replace('\\t\\t\\tr.State = \"certificate_problem\"\\n','',1)"

echo "== Güncelleme denetimi (K-179) =="
mutate_go internal/updates/updates.go "başka deponun etiketi kabul ediliyor" \
    "s=s.replace('\`^https://github\\\\.com/erkanrzgc/kadran/releases/tag/(v','\`/releases/tag/(v',1)"
mutate_go internal/updates/updates.go "yönlendirme olmayan yanıt sürüm sayılıyor" \
    "s=s.replace('resp.StatusCode/100 != 3 || page == nil','page == nil',1)"
mutate_go internal/updates/updates.go "denetim dakikalarca bekletiyor" \
    "s=s.replace('const timeout = 10 * time.Second','const timeout = 300 * time.Second',1)"
mutate_go internal/bridge/updates.go "düşen okuma bilinen sayfayı değiştiriyor" \
    "s=s.replace('\\tif err != nil {\\n\\t\\treturn \"\", err\\n\\t}\\n\\tp.tag = tag','\\tp.tag = tag\\n\\tif err != nil {\\n\\t\\treturn \"\", err\\n\\t}',1)"

echo "== Alarm bildirimi (K-179) =="
mutate_go internal/notify/notify.go "açılıştaki alarmlar bildiriliyor" \
    "s=s.replace('isNew := known && !before[key]','isNew := (known || !known) && !before[key]',1)"
mutate_go internal/notify/notify.go "yeniden açılan alarm bildirilmiyor" \
    "s=s.replace('key := opening{a.ID, a.Since}','key := opening{a.ID, \"\"}',1)"
mutate_go internal/notify/notify.go "düşen okuma bilinen alarmları siliyor" \
    "s=s.replace('\\t\\tif r.err != nil {\\n\\t\\t\\tcontinue\\n\\t\\t}\\n\\t\\tbefore','\\t\\tbefore',1)"
mutate_go internal/notify/notify.go "kapalıyken biriken alarmlar bildiriliyor" \
    "s=s.replace('\\t\\tclear(w.seen)\\n','',1)"
mutate_go internal/notify/notify.go "okuma sürerken kapatılınca yine bildiriliyor" \
    "s=s.replace('ctx.Err() != nil || !rules.Enabled {','ctx.Err() != nil {',1)"
mutate_go internal/notify/text.go "parmak izi kilit ekranına yazılıyor" \
    "s=s.replace('\\tif appKinds[a.Kind] {','\\tif a.Target != \"\" {',1)"
mutate_go internal/notify/text.go "sunucudan gelen ad arıtılmıyor" \
    "s=s.replace('strings.Fields(redact.Text(raw, \"\"))','strings.Fields(raw + redact.Text(\"\", \"\"))',1)"
mutate_go internal/bridge/notify.go "alarm alanı olmayan yanıt \"alarm yok\" sayılıyor" \
    "s=s.replace('\\tif list.Alarms == nil {','\\tif false {',1)"
mutate_go internal/bridge/notify.go "kapanışta okuma iptal edilmiyor" \
    "s=s.replace('b.readFleetContext(ctx, target, \"alarms.list\")','b.readFleetContext(context.WithoutCancel(ctx), target, \"alarms.list\")',1)"
mutate_go internal/appearance/appearance.go "kapatılan bildirim geri açılıyor" \
    "s=s.replace('o[\"notifications\"] != false','o[\"notifications\"] != nil || true',1)"

echo "== Uygulamalar, Overview ve arama (K-179) =="
mutate_in src/renderer/lib/applications.ts "geç gelen yanıt yenisinin üstüne yazıyor" \
    "s=s.replace('      if (requests.get(target) !== ticket) return;\\n','',1)"
mutate_in src/renderer/lib/applications.ts "biten okuma bekliyor sayılıyor" \
    "s=s.replace('      requests.delete(target);\\n      publish(value);','      publish(value);',1)"
mutate_in src/renderer/lib/applications.ts "alan adı değişen site eski sonucu gösteriyor" \
    "s=s.replace('return last?.domain === domain ?','return last ?',1)"
mutate_in src/renderer/lib/applications.ts "saklanan satır canlı gibi yeşil" \
    "s=s.replace('? \"warn\" : \"muted\";','? \"warn\" : \"ok\";',1)"
mutate_in src/renderer/lib/applications.ts "okunamayan satırın sitesi ölçülüyor" \
    "s=s.replace('!!app?.domain && (!current || !!fresh)','!!app?.domain',1)"
mutate_in src/renderer/lib/applications.ts "canlı sürüm değişince eski geri alma onayı geçerli" \
    "s=s.replace('JSON.stringify([row.state, row.live]) : null','row.state : null',1)"
mutate_in src/renderer/lib/applications.ts "dal değişince eski yayın onayı geçerli" \
    "s=s.replace('return JSON.stringify([row.app.repository, row.app.branch]);','return row.name;',1)"
mutate_in src/renderer/lib/applications.ts "okunamayan uygulamada onay kutusu açık kalıyor" \
    "s=s.replace('row.state === \"failed\" || !row.app','!row.app',1)"
mutate_in src/renderer/lib/applications.ts "kurulu olmayan aracın boş listesi okuma sayılıyor" \
    "s=s.replace('return installed && read.error === null','return (installed || !installed) && read.error === null',1)"
mutate_in src/renderer/lib/applications.ts "araç aranırken \"her şey yolunda\"" \
    "s=s.replace('p.installed === null || (p.loading','(p.loading',1)"
mutate_in src/renderer/lib/fleet.ts "durum okunamayınca uygulama listesi atılıyor" \
    "s=s.replace('? { apps: apps.value }','? (status.status === \"fulfilled\" ? { apps: apps.value } : {})',1)"
mutate_in src/renderer/lib/fleet.ts "okunamayan durum hatasız görünüyor" \
    "s=s.replace('{ failure: errorText(status.reason) }','{}',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan alarm listesi \"alarm yok\" oluyor" \
    "s=s.replace('if (unread.length > 0) return','if (unread.length > 99) return',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan alarm listesi bakılacaklarda yok" \
    "s=s.replace('if (card.alarmsFailure) return','if (card.alarmsFailure === \"\") return',1)"
mutate_in src/renderer/lib/overview.ts "ilk okuma bitmeden \"her şey yolunda\"" \
    "s=s.replace('cards.some((c) => c.state === \"loading\") || (!ready','(!ready',1)"
mutate_in src/renderer/lib/overview.ts "okunmamış sunucu varken \"her şey yolunda\"" \
    "s=s.replace('return unread || cards.some','return cards.some',1)"
mutate_in src/renderer/lib/overview.ts "biten sertifika yalnız sarı" \
    "s=s.replace('days < 0 ? \"bad\" :','days < -999 ? \"bad\" :',1)"
mutate_in src/renderer/lib/overview.ts "internet yokken her site ayrı sorun" \
    "s=s.replace('  const sites: Attention[] = offline\\n','  const sites: Attention[] = offline && now < 0\\n',1)"
mutate_in src/renderer/lib/overview.ts "sarılar kırmızılardan önce" \
    "s=s.replace('return [...all.filter((x) => x.tone === \"bad\"), ...all.filter((x) => x.tone === \"warn\")];','return all;',1)"
mutate_in src/renderer/lib/management-results.ts "Date sınırını aşan zaman ekranı düşürüyor" \
    "s=s.replace('u64(v) && Number(v) <= 8.64e12','u64(v)',1)"
mutate_in src/renderer/lib/search.ts "aramada Türkçe ı ile i ayrı" \
    "s=s.replace('.replaceAll(\"ı\", \"i\")','',1)"
mutate_in src/renderer/lib/search.ts "aşağı ok sonda takılıyor" \
    "s=s.replace('return (index + 1) % length;','return Math.min(index + 1, length - 1);',1)"
mutate_in src/renderer/lib/updates.ts "tipografik tırnaklı ad kabukta bölünüyor" \
    "s=s.replace('value.replace(/[\\'‘’‚‛]/g, \"\$&\$&\")','value.replaceAll(\"\\'\", \"\\'\\'\")',1)"
mutate_in src/renderer/lib/updates.ts "yönetici hedefi yokken -s öneriliyor" \
    "s=s.replace('return hasAdmin ?','return name ?',1)"

echo "== Yeni sunucu satırı ve okunamayan değerler (K-183) =="
mutate_in src/renderer/lib/connect.ts "seçenekle başlayan makine adı komuta giriyor" \
    "s=s.replace('(?:\\\\w[\\\\w.-]*|','(?:[\\\\w.-]+|',1)"
mutate_in src/renderer/lib/connect.ts "seçenekle başlayan kullanıcı adı komuta giriyor" \
    "s=s.replace('USER = /^\\\\w[\\\\w.-]*','USER = /^[\\\\w.-]+',1)"
mutate_in src/renderer/lib/connect.ts "ek komut kurulum satırına giriyor" \
    "s=s.replace('if (!match && !BARE_IPV6.test(address)) return null;','',1)"
mutate_in src/renderer/lib/connect.ts "root olmayan hesap sudo istemeden kuruluyor" \
    "s=s.replace('admin === \"root\" ? \"\" : \"-sudo \"','admin === \"root\" ? \"\" : \"\"',1)"
mutate_in src/renderer/lib/connect.ts "kurulum istemci hesabıyla deneniyor" \
    "s=s.replace('user === CLIENT_USER ? \"root\" : user','user',1)"
mutate_in src/renderer/lib/connect.ts "bağlanırken port kayboluyor" \
    "s=s.replace('target: \`\${CLIENT_USER}@\${address}\`','target: \`\${CLIENT_USER}@\${port === undefined ? address : address.slice(0, -port.length - 1)}\`',1)"
mutate_in src/renderer/lib/overview-detail.ts "51. uygulama sıfır istek görünüyor" \
    "s=s.replace('traffic.apps.length < MAX_ROWS ? 0 : null','0',1)"
mutate_in src/renderer/lib/overview-detail.ts "düşen okumanın sayıları canlı görünüyor" \
    "s=s.replace('v.traffic !== null && v.state !== \"live\"','v.traffic === null && v.state !== \"live\"',1)"
mutate_in src/renderer/lib/overview-detail.ts "okunamayan sunucuda 0 uygulama" \
    "s=s.replace('.length || null);','.length);',1)"
mutate_in src/renderer/lib/overview-detail.ts "girişsiz platform bağlı görünüyor" \
    "s=s.replace('if (read.error !== null) return','if (read.error === \"\") return',1)"
mutate_in src/renderer/lib/overview-detail.ts "eski sunucunun trafiği hep okunuyor görünüyor" \
    "s=s.replace('if (views.size === 0 || has(\"loading\"))','if (views.size > 0)',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan yer varken hepsi çalışıyor" \
    "s=s.replace('return blind > 0 ? { value, note','return blind > 99 ? { value, note',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan liste \"uygulama yok\" oluyor" \
    "s=s.replace('if (total === 0) return blind > 0 ?','if (total === 0) return blind > 99 ?',1)"
mutate_in src/renderer/lib/overview.ts "cevabı beklenen sunucu ulaşılmış sayılıyor" \
    "s=s.replace('return count(\"loading\") > 0 ?','return count(\"loading\") > 99 ?',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan yerin dağıtımı sıfır yazıyor" \
    "s=s.replace('value: week === 0 ? \"—\" : String(week)','value: String(week)',1)"
mutate_in src/renderer/lib/overview.ts "okunamayan yer varken dağıtım yok deniyor" \
    "s=s.replace('if (blind > 0) return','if (blind > 99) return',1)"
mutate_in src/renderer/lib/overview-detail.ts "düşen okumanın site sayısı canlı görünüyor" \
    "s=s.replace('view?.state === \"live\" ? view.traffic : null','view?.traffic',1)"

echo "== Otomatik dağıtım (K-182) =="
mutate_in src/renderer/lib/auto-deploy.ts "izlenen dal yerine uygulamanın dalı yazılıyor" \
    "s=s.replace('\"unknown\" : \"on\", branch: a.branch','\"unknown\" : \"on\", branch',1)"
mutate_in src/renderer/lib/auto-deploy.ts "süresi dolan dağıtım sorunsuz görünüyor" \
    "s=s.replace('  [\"Stopped after 45 minutes. Check the release and deploy manually.\", \"timed_out\"],\n','',1)"
mutate_in src/renderer/lib/consoleRedact.ts "tiresiz kurtarma kodu konsolda görünüyor" \
    "s=s.replace('{5}-?[A-Za','{5}-[A-Za',1)"
mutate_in src/renderer/lib/auto-deploy.ts "el değiştiren depo açıklanmıyor" \
    "s=s.replace('if (error === REPLACED) return t(\"auto.repository\");','',1)"
mutate_in src/renderer/lib/consoleRedact.ts "dal adı kod sanılıp gizleniyor" \
    "s=s.replace('command === \"app update\" && UPDATE','command === \"\" && UPDATE',1)"

echo "== Konsol blokları ve öneriler (K-184) =="
mutate_in src/renderer/lib/consoleBlocks.ts "kopyaya konsolun kendi notu giriyor" \
    "s=s.replace('block.lines.filter(isOutput).map','block.lines.map',1)"
mutate_in src/renderer/lib/consoleBlocks.ts "uzun çıktının başı kopyalanıyor" \
    "s=s.replace('text.slice(-COPY_MAX)','text.slice(0, COPY_MAX)',1)"
mutate_in src/renderer/lib/consoleBlocks.ts "kullanıcının açtığı eski blok kapalı kalıyor" \
    "s=s.replace('chosen.get(block.id) ?? (latest','(latest',1)"
mutate_in src/renderer/lib/consoleBlocks.ts "durdurulan komut hata görünüyor" \
    "s=s.replace('block.head.head?.stopped ? \"stopped\" : \"bad\"','\"bad\"',1)"
mutate_in src/renderer/lib/consoleBlocks.ts "büyüyen satır yeniden çizilmiyor" \
    "s=s.replace(' && a.lines.at(-1) === b.lines.at(-1)','',1)"
mutate_in src/renderer/lib/consoleBuffer.ts "biten komutun süresi işlemeye devam ediyor" \
    "s=s.replace('{ ...l.head, endedAt: at }','{ ...l.head }',1)"
mutate_in src/renderer/lib/consoleSuggest.ts "kod sorulurken yazılan öneriye gidiyor" \
    "s=s.replace(' && !p.awaitingInput','',1)"
mutate_in src/renderer/lib/consoleSuggest.ts "kart açıkken öneri soruluyor" \
    "s=s.replace(' && !p.held','',1)"
mutate_in src/renderer/hooks/useSuggestions.ts "her tuşta sunucuya bağlanılıyor" \
    "s=s.replace('consoleComplete(\"\", line','consoleComplete(\"hetzner\", line',1)"
mutate_in src/renderer/lib/consoleSuggest.ts "bir sunucunun uygulama adları öbüründe görünüyor" \
    "s=s.replace('[server, line]','[line]',1)"
mutate_in src/renderer/lib/consoleRedact.ts "-env değeri konsolda görünüyor" \
    "s=s.replace('maskFlagValues(maskPositionals(args))','maskPositionals(args)',1)"
mutate_in src/renderer/lib/consoleRedact.ts "araya -s girince değer konsolda görünüyor" \
    "s=s.replace('if (word !== typed) masked[at] = word;','',1)"
mutate_in src/renderer/lib/consoleRedact.ts "sekmeli satırda değer görünüyor" \
    "s=s.replace('if (control >= 0) return','if (control < -1) return',1)"
mutate_in src/renderer/hooks/useConsole.ts "gizli değerli satır Tab ile gönderiliyor" \
    "s=s.replace('if (hasSecret(text)) return null;','',1)"
mutate_in src/renderer/lib/consoleSession.ts "reddedilen yanıt komutu unutturuyor" \
    "s=s.replace('{ ...s, buffer: append(s.buffer, \"err\"','{ ...s, run: null, buffer: append(s.buffer, \"err\"',1)"
mutate_in src/renderer/lib/consoleSession.ts "gecikmiş çıktı yeni komutun bloğuna giriyor" \
    "s=s.replace('appendTo(s.buffer, late?.line ?? null, stream','append(s.buffer, stream',1)"
mutate_in src/renderer/lib/consoleBlocks.ts "başlığı düşen blok kapanıp açılamıyor" \
    "s=s.replace('block.head === null || (','(',1)"
mutate_in src/renderer/lib/consoleSuggest.ts "yazılan sır öneri için gönderiliyor" \
    "s=s.replace(' && !hasSecret(p.line)','',1)"
mutate_in src/renderer/lib/consoleSuggest.ts "ortada istenen Tab adayı satırın sonuna giriyor" \
    "s=s.replace('const before = line.slice(0, at);','const before = line;',1)"
mutate_in src/renderer/lib/consoleLayout.ts "küçük pencerede gizli kart pencereden taşıyor" \
    "s=s.replace('Math.min(Math.floor(windowHeight * MAX_RATIO), windowHeight - CARD_GAP_PX - CARD_MIN_PX)','Math.floor(windowHeight * MAX_RATIO)',1)"

echo "== Canlı trafik (K-180) =="
mutate_in src/renderer/lib/traffic.ts "bozuk sayı 0 gösteriliyor" \
    "s=s.replace('value >= 0) return value;\\n  throw new Error(INVALID);','value >= 0) return value;\\n  return 0;',1)"
mutate_in src/renderer/lib/traffic.ts "yön değiştiren karakterli yol satırı başka gösteriyor" \
    "s=s.replace(' && !/[\\\\p{C}\\\\p{Zl}\\\\p{Zp}]/u.test(s)','',1)"
mutate_in src/renderer/lib/traffic.ts "istek yokken hata oranı %0 yazıyor" \
    "s=s.replace('(serverErrors / total) * 100 : null','(serverErrors / total) * 100 : 0',1)"
mutate_in src/renderer/lib/traffic.ts "ölçülmemiş süre 0 ms görünüyor" \
    "s=s.replace('averageUs: t.timed > 0 ? t.averageUs : null','averageUs: t.averageUs',1)"
mutate_in src/renderer/lib/traffic.ts "eski sunucuda yükseltin yerine hata yazıyor" \
    "s=s.replace('return \"unsupported\";','return \"failed\";',1)"
mutate_in src/renderer/lib/traffic.ts "oturum bitince sayılar ekranda kalıyor" \
    "s=s.replace('state === \"failed\" && view.readAt !== null','view.readAt !== null',1)"
mutate_in src/renderer/lib/traffic.ts "okuma düşünce adresler ekranda kalıyor" \
    "s=s.replace('...trafficView.hide(view), state','...view, state',1)"
mutate_in src/renderer/lib/traffic-poll.ts "pencere gizlenince yoldaki yanıt adresleri geri getiriyor" \
    "s=s.replace('forget() {\\n      turn += 1;','forget() {',1)"
mutate_in src/renderer/lib/traffic-poll.ts "pencere gizlenince adresler silinmiyor" \
    "s=s.replace('      apply(trafficView.hide);\\n','',1)"
mutate_in src/renderer/lib/traffic-poll.ts "kapanan sayfaya yanıt yazılıyor" \
    "s=s.replace('stop() {\\n      turn += 1;','stop() {',1)"
mutate_in src/renderer/lib/traffic-poll.ts "oturum istenirken sormayı sürdürüyor" \
    "s=s.replace('if (failure !== \"failed\") stopped = true;','',1)"
mutate_in src/renderer/lib/traffic-poll.ts "eski istek yenisinin kilidini açıyor" \
    "s=s.replace('if (mine === turn) busy = false;','busy = false;',1)"
mutate_in src/renderer/lib/theme-switch.ts "adresleri gizlemek geç kaydediliyor" \
    "s=s.replace(' || next.visitorIps !== prev.visitorIps','',1)"
mutate_in src/renderer/lib/theme-switch.ts "görünümü sıfırlamak gizlenen adresleri açıyor" \
    "s=s.replace(', visitorIps: current.visitorIps','',1)"
mutate_in src/renderer/lib/consoleTarget.ts "çıkış yapılınca trafik sayfası yenilenmiyor" \
    "s=s.replace(' || words[0] === \"logout\"','',1)"
mutate_in src/renderer/lib/consoleTarget.ts "tırnaklı çıkış trafik sayfasını yenilemiyor" \
    "s=s.replace('line.replace(/[\"\']/g, \"\")','line',1)"
mutate_in src/renderer/lib/management.ts "yayındaki uygulama düz onayla siliniyor" \
    "s=s.replace('=== \"\" ? \"dialog\" : \"console\"','=== \"\" ? \"dialog\" : \"dialog\"',1)"
mutate_in src/renderer/lib/traffic.ts "dakikalar önceki sayılar ekranda kalıyor" \
    "s=s.replace('now - view.readAt <= STALE_MS','now >= view.readAt',1)"
mutate_in src/renderer/lib/traffic.ts "gizlenen adresler ekrandan silinmiyor" \
    "s=s.replace('visitors: [] }','visitors: view.traffic.visitors }',1)"

mutate_go internal/appearance/appearance.go "kapatılan ziyaretçi adresleri yeniden açılıyor" \
    "s=s.replace('o[\"visitorIps\"] != false','o[\"visitorIps\"] != \"\"',1)"
mutate_go internal/bridge/bridge.go "gizliyken de adres isteniyor" \
    "s=s.replace('\"include_visitors\": includeVisitors','\"include_visitors\": includeVisitors || true',1)"

echo "== Güvenlik sayfası (K-188) =="
mutate_in src/renderer/lib/security.ts "eski kayıttan güvenlik sayısı çıkıyor" \
    "s=s.replace('if (raw.report !== \"SECURITY_REPORT_FRESH\") return partial(\"unknown\");','',1)"
mutate_in src/renderer/lib/security.ts "okunamayan ölçümle yapılacak bir şey yok deniyor" \
    "s=s.replace('tone: read ? \"ok\" : \"muted\"','tone: \"ok\"',1)"
mutate_in src/renderer/lib/security.ts "eksik toplam tam görünüyor" \
    "s=s.replace('complete: known.length === values.length','complete: true',1)"
mutate_in src/renderer/lib/security.ts "engellemeyen fail2ban'ın yasakları sayılıyor" \
    "s=s.replace('fail2ban === \"FAIL2BAN_STATE_RUNNING\" ? count(raw.banned) : null','count(raw.banned)',1)"
mutate_in src/renderer/lib/security.ts "okunamayan sunucu engellemiyor sayılıyor" \
    "s=s.replace('views.filter((v) => v.fail2ban !== \"unknown\").length','views.length',1)"
mutate_in src/renderer/lib/security.ts "eksik port listesi tam gösteriliyor" \
    "s=s.replace(' || !raw.ports.every(isPort)','',1)"
mutate_in src/renderer/lib/security.ts "kaydı olmayan sunucuda kapatılmış port yok deniyor" \
    "s=s.replace('moment(raw.closed_checked_unix) === null || ','',1)"
mutate_in src/renderer/lib/security.ts "dinleyicisi görünmeyen kapalı portun açma düğmesi kayboluyor" \
    "s=s.replace('const all = [...listening, ...(closedPorts ?? []).filter((port) => !seen.has(key(port)))];','const all = [...listening];',1)"
echo "== Integrations (K-185) =="
mutate_in src/renderer/lib/integrations.ts "eski kayıttan bağlı kanal çıkıyor" \
    "s=s.replace('raw.report !== \"NOTIFY_REPORT_FRESH\" || ','',1)"
mutate_in src/renderer/lib/integrations.ts "tanınmayan durum bağlı görünüyor" \
    "s=s.replace(': plain(\"unknown\");',': plain(\"ok\");',1)"
mutate_in src/renderer/lib/consoleSession.ts "gizli yanıt ekranda görünüyor" \
    "s=s.replace('inputSecret: event.data.secret','inputSecret: false',1)"

echo "== Düğmeler (K-179) =="
mutate_in src/renderer/components/settings/UpdateSettings.tsx "adsız düğme test edilmeden giriyor" \
    "s=s.replace(' data-testid=\"update-open\"','',1)"
mutate_in src/renderer/components/settings/UpdateSettings.tsx "düğmenin simgesi yok" \
    "s=s.replace('<LineIcon name=\"external\" />{t(\"updates.open\")}','{t(\"updates.open\")}',1)"

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
if [ "$olculen" -eq 0 ]; then
    echo "!! Hiç mutant ölçülmedi"
    exit 1
fi
echo "Bütün mutasyonlar yakalandı ($OLCUM, $YARI. yarı: $sira mutantın $olculen tanesi)."
