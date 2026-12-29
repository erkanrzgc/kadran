#!/usr/bin/env bash
# kapsam: internal/guardstatus internal/statusfile internal/bootstrap/guardunit_test.go deploy/systemd/kadran-guard.timer
# Derlenmeyen veya denetimi çalıştırılamayan mutant yakalanmış sayılmaz.
set -euo pipefail
cd "$(dirname "$0")/.."

oku=internal/guardstatus/status.go
betik=deploy/guard/kadran-guard.sh
birim=deploy/systemd/kadran-guard.service
proto=internal/guardstatus/proto.go
kapali=internal/guardstatus/closed.go
yazi=internal/cli/securitystatus.go
kur=internal/bootstrap/goc.sh
if ! go test -count=1 ./internal/guardstatus/ ||
   ! go test -count=1 -run '^TestGetSystemInfoSecurity$' ./internal/api/ ||
   ! go test -count=1 -run '^TestStatusSecurity$' ./internal/cli/ ||
   ! bash scripts/check-goc-sh.sh ||
   ! go test -count=1 -run '^TestGuardUnits$' ./internal/bootstrap/ ||
   ! bash scripts/check-guard-status.sh; then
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
        "$betik") derle=(bash -n "$betik"); olc=(bash scripts/check-guard-status.sh); hata='^HATA:' ;;
        "$kur") derle=(bash -n "$kur"); olc=(bash scripts/check-goc-sh.sh); hata='✗' ;;
        "$birim") paket=./internal/bootstrap/; filtre='^TestGuardUnits$' ;;
        "$proto") paket=./internal/api/; filtre='^TestGetSystemInfoSecurity$' ;;
        "$yazi") paket=./internal/cli/; filtre='^TestStatusSecurity$' ;;
        *) paket=./internal/guardstatus/ ;;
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

mutate "$oku" 'checked < now.Add' 'checked <= now.Add' 'tam 40 dakika eski sayılıyor'
mutate "$oku" 'return Status{Report: Stale}' 'return s' 'eski ölçüm gösteriliyor'
mutate "$oku" 'int64(n) <= limit' 'true' 'gelecek zaman kabul ediliyor'
mutate "$oku" 'int(n) <= prev.Number' 'int(n) < prev.Number' 'yinelenen port kabul ediliyor'
mutate "$oku" 'ParseUint(num, 10, 16)' 'ParseUint(num, 10, 32)' 'port aralığı aşılıyor'
mutate "$kapali" 'checked < now.Add(-freshFor).Unix()' 'false' 'eski kayıttan kapalı port gösteriliyor'
mutate "$kapali" 'len(fields) != 3 || ' 'len(fields) < 3 || ' 'eksik liste tam sanılıyor'
mutate "$proto" 'if c.CheckedUnix == 0 {' 'if false {' 'okunamayan kayıt "kapatılmış port yok" diye gidiyor'
mutate "$birim" 'IPAddressDeny=any' 'IPAddressDeny=localhost' 'dış ağ açılıyor'
mutate "$birim" 'IgnoreSIGPIPE=no' 'IgnoreSIGPIPE=yes' 'okuyucu bütün günlüğü okuyor'
mutate "$betik" 'by (authenticating|invalid) user' 'by (invalid) user' 'var olan hesaba gelen deneme sayılmıyor'
mutate "$betik" 'if (/^Accepted [^ ]+ for /) delete d[k]' 'if (0) delete d[k]' 'başarılı giriş deneme sayılıyor'
mutate "$betik" ' user) /) d[k]=1' ' user) /) d[NR]=1' 'aynı bağlantı iki kez sayılıyor'
mutate "$betik" 'bozuk=1' 'bozuk=0' 'çalışmayan yasak gizleniyor'
mutate "$betik" '$(NF-2)!="Restore" && ' '' 'geri yüklenen yasak yeni sayılıyor'
mutate "$betik" 'now - zaman < 86400' 'now - zaman <= 86400' 'önbellek süresi aşılıyor'
mutate "$betik" 'NR<=40' 'NR<=41' 'port sınırı aşılıyor'
mutate "$betik" '|| ssh=-' '|| ssh=0' 'okunamayan günlük sıfır sayılıyor'
mutate "$proto" 'if n == nil {' 'if n == nil { return new(int32) }; if false {' 'okunamayan sayı sıfır gönderiliyor'
mutate "$proto" 'Broken:  pb.Fail2BanState_FAIL2BAN_STATE_BROKEN' 'Broken:  pb.Fail2BanState_FAIL2BAN_STATE_RUNNING' 'engellemeyen fail2ban çalışıyor gösteriliyor'
mutate "$yazi" 'case s.Updates == nil:' 'case false:' 'okunamayan güncelleme "yok" yazılıyor'
mutate "$yazi" 'if !s.GetPortsKnown() {' 'if false {' 'okunamayan portlar "yok" yazılıyor'
mutate "$yazi" 'proto == "tcp" || proto == "udp"' 'true || proto == ""' 'sunucunun metni terminale gidiyor'
mutate "$betik" '&& 10#$ilk -le $1 ' '' '24 saati kapsamayan günlük tam sayılıyor'
mutate "$betik" 'ban jail \047sshd\047' 'ban jail' 'başka hapsin hatası SSH engelini bozuk gösteriyor'
mutate "$betik" 'bozuk=0; denendi=1' 'denendi=1' 'onarılan fail2ban bozuk kalıyor'
mutate "$betik" '; delete adres[yeni]' '' 'engellenemeyen adres engelli sayılıyor'
mutate "$betik" '/\[sshd\] Found / { etkin=1 }' '' 'günlük dönünce çalışan hapis bilinmiyor'
mutate "$betik" 'for i in 9 8 7 6 5 4 3 2 1' 'for i in 1' 'eski günlükler okunmuyor'
mutate "$betik" 'now - lists <= 3*86400' '1' 'eski listeyle "bekleyen yok" deniyor'
mutate "$betik" ' && ! -x $NFT_BIN' ' && -z $NFT_BIN' 'nft yokken denenmemiş fail2ban engelliyor görünüyor'
mutate "$betik" 'if ($1-gorulen[$3] > 600) nesil[$3]++' '' 'yeniden dağıtılan süreç numarası eski denemeyi siliyor'
mutate "$betik" 'bozuk=0; denendi=0;' 'bozuk=0;' 'önceki sürecin yasağı yenisini kanıtlıyor'
mutate "$kur" 'for z in kadran-guard.service kadran-guard.timer' 'for z in kadran-guard.timer' 'maskeli servis yeniden kuruluyor'
mutate "$kur" '[ "$ilk" -eq 1 ] || return 0' ':' 'kapatılmış okuyucu yükseltmede açılıyor'
