#!/usr/bin/env bash
# Silinen uygulamaların artıklarını (K-213) ve Kadran'ın kendisini (K-214)
# kaldıran komutların testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Duran bir uygulamanın verisinin silinmesi.
#   - "Veri kalsın" denen sunucuda verinin silinmesi.
#   - Yarıda kalan kaldırmanın "bitti" diye yazılması.
#
# Düzenek diğerleriyle aynı: tek eşleşme (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: internal/bootstrap/leftovers.go internal/bootstrap/uninstall.go internal/cli/removal.go
# kapsam: internal/bootstrap/install.sh deploy/systemd/
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/bootstrap/leftovers.go internal/bootstrap/uninstall.go internal/cli/removal.go
)
BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap 'restore; rm -rf "$BAKDIR"' EXIT

fail=0

# Paket yolu desktop/ ile başlıyorsa o modülde koşar.
go_test() {
    local pkg="$1"
    shift
    case "$pkg" in
        ./desktop/*) (cd desktop && go test "./${pkg#./desktop/}" -count=1 -timeout 120s "$@") ;;
        *) go test "$pkg" -count=1 -timeout 120s "$@" ;;
    esac
}

declare -A TABAN=()
taban_yesil() {
    local key="$1 $2"
    [[ -n "${TABAN[$key]:-}" ]] && return 0
    restore
    # -v: desen hiçbir testi seçmezse go test yine 0 döner.
    local out
    if ! out=$(go_test "$1" -run "$2" -v 2>&1) || [[ "$out" != *"--- PASS"* ]]; then
        echo "!! TABAN KIRMIZI: mutasyonsuz kodda '$1 $2' düşüyor ya da hiç test seçmiyor — ölçüm YAPILMADI"
        exit 1
    fi
    TABAN[$key]=1
}

# mutate <ad> <dosya> <paket> <test-deseni>   (python ifadesi stdin'den)
mutate() {
    local name="$1" file="$2" pkg="$3" want="$4" expr
    expr="$(cat)"
    taban_yesil "$pkg" "$want"
    restore
    if ! MUT_FILE="$file" MUT_EXPR="$expr" python - <<'PY'
import io, os, sys
class _S(str):
    def replace(self, a, b, *r):
        n = self.count(a)
        if n != 1:
            sys.stderr.write('REPLACE ' + str(n) + ' KEZ ESLESTI (1 olmali): ' + repr(a[:70]) + chr(10))
            sys.exit(8)
        return _S(str.replace(self, a, b, *r))
p = os.environ['MUT_FILE']
s = _S(io.open(p, encoding='utf-8').read())
o = s
exec(os.environ['MUT_EXPR'])
if s == o:
    sys.exit(9)
io.open(p, 'w', encoding='utf-8', newline='\n').write(s)
PY
    then
        echo "  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI"
        fail=1
        return
    fi
    local build_out
    if ! build_out=$(go_test "$pkg" -run '^$' 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Çıktı:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi
    if go_test "$pkg" -run "$want" >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

mutate "başarısız kaldırma başarı sayılıyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestUninstall$' <<'EOF'
s = s.replace('err == nil && !removed', 'err == nil && !removed && out == "yok"', 1)
EOF
mutate "kurulumun yazdığı bir yol unutulmuş" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestUninstallCoversTheInstaller' <<'EOF'
s = s.replace(' /etc/tmpfiles.d/kadran-proxy.conf', '', 1)
EOF
mutate "kurulumun açtığı bir kullanıcı unutulmuş" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestUninstallCoversTheInstaller' <<'EOF'
s = s.replace(' kadran-caddy kadran-git"', '"', 1)
EOF
mutate "kesilen kaldırmada portlar kayboluyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestUninstallKeepsPortsWhenCancelled' <<'EOF'
s = s.replace('return stdout.String(), fmt.Errorf("%s: %w", what, err)', 'return "", fmt.Errorf("%s: %w", what, err)', 1)
EOF
mutate "sunucunun satırı doğrulanmıyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemovalIgnoresUnexpectedOutput' <<'EOF'
s = s.replace('ok && validPort(port)', 'ok && (validPort(port) || true)', 1)
EOF
mutate "sunucunun hata metni süzülmüyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemovalIgnoresUnexpectedOutput' <<'EOF'
s = s.replace('unicode.IsControl(r)', 'unicode.IsControl(r) && r < 0', 1)
EOF
mutate "geçersiz ad sunucuya gidiyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestLeftovers$' <<'EOF'
s = s.replace('} else if !ValidAppID(app) {', '} else if false {', 1)
EOF
mutate "açılan portlar kullanıcıya yazılmıyor" internal/cli/removal.go ./internal/cli/ 'TestRemovalCommands' <<'EOF'
s = s.replace('if len(reopened) > 0 {', 'if len(reopened) > 99 {', 1)
EOF
mutate "veri seçimi sorulmuyor" internal/cli/removal.go ./internal/cli/ 'TestRemovalCommands' <<'EOF'
s = s.replace('\tif *o.keep == *o.remove {', '\tif *o.keep && *o.remove {', 1)
EOF
mutate "-keep-data veriyi siliyor" internal/cli/removal.go ./internal/cli/ 'TestRemovalCommands' <<'EOF'
s = s.replace('r.Uninstall(ctx, opts, *o.remove)', 'r.Uninstall(ctx, opts, true)', 1)
EOF
mutate "-all yanında uygulama adı kabul ediliyor" internal/cli/removal.go ./internal/cli/ 'TestRemovalCommands' <<'EOF'
s = s.replace('\t\twant, app = 1, ""\n', '\t\twant, app = fs.NArg(), ""\n', 1)
EOF
mutate "kayıtlı olmayan sunucuda çalışıyor" internal/cli/removal.go ./internal/cli/ 'TestAdminGuardRefusesOtherTarget' <<'EOF'
s = s.replace('\tif err := c.checkServerTarget(raw); err != nil {\n\t\treturn nil, bootstrap.KeyOptions{}, err\n\t}\n', '', 1)
EOF

if [ "$(go env GOOS)" = linux ]; then
mutate "kayıtlı uygulama artık sayılıyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('--list-apps 2>/dev/null', '--list-apps >/dev/null 2>&1', 1)
EOF
mutate "konteyneri duran uygulama artık sayılıyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('    docker ps -a --filter label=kadran.app_id --format \'{{.Label "kadran.app_id"}}\' &&\n', '', 1)
EOF
mutate "okunamayan konteyner listesi boş sayılıyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('--format \'{{.Label "kadran.app_id"}}\' &&', '--format \'{{.Label "kadran.app_id"}}\' ;', 1)
EOF
mutate "adı benzeyen uygulamanın arşivi siliniyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('rm -f -- "$a/kadran-hacim-$app-"$stamp.tar.zst.age', 'rm -f -- "$a/kadran-hacim-$app-"*', 1)
EOF
mutate "silinemeyen imaj bitti sayılıyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('docker image rm "$t" >/dev/null || ok=0', 'docker image rm "$t" >/dev/null || true', 1)
EOF
mutate "Docker kapalıyken kaldırma sürüyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('nothing was changed. Start Docker and try again" >&2; exit 3; }', 'nothing was changed. Start Docker and try again" >&2; }', 1)
EOF
mutate "veritabanı durdurulmadan öldürülüyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('    docker stop -t 30 $ids >/dev/null\n', '', 1)
EOF
mutate "adsız Docker diskleri kalıyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('docker rm -f -v $ids', 'docker rm -f $ids', 1)
EOF
mutate "-keep-data imajları siliyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if [ "$data" = delete ]; then for i in $(images); do docker', 'if true; then for i in $(images); do docker', 1)
EOF
mutate "açılan portlar sunucudan okunmuyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace("sed 's/^/reopened /'", "sed 's/^/x /'", 1)
EOF
mutate "yarım kalan kaldırma port listesini siliyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if [ -n "$left" ]; then', 'rm -rf /etc/kadran\nif [ -n "$left" ]; then', 1)
EOF
mutate "bağlı diskin verisi siliniyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('mountpoint -q /var/lib/kadran/volumes; then continue; fi', 'false; then continue; fi', 1)
EOF
mutate "kullanıcının Docker ayarı siliniyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if [ "$now" = "$(pool 24)" ] || [ "$now" = "$(pool 16)" ]; then rm', 'if true; then rm', 1)
EOF
mutate "listelenemeyen imaj yok sayılıyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
s = s.replace('tagged=$(tags "$app") || ok=0', 'tagged=$(tags "$app") || true', 1)
EOF
mutate "veri Docker işlerinden sonra siliniyor" internal/bootstrap/leftovers.go ./internal/bootstrap/ 'TestRemoteLeftovers' <<'EOF'
line = '    rm -rf --one-file-system -- "$v/$app" || ok=0\n'
s = s.replace(line, '', 1).replace('    if [ "$ok" = 1 ]; then echo', line + '    if [ "$ok" = 1 ]; then echo', 1)
EOF
mutate "konteyneri duran uygulamanın verisi siliniyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if ! ids=$(containers) || [ -n "$ids" ]; then', 'if false; then', 1)
EOF
mutate "yanıtsız Docker temiz sayılıyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('    left="$left (Docker did not answer)"', '    :', 1)
EOF
mutate "kalan güvenlik duvarı kuralı söylenmiyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if firewall; then left=', 'if false; then left=', 1)
EOF
mutate "komutu silinmiş Docker yok sayılıyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('elif [ -S /run/docker.sock ]; then', 'elif false; then', 1)
EOF
mutate "kalan şeyler söylenmiyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('if [ -n "$left" ]; then', 'if false; then', 1)
EOF
mutate "bozuk sshd ayarı yükleniyor" internal/bootstrap/uninstall.go ./internal/bootstrap/ 'TestRemoteUninstall' <<'EOF'
s = s.replace('/usr/sbin/sshd)" -t; then', '/usr/sbin/sshd)" -t || true; then', 1)
EOF
else
    echo "Linux değil: sunucudaki betiklerin mutantları ölçülmedi"
fi

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
