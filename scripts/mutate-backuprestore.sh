#!/usr/bin/env bash
# Kadran'ın veritabanını sunucudan geri yükleyen komutun (K-211) testleri
# GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Kadran'ın kapalı kalması ya da açılmayan yedekten geri dönülmemesi.
#   - Hatanın "geri yüklendi" diye yazılması.
#   - Geri yüklemeden sonra hiçbir uygulamanın dağıtılamaması.
#
# Düzenek diğerleriyle aynı: tek eşleşme (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: internal/bootstrap/backuprestore.go internal/cli/backuprestore.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/bootstrap/backuprestore.go internal/cli/backuprestore.go
    internal/store/releases.go internal/store/restore.go internal/api/deploy.go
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




echo "== Komut =="
mutate "yol parçası taşıyan ad sunucuya gidiyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRestoreBackupRefusesOtherNames' <<'EOF'
s = s.replace('MustCompile(`^(kadran', 'MustCompile(`(kadran', 1)
EOF
mutate "sunucunun hatası başarı sanılıyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRestoreBackupReportsFailures' <<'EOF'
s = s.replace('restoreNotFound, restoreUndone, restoreBroken:', 'restoreNotFound, restoreBroken:', 1).replace('\tcase 0:\n', '\tcase 0, restoreUndone:\n', 1)
EOF
mutate "başka bir dizindeki yedek kabul ediliyor" internal/cli/backuprestore.go ./internal/cli/ 'TestBackupRestore' <<'EOF'
s = s.replace('strings.TrimPrefix(fs.Arg(0), serverBackupDir)', 'fs.Arg(0)[strings.LastIndex(fs.Arg(0), "/")+1:]', 1)
EOF
mutate "kayıtlı sunucu yerine başkasına bağlanıyor" internal/cli/backuprestore.go ./internal/cli/ 'TestAdminGuardRefusesOtherTarget' <<'EOF'
s = s.replace('err := c.checkServerTarget(fs.Arg(1)); err != nil', 'err := c.checkServerTarget(fs.Arg(1)); err != nil && false', 1)
EOF

echo "== Geri yüklemeden sonra =="
mutate "yeni sürüm duran konteynerin adını alıyor" internal/store/releases.go ./internal/api/ 'TestDeploySkipsReleasesLeftOnTheHost' <<'EOF'
s = s.replace('top = max(top, seq)', 'top = min(top, seq)', 1)
EOF
mutate "sayaç geri gidiyor" internal/store/releases.go ./internal/api/ 'TestDeploySkipsReleasesLeftOnTheHost' <<'EOF'
s = s.replace('WHERE id = ? AND release_seq < ?`, int64(top), appID, int64(top))', 'WHERE id = ?`, int64(top), appID)', 1)
EOF
mutate "konteynerler okunamadan derleniyor" internal/api/deploy.go ./internal/api/ 'TestDeploySkipsReleasesLeftOnTheHost' <<'EOF'
s = s.replace('err := s.skipHostReleases(ctx, appID); err != nil', 'err := s.skipHostReleases(ctx, appID); err != nil && false', 1)
EOF

# Betiğin kendisi ve dosya izinleri gerçek bash ile yalnız Linux'ta sınanır.
if [ "$(uname -s)" = Linux ]; then
echo "== Sunucudaki betik =="
mutate "Kadran kapalı kalıyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRemoteBackupRestoreRealBash' <<'EOF'
s = s.replace("trap 'systemctl start kadrand || true' EXIT", 'trap true EXIT', 1)
EOF
mutate "olmayan yedek için Kadran durduruluyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRemoteBackupRestoreRealBash' <<'EOF'
s = s.replace('[ -f "$d/$1" ] || {', '[ -n "$d/$1" ] || {', 1)
EOF
mutate "bozuk yedekte hata yutuluyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRemoteBackupRestoreRealBash' <<'EOF'
s = s.replace('    echo "nothing was changed: $why" >&2\n    exit 1\n', '    echo "nothing was changed: $why" >&2\n', 1)
EOF
mutate "açılmayan yedekten geri dönülmüyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRemoteBackupRestoreRealBash' <<'EOF'
s = s.replace('if [ -n "$safety" ]; then', 'if [ -z "$safety" ]; then', 1)
EOF
mutate "eski güvenlik kopyası yenisi sanılıyor" internal/bootstrap/backuprestore.go ./internal/bootstrap/ 'TestRemoteBackupRestoreRealBash' <<'EOF'
s = s.replace('[ "$safety" != "$before" ] || safety=\n', '', 1)
EOF
mutate "güvenlik kopyası herkese açık" internal/store/restore.go ./internal/store/ 'TestRestore' <<'EOF'
s = s.replace('os.Chmod(dest, 0o600)', 'os.Chmod(dest, 0o644)', 1)
EOF

else
    echo "Linux değil: sunucudaki betiğin mutantları ölçülmedi"
fi

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
