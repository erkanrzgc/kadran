#!/usr/bin/env bash
# Mağaza uygulamalarının dayandığı sınırlar: tarif (K-192), parola kapısı
# (K-193), yan servisler (K-194) ve yapay zekâ yardımcısının okuyabildikleri
# (K-195). Her mutant kendi alt kabuğunda geri alınır.
# kapsam: build/caddy/gate internal/mcp internal/catalog internal/deploy internal/health internal/api internal/cli
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Part|Gate|Password|Cookie|Header|MCP|Serve|Tool|Recipe|Source|Protected|Secret|Reason|Plain|Logs|Cache|Initialize|Env|Fit|Arch|Helper|Output|Query'

# deneme <paket> — kapı ayrı bir Go modülünde durur.
deneme() {
    if [[ "$1" == ./build/caddy/* ]]; then (cd build/caddy && go test -count=1 "${@:2}" "./${1#./build/caddy/}"); else go test -count=1 "${@:2}" "$1"; fi
}

for p in ./build/caddy/gate/ ./internal/mcp/ ./internal/catalog/ ./internal/deploy/ ./internal/health/ ./internal/api/ ./internal/cli/; do
    if ! deneme "$p" -run "$testler"; then
        echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
        exit 1
    fi
done

# mutate <dosya> <aranan> <yerine> <ad>
mutate() (
    hedef="$1"
    paket="./$(dirname "$hedef")/"
    yedek=$(mktemp)
    cp "$hedef" "$yedek"
    restore() { cp "$yedek" "$hedef" && rm -f "$yedek"; }
    trap restore EXIT

    python - "$hedef" "$2" "$3" <<'PY'
import sys
from pathlib import Path
p = Path(sys.argv[1])
a, b = sys.argv[2:]
s = p.read_text(encoding="utf-8")
n = s.count(a)
if n != 1 or a == b:
    sys.exit(f"REPLACE {n} KEZ ESLESTI (1 olmali): {a!r}")
p.write_text(s.replace(a, b), encoding="utf-8")
PY
    if ! deneme "$paket" -run '^$'; then
        echo "!! MUTANT DERLENMİYOR: $4"
        exit 1
    fi
    if sonuc=$(deneme "$paket" -run "$testler" 2>&1); then
        echo "  KIRMIZI OLMADI: $4"
        exit 1
    fi
    if ! grep -q '^--- FAIL: Test' <<<"$sonuc"; then
        echo "!! Test hatası doğrulanamadı: $4"
        echo "$sonuc"
        exit 1
    fi
    echo "  yakalandı: $4"
)

kapi=build/caddy/gate/handler.go
parca=internal/deploy/parts.go
kopya=internal/deploy/partcontainer.go
nobet=internal/health/parts.go
kural=internal/api/parts.go
mcp=internal/mcp/server.go
oku=internal/cli/mcp.go

echo "== Parola kapısı (K-193) =="
mutate "$kapi" 'len(want) != sha256.Size' 'len(want) > sha256.Size' 'boş özetle kapı açılıyor'
mutate "$kapi" 'if !known && !basic {' 'if false {' 'parolasız geçiliyor'
mutate "$kapi" 'basic = basic && h.matches(password)' '' 'herhangi bir parola geçiyor'
mutate "$kapi" 'r.Header.Del("Authorization")' '_ = r' 'parola uygulamaya iletiliyor'
mutate "$kapi" '	dropCookie(r)
' '' 'kapının çerezi uygulamaya iletiliyor'
mutate "$kapi" 'len(r.Header.Values("Authorization")) > 1' 'false' 'ikinci başlık denetlenmeden sızıyor'
mutate "$kapi" 'Secure: true, HttpOnly: true' 'Secure: true, HttpOnly: false' 'çerezi sayfanın betiği okuyabiliyor'

echo "== Tarif (K-192) =="
mutate internal/catalog/catalog.go '|| branch != GitBranch' '' 'başka dal mağaza sayılıyor'
mutate internal/catalog/catalog.go 'a.Login.Kind == LoginNone || ' '' 'girişi olmayan uygulama herkese açık kuruluyor'
mutate internal/catalog/catalog.go '|| a.Login.Kind == LoginDefault' '' 'parolası bilinen uygulama herkese açık kuruluyor'

echo "== Yan servisler (K-194) =="
mutate "$parca" 'state.Index = 1 - old.Index' 'state.Index = old.Index' 'yeni kopya eskisinin yerine yazılıyor'
mutate "$parca" 'if old.Hash != hash {' 'if true {' 'değişmeyen yan servis her dağıtımda yeniden kuruluyor'
mutate "$parca" 'return m.prepare(ctx, app, c.part, c.before, false)' 'return nil' 'açılmayan güncellemede eskisi geri gelmiyor'
mutate "$kopya" 'if !r.Running() {
				return errors.New(' 'if false {
				return errors.New(' 'duran servis hazır bekleniyor'
mutate "$kopya" 'if execclient.NetworkGone(err) {' 'if false {' 'ağı silinen yan servis bir daha açılmıyor'
mutate "$kopya" 'VolumeName = p.Name + "-" + v.VolumeName' 'VolumeName = v.VolumeName' 'yan servisin diski uygulamanınkiyle karışıyor'
mutate internal/deploy/probe.go 'RawQuery: query,' 'RawQuery: query[:0],' 'sağlık adresinin sorgusu gönderilmiyor'
mutate internal/deploy/gateerror.go 'return out[max(0, len(out)-lastOutputBytes):]' 'return out' 'son satırlar sınırsız taşınıyor'
mutate internal/deploy/gateerror.go 'return e.Err.Error()' 'return e.Err.Error() + string(e.Output)' 'uygulamanın çıktısı denetim kaydına yazılıyor'
mutate internal/api/deploy.go '		_ = output(gate.Output, true)' '' 'açılamayan uygulamanın çıktısı gösterilmiyor'
mutate "$nobet" '>= grace' '>= 1000*grace' 'açılmayan yan servis uygulamayı sonsuza dek durduruyor'
mutate "$nobet" 'now.Before(st.next)' 'false' 'çöken yan servis beklemeden yeniden başlatılıyor'
mutate "$kural" 'name == appdb.ReleaseID || ' '' 'yan servis veritabanının adını alabiliyor'
mutate "$kural" ' || names[name] {' ' {' 'aynı ad iki kez kabul ediliyor'
mutate "$kural" 'if len(items) > 8 {' 'if len(items) > 80 {' 'yan servis sayısı sınırsız'

echo "== Yapay zekâ yardımcısı (K-195) =="
mutate "$oku" 'hideEnvValues(spec.GetBuildArgs())' '_ = spec' 'derleme değişkeninin değeri gösteriliyor'
mutate "$oku" 'redactApp(spec)' '_ = spec' 'ortam değişkeninin değeri gösteriliyor'
mutate "$oku" 'if spec.GetGate() != "" {' 'if false {' 'parola özeti gösteriliyor'
mutate "$oku" 'unicode.Is(unicode.Cf, r) ||' '' 'görünmez yön işareti geçiyor'
mutate "$oku" 'if lines < 1 || lines > mcpMaxLines {' 'if lines < 1 {' 'günlük satırı sınırsız istenebiliyor'
mutate "$oku" 'case codes.NotFound, codes.InvalidArgument,' 'case codes.Unavailable, codes.NotFound, codes.InvalidArgument,' 'bağlantı hatası yardımcıya olduğu gibi gidiyor'
mutate "$mcp" 'if !c.ready {' 'if false {' 'tanışmadan araç çağrılıyor'
mutate "$mcp" 'p.Required && !given' 'false && !given' 'eksik değişken fark edilmiyor'
