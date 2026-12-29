#!/usr/bin/env bash
# Linux'ta sahte sunucuyla. Go overlay sayesinde çalışma ağacına yazılmaz.
set -euo pipefail
cd "$(dirname "$0")/.."
[[ $(uname -s) == Linux ]] || { echo "Linux gerekli"; exit 1; }
tmp=$(mktemp -d)
trap 'rm -f "$tmp/security.go" "$tmp/overlay.json"; rmdir "$tmp"' EXIT
pkgs=(./internal/bootstrap/ ./internal/cli/)
if ! go test -count=1 -run '^TestSecurity' "${pkgs[@]}"; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi
fail=0

# Tek eşleşme, uzak betikte sözdizimi ve Go derlemesi zorunlu.
mutate() {
    local name=$1
    python3 - "$tmp" "$2" "$3" <<'PY'
import json, pathlib, subprocess, sys
tmp, old, new = sys.argv[1:]
src = pathlib.Path("internal/bootstrap/security.go").resolve()
dst = pathlib.Path(tmp, "security.go").resolve()
s = src.read_text(encoding="utf-8")
n = s.count(old)
if n != 1 or old == new:
    sys.exit(f"REPLACE {n} KEZ ESLESTI (1 olmali): {old!r}")
s = s.replace(old, new)
script = s.split("const remoteSecurity = `", 1)[1].split("`", 1)[0]
if subprocess.run(["bash", "-n"], input=script.encode()).returncode:
    sys.exit(f"!! MUTANT DERLENMEDI: {old!r}")
dst.write_text(s, encoding="utf-8")
dst.with_name("overlay.json").write_text(json.dumps({"Replace": {str(src): str(dst)}}))
PY
    local opts=(-count=1 -overlay="$tmp/overlay.json")
    if ! go test "${opts[@]}" -run '^$' "${pkgs[@]}"; then
        echo "!! MUTANT DERLENMEDI: $name"
        exit 1
    fi
    local sonuc
    if sonuc=$(go test "${opts[@]}" -run '^TestSecurity' "${pkgs[@]}" 2>&1); then
        echo "YAKALANMADI: $name"
        fail=1
    elif ! grep -q '^--- FAIL: Test' <<<"$sonuc"; then
        echo "!! Test hatası doğrulanamadı: $name"
        echo "$sonuc"
        exit 1
    else
        echo "yakalandı: $name"
    fi
}
mutate "zone kabulü" 'err != nil || ip.Zone() != ""' 'err != nil'
mutate "kanonik biçim yok" 'args = append(args, ip.String())' 'args = append(args, value)'
mutate "kilit yok" 'flock -w 90 9' 'true'
mutate "operatör ayarı eziliyor" 'if grep -Eiq' 'if false && grep -Eiq'
mutate "sshd portu sabit" 'port = %s\n' 'port = 22%s\n'
mutate "hayali yasak" '(( i<6 )) || die' 'true || die'
mutate "kural silinmeden başarı" '&& ! in_rules "$1"' '&& true'
mutate "önceki dosya geri gelmiyor" 'mv -f "$backup" "$jail"' 'true'
mutate "yönetici yasaklı kaldı" 'if blocked "$peer"' 'if false'
mutate "kaldırma planı onaylandı" 'if grep -Eq' 'if false && grep -Eq'
mutate "needrestart otomatik" "NEEDRESTART_MODE=l'" "NEEDRESTART_MODE=a'"
mutate "gerçek yükseltme paket kaldırabilir" '3000 -y --no-remove' '3000 -y'
mutate "eski guard ölçümü" 'systemctl restart kadran-guard.service' 'systemctl start kadran-guard.service'
mutate "listelemede guard yenilenmiyor" 'else updates plan; fi' 'else updates plan; reboot_status; exit 0; fi'
exit "$fail"
