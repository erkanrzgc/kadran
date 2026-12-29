#!/usr/bin/env bash
# Uygulama diski yedeği, geri yükleme ve mağaza yükseltmesi (K-197).
# kapsam: internal/appbackup internal/appbackup/job internal/store internal/api internal/cli
set -euo pipefail
cd "$(dirname "$0")/.."

testler='Backup|AlwaysRestart|UnhealthyRestore|Capacity|DailyState|Owners|RoundTripAndUndo|RejectEscapes|OnlyPublishComplete|UpgradeRecovers|DailyAlarm|RestoreNeeds|UpgradeUses'

# deneme <paket> [go test seçeneği]…
deneme() { go test -count=1 "${@:2}" "$1"; }

for p in ./internal/appbackup/ ./internal/appbackup/job/ ./internal/store/ ./internal/api/ ./internal/cli/; do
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

echo "== Uygulama yedeği (K-197) =="
mutate internal/appbackup/operation.go 'err = errors.Join(err, step(repair, "start"))' 'err = errors.Join(err)' 'yarım işten sonra uygulama açılmıyor'
mutate internal/appbackup/operation.go 'step(repair, "undo")' 'step(repair, "clean")' 'sağlıksız yüklemede eski veri geri konmuyor'
mutate internal/appbackup/operation.go 'free-used >= 512<<20' 'free-used >= 0' 'boş alan payı yok'
mutate internal/appbackup/operation.go 'at = at.Add(time.Second)' 'at = at.Add(4*time.Second)' 'ilk boş saniye atlanıyor'
mutate internal/appbackup/nightly.go 'now.Sub(last) > 26*time.Hour' 'now.Sub(last) >= 26*time.Hour' 'alarm erken veriliyor'
mutate internal/appbackup/nightly.go 'if changed.After(last) {' 'if false {' 'gece yedeği açılır açılmaz alarm çalıyor'
mutate internal/appbackup/nightly.go 'if attempt.After(last) {' 'if false {' 'başarısız gece yedeği duyurulmuyor'
mutate internal/appbackup/operation.go 'total *= 2' 'total *= 1' 'geri yükleme diski dolduruyor'
mutate internal/appbackup/job/archive.go '"*.partial"' '"*.yok"' 'kesilen yedeğin artığı diskte kalıyor'
mutate internal/appbackup/job.go 'fields[0] != token' 'fields[0] == ""' 'başka işin kanıtı geçiyor'
mutate internal/appbackup/job.go 'len(vols) >= 16' 'len(vols) > 16' 'yedek diski sığmıyor'
mutate internal/appbackup/job/archive.go 'tmp := dst + ".partial"' 'tmp := dst' 'yarım arşiv asıl adla görünüyor'
mutate internal/appbackup/job/archive.go 'if info.Mode()&(os.ModeSocket|os.ModeNamedPipe) != 0 {' 'if false {' 'diskteki yuva yedeği durduruyor'
mutate internal/appbackup/job/archive.go 'if hex.EncodeToString(sum.Sum(nil)) != j.SHA256 {' 'if false {' 'bozuk arşiv yükleniyor'
mutate internal/store/appbackup.go 'limit := 7' 'limit := 6' 'elle ve gece alınan yedekler erken siliniyor'
mutate internal/api/parts.go 'strings.HasPrefix(name, "kadran-backup")' 'strings.HasPrefix(name, "-yok")' 'parça yedek imajının adını alıyor'
mutate internal/cli/appupgrade.go 'delete(settings.App, key)' '_ = key' 'var olan değişkenler eziliyor'
mutate internal/cli/appupgrade.go 'c.restoreApp(repair, rpc, id, backup.Name)' 'error(nil)' 'yükseltme başarısız ama yedek geri yüklenmiyor'
mutate internal/api/appdelete.go 'disks[name] = true' 'delete(disks, name)' 'silinen uygulamanın yedekleri söylenmiyor'
mutate internal/appbackup/job.go 'if len(all) > 0 {' 'if false {' 'işler aynı imaj etiketini paylaşıyor: uygulama kapalıyken derleniyor'
