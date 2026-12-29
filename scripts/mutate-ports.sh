#!/usr/bin/env bash
# kapsam: internal/cli/security.go internal/cli/commands.go internal/bootstrap/ports_test.go internal/bootstrap/install.sh
# Derlenmeyen veya kendi testi dışında düşen mutant yakalanmış sayılmaz.
set -euo pipefail
cd "$(dirname "$0")/.."
betik=deploy/ports/kadran-ports.sh
birim=deploy/systemd/kadran-ports.service
zaman=deploy/systemd/kadran-ports.timer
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
mutate "$birim" 'Type=oneshot' $'Type=oneshot\nRemainAfterExit=yes' 'ikinci onarım çalışmıyor'
mutate "$birim" 'kadran-ports kadran-ports-status' 'kadran-ports' 'durum dizini salt okunur'
mutate "$zaman" 'OnBootSec=0' 'OnBootSec=3min' 'açılışta engel gecikiyor'
mutate "$zaman" 'OnUnitActiveSec=15min' 'OnUnitActiveSec=1h' 'onarım süresi uzuyor'
mutate "$kur" 'if [ "$ilk" -eq 1 ]; then' 'if true; then' 'kapatılmış birim yeniden açılıyor'
mutate "$kur" 'enable --now kadran-ports.timer' 'enable kadran-ports.timer' 'ilk kurulumda zamanlayıcı başlamıyor'
mutate "$kur" 'for z in kadran-ports.service kadran-ports.timer' 'for z in kadran-ports.service' 'zamanlayıcı maskesi eziliyor'
mutate "$kur" '[ ! -s "$f" ]; }; then' 'false; }; then' 'boş dosya maskesi eziliyor'
mutate "$betik" '$port == 443' '$port == 444' 'HTTPS korunmuyor'
mutate "$betik" 'case "${key,,}"' 'case "$key"' 'sshd anahtarları büyük harfte kaçıyor'
mutate "$betik" 'protect "${addr##*:}" ;;' ': ;;' 'ListenAddress atlandı'
mutate "$betik" ' [sshd.socket]=1' '' 'sshd.socket atlandı'
mutate "$betik" 'die "cannot list systemd sockets"' 'units=' 'soket listesi okunmadan kapatılıyor'
mutate "$betik" '== *sshd* ]] || continue' '== *sshd* ]] || true' 'Cockpit korunuyor'
mutate "$betik" 'read -ra triggers' 'read -ra ignored' 'özel hizmet adı atlandı'
mutate "$betik" '${unit%.socket}@.service' '${unit%.socket}.service' 'Accept=yes şablonu okunmuyor'
mutate "$betik" 'openvpn|tailscaled' 'tailscaled' 'VPN süreci korunmuyor'
mutate "$betik" 'if [[ $proto == udp ]]; then vpn' 'if false; then vpn' 'sahipsiz UDP korunmuyor'
mutate "$betik" 'if [[ $1 != boot ]]; then' 'if true; then' 'kısıtlı birim sahipsiz UDP kaydını atlıyor'
mutate "$betik" 'check_close "$proto" "$port"' ':' 'onay sırasında koruma tekrar denetlenmiyor'
mutate "$betik" 'element delete "$key"' 'element add "$key"' 'korunan canlı engel kalıyor'
mutate "$betik" '    write_status' '    discover "$action"; write_status' 'uygulamadan sonra tekrar keşif yapılıyor'
mutate "$betik" $'    snapshot\n    stamp=' '    stamp=' 'durum eski tablodan yazılıyor'
mutate "$betik" '${live[$key]-} == fixed' '-n ${live[$key]-}' 'geçici engel durum kaydına giriyor'
mutate "$betik" 'NR <= 64' 'NR <= 65' 'durumda 64 sınırı aşılıyor'
mutate "$betik" 'NR > 64' 'NR >= 64' 'tam 64 öğede fazlası var deniyor'
mutate "$betik" '$id == "$1"' '-n $id' 'yanlış kimlik kabul edildi'
mutate "$betik" '-lt $expires' '-gt 0' 'eski onay geçerli'
mutate "$betik" '== timed ]] || die' '!= fixed ]] || die' 'kaybolan öğe kalıcı oluyor'
mutate "$betik" 'element delete "$1"' 'element add "$1"' 'süreli öğe silinmiyor'
mutate "$betik" '[[ -n $onceki ]] || unset' 'true || unset' 'çekirdek hatasında port listede kalıyor'
mutate "$betik" '[[ $yer == local ]] ||' 'false ||' 'yalnız loopback dinleyen port açık görünüyor'
mutate "$betik" 'ct status dnat ' '' 'yönlendirilen çıkış da engelleniyor'
