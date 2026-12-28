#!/usr/bin/env bash
# K-185: eski ya da bozuk satır çalışıyor görünmemeli, gizli istem masaüstüne
# gizli diye gitmeli. Linux'ta bağ ve
# FIFO korumalarını da ölçer. Her mutant kendi alt kabuğunda geri alınır.
set -euo pipefail
cd "$(dirname "$0")/.."

testler='^(TestRead(|MissingAndDirectory|SpecialFiles)|TestGetSystemInfoNotify|TestStatusNotify.*|TestStatusOldServer|TestSecretPromptIsMarkedHidden)$'
if ! go test -count=1 -run "$testler" ./internal/notifystatus/ ./internal/api/ ./internal/cli/; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi

# mutate <dosya> <aranan> <yerine> <ad>
mutate() (
    hedef="$1"
    paket="./$(dirname "$hedef")/"
    if [[ "$hedef" == internal/statusfile/* ]]; then paket=./internal/notifystatus/; fi
    # Sidecar'ın status JSON sözleşmesini CLI testi de kullanır.
    if [[ "$hedef" == internal/sidecar/dispatcher.go ]]; then paket=./internal/cli/; fi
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
    if ! go test -count=1 -run '^$' "$paket"; then
        echo "!! MUTANT DERLENMİYOR: $4"
        exit 1
    fi
    if sonuc=$(go test -count=1 -run "$testler" "$paket" 2>&1); then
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

oku=internal/notifystatus/status.go
ac=internal/statusfile/open_unix.go
mutate "$oku" 'result.Channels = nil' '' 'eski kanallar gösteriliyor'
mutate "$oku" 'checked < now.Add' 'checked <= now.Add' 'tam beş dakika eski sayılıyor'
mutate "$oku" 'int64(n) <= limit' 'true' 'gelecek zaman kabul ediliyor'
mutate "$oku" '|| seen[name]' '' 'tekrarlı kanal kabul ediliyor'
mutate "$oku" '!known || !valid' 'known && !valid' 'bilinmeyen durum kabul ediliyor'
mutate "$ac" 'syscall.O_NOFOLLOW|' '' 'simgesel bağ izleniyor'
mutate "$ac" 'syscall.O_NONBLOCK|' '' 'FIFO yazıcı bekliyor'
mutate internal/api/server.go 'notifystatus.Read(s.notifyStatusPath,' 'notifystatus.Read("",' 'durum yolu kayboluyor'
mutate internal/cli/status.go 'row(name, text)' 'row(name + ch.GetName(), text)' 'kanal adı ham yazılıyor'
mutate internal/sidecar/dispatcher.go 'delete(fields, "notify")' '' 'eski sunucuya notify ekleniyor'
mutate internal/cli/secretprompt.go 'c.ask(label, HiddenPrompt)' 'c.ask(label, ": ")' 'gizli istem masaüstünde açık yazılıyor'
