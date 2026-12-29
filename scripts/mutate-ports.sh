#!/usr/bin/env bash
# kapsam: internal/cli/security.go internal/cli/commands.go internal/bootstrap/ports_test.go internal/bootstrap/install.sh
# Derlenmeyen veya kendi testi dışında düşen mutant yakalanmış sayılmaz.
set -euo pipefail
cd "$(dirname "$0")/.."
betik=deploy/ports/kadran-ports.sh
birim=deploy/systemd/kadran-ports.service
istemci=internal/bootstrap/ports.go
ssh=internal/bootstrap/bootstrap.go
kur=internal/bootstrap/goc.sh
if ! go test -count=1 -run '^TestPorts' ./internal/bootstrap/ ||
   ! bash scripts/check-goc-sh.sh ||
   ! bash scripts/check-ports.sh; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi

mutate() (
    hedef=$1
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
    hata='^--- FAIL: Test'
    filtre='.'
    case $hedef in
        "$betik") derle=(bash -n "$betik"); olc=(bash scripts/check-ports.sh); hata='^HATA:' ;;
        "$kur") derle=(bash -n "$kur"); olc=(bash scripts/check-goc-sh.sh); hata='✗' ;;
        *) paket=./internal/bootstrap/; filtre='^TestPorts' ;;
    esac
    if [[ $hedef != *.sh ]]; then
        derle=(go test -count=1 -run '^$' "$paket")
        olc=(go test -count=1 -run "$filtre" "$paket")
    fi
    if ! "${derle[@]}"; then
        echo "!! MUTANT DERLENMİYOR: $4"
        exit 1
    fi
    if sonuc=$("${olc[@]}" 2>&1); then
        echo "  KIRMIZI OLMADI: $4"
        exit 1
    fi
    if ! grep -q "$hata" <<< "$sonuc"; then
        echo "!! Test hatası doğrulanamadı: $4"
        exit 1
    fi
    echo "  yakalandı: $4"
)

mutate "$ssh" 'ControlPath=none' 'ControlPath=default' 'ikinci bağlantı eski soketi kullanıyor'
mutate "$istemci" 'if !holdID.MatchString(id)' 'if false && !holdID.MatchString(id)' 'geçersiz kimlik onaylanıyor'
mutate "$birim" 'CapabilityBoundingSet=CAP_NET_ADMIN' 'CapabilityBoundingSet=CAP_NET_ADMIN CAP_SYS_ADMIN' 'aşırı yetki'
mutate "$kur" 'if [ "$ilk" -eq 1 ]; then' 'if true; then' 'kapatılmış birim yeniden açılıyor'
mutate "$betik" '$1 == 443' '$1 == 444' 'HTTPS korunmuyor'
mutate "$betik" 'protect "${addr##*:}" ;;' ': ;;' 'ListenAddress atlandı'
mutate "$betik" 'ssh.socket sshd.socket' 'ssh.socket' 'sshd.socket atlandı'
mutate "$betik" 'protected "$port" && die' 'false && die' 'onay sırasında SSH tekrar denetlenmiyor'
mutate "$betik" '$id == "$1"' '-n $id' 'yanlış kimlik kabul edildi'
mutate "$betik" '-lt $expires' '-gt 0' 'eski onay geçerli'
mutate "$betik" '== timed ]] || die' '!= fixed ]] || die' 'kaybolan öğe kalıcı oluyor'
mutate "$betik" 'element delete "$1"' 'element add "$1"' 'süreli öğe silinmiyor'
mutate "$betik" '[[ -n $onceki ]] || unset' 'true || unset' 'çekirdek hatasında port listede kalıyor'
mutate "$betik" '[[ $yer == local ]] ||' 'false ||' 'yalnız loopback dinleyen port açık görünüyor'
mutate "$betik" 'ct status dnat ' '' 'yönlendirilen çıkış da engelleniyor'
