#!/usr/bin/env bash
# Vynk bağının (K-207) testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Sızıntı: değerin argümana, hata metnine, konsola ya da arayüze düşmesi.
#   - Onaydan önce okuma: kutu kapanmadan değerin Vynk'ten istenmesi.
#   - Çift ya da kayıp kayıt; aynı kasa anahtarının sessizce ikinci kez yazılması.
#   - Açılan Vynk'in Kadran'la birlikte ölmesi.
#   - Başka bir dosyanın kurulması; paketin dizin dışına yazması; kurulumun kasaya dokunması.
#
# İki modül ölçülür: kök ve desktop/. Düzenek diğerleriyle aynı: tek eşleşme
# (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: internal/vynk/ internal/vaultcopy/ internal/toolrun/ internal/bootstrap/vaultkey.go
# kapsam: internal/cli/vaultsave.go internal/cli/run.go internal/cli/protect.go
# kapsam: desktop/internal/vynkapp/ desktop/internal/console/secrets.go desktop/internal/bridge/vynk.go desktop/internal/bridge/vynkenv.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/vynk/managed.go desktop/internal/vynkapp/package.go desktop/internal/vynkapp/vynkapp.go
    internal/vynk/vynk.go internal/vaultcopy/vaultcopy.go internal/toolrun/start.go internal/toolrun/toolrun.go
    internal/bootstrap/vaultkey.go internal/cli/vaultsave.go internal/cli/run.go
    desktop/internal/console/secrets.go desktop/internal/bridge/vynk.go desktop/internal/bridge/vynkenv.go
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

VY=./internal/vynk/
CL=./internal/cli/
CO=./desktop/internal/console/
BR=./desktop/internal/bridge/
KU=./desktop/internal/vynkapp/

echo "== Vynk istemcisi =="
mutate "kayıt argümanla gidiyor" internal/vynk/vynk.go $VY 'TestCreateSendsTheValueOnlyOnStdin' <<'EOF'
s = s.replace('input, "create", "--stdin-json")', 'input, "create", "--stdin-json", string(input))', 1)
EOF
mutate "aracın yazdığı metin hataya giriyor" internal/vynk/vynk.go $VY 'TestExitCodes|TestOpenAndStop' <<'EOF'
s = s.replace('\t\tif known := exits[exit.ExitCode()]; known != nil {\n\t\t\treturn nil, known\n\t\t}\n', '\t\tif known := exits[exit.ExitCode()]; known != nil {\n\t\t\treturn nil, errors.Join(known, errors.New(string(res.Diag)))\n\t\t}\n', 1)
EOF
mutate "uzun değer Vynk'te sessizce kesiliyor" internal/vynk/vynk.go $VY 'TestCreateRefusesABadRecord' <<'EOF'
s = s.replace(' || len(value) > limit', ' || limit < 0', 1)
EOF
mutate "eksik cevap tam sayılıyor" internal/vynk/vynk.go $VY 'TestValues$' <<'EOF'
s = s.replace(' || len(got.Values) != len(fields)', '', 1)
s = s.replace('\t\tif _, ok := got.Values[name]; !ok {', '\t\tif false && name == "" {', 1)
EOF
mutate "alan adı kabuğa denetlenmeden gidiyor" internal/vynk/vynk.go $VY 'TestValuesRefusesUnsafeNames' <<'EOF'
s = s.replace('!fieldPattern.MatchString(name) || slices', 'name == "" || slices', 1)
EOF
mutate "onay süresi Vynk'inkinden kısa" internal/vynk/vynk.go $VY 'TestApprovalTimeIsLongerThanVynks' <<'EOF'
s = s.replace('approvalTimeout = 75 * time.Second', 'approvalTimeout = 50 * time.Second', 1)
EOF
mutate "durumunu söyleyemeyen Vynk kapalı sayılıyor" internal/vynk/vynk.go $VY 'TestCurrentState' <<'EOF'
s = s.replace('status.Running == nil {\n\t\treturn StateUnknown', 'status.Running == nil {\n\t\treturn StateStopped', 1)
EOF
mutate "açılan Vynk Kadran'la birlikte ölüyor" internal/toolrun/start.go ./internal/toolrun/ 'TestStartLeavesTheBackgroundProcess' <<'EOF'
s = s.replace('\treturn cmd.Run()', '\t_ = cmd\n\treturn Run(ctx, path, args...).Err', 1)
EOF
mutate "başka süreçteki token araca geçiyor" internal/toolrun/toolrun.go ./internal/toolrun/ 'TestEnvironmentLeavesTokensOut' <<'EOF'
s = s.replace('\t"PATH", "PATHEXT",', '\t"RAILWAY_TOKEN", "PATH", "PATHEXT",', 1)
EOF

echo "== Kasa anahtarı =="
mutate "dosya boyutu sınırsız" internal/bootstrap/vaultkey.go ./internal/bootstrap/ 'TestReadVaultKeyRefusesOtherAnswers|TestCappedBufferHoldsUnderCopy' <<'EOF'
s = s.replace('b.buf.Write(p[:min(room, len(p))])', 'b.buf.Write(p)', 1)
EOF
mutate "sunucunun cevabı hataya giriyor" internal/bootstrap/vaultkey.go ./internal/bootstrap/ 'TestReadVaultKeyRefusesOtherAnswers' <<'EOF'
s = s.replace('errors.New("the server did not return a valid vault key (it must be X25519)")', 'errors.New("not a valid vault key: " + stdout.String())', 1)
EOF
mutate "anahtar ekrana yazılıyor" internal/cli/vaultsave.go $CL 'TestVaultSave$' <<'EOF'
s = s.replace('fmt.Fprintln(c.stdout, "Approve the request in Vynk…")', 'fmt.Fprintln(c.stdout, id.String())', 1)
EOF
mutate "aynı anahtar -again olmadan ikinci kez yazılıyor" internal/cli/vaultsave.go $CL 'TestVaultSave$' <<'EOF'
s = s.replace('if saved && last.PublicKey == public && !again {', 'if saved && last.PublicKey == public && !again && public == "" {', 1)
EOF
mutate "eski anahtarın kaydı yenisini engelliyor" internal/cli/vaultsave.go $CL 'TestVaultSave$' <<'EOF'
s = s.replace('if saved && last.PublicKey == public && !again {', 'if saved && !again {', 1)
EOF
mutate "Vynk yokken anahtar sunucudan okunuyor" internal/cli/vaultsave.go $CL 'TestVaultSaveFailures' <<'EOF'
s = s.replace('if !keeper.Installed() {', 'if !keeper.Installed() && again {', 1)
EOF
mutate "kullanıcı adı ayrı kasa sayılıyor" internal/vaultcopy/vaultcopy.go ./internal/vaultcopy/ 'TestSaveAndLoad' <<'EOF'
s = s.replace('strings.ToLower(host[strings.LastIndex(host, "@")+1:])', 'strings.ToLower(host)', 1)
EOF

echo "== Gizli kart =="
mutate "parola konsola da yazılıyor" internal/cli/run.go $CL 'TestInstallRevealsThePasswordOnlyToTheHook' <<'EOF'
s = s.replace('\t\tc.revealFn(text, r)\n', '\t\tc.revealFn(text, r)\n\t\t_, _ = c.stdout.Write([]byte(text))\n', 1)
EOF
mutate "aynı parola karta iki kez giriyor" desktop/internal/console/secrets.go $CO 'TestRevealGoesToTheCardOnce' <<'EOF'
s = s.replace('if sameRecord(old, rec) {', 'if sameRecord(old, rec) && rec.Type == "" {', 1)
EOF
mutate "hatadan sonraki deneme yazılanı yineliyor" desktop/internal/console/secrets.go $CO 'TestSaveSecretWritesEachRecordOnce' <<'EOF'
s = s.replace('\t\t\tb.stop = nil\n\t\t\tb.mu.Unlock()\n\t\t\treturn err\n', '\t\t\tb.stop = nil\n\t\t\tb.pending = b.seen\n\t\t\tb.mu.Unlock()\n\t\t\treturn err\n', 1)
EOF
mutate "aynı anda iki kaydetme" desktop/internal/console/secrets.go $CO 'TestSaveSecretWhileSaving' <<'EOF'
s = s.replace('\tif b.stop != nil {\n\t\tb.mu.Unlock()\n\t\treturn ErrSecretBusy', '\tif b.stop != nil && run == "" {\n\t\tb.mu.Unlock()\n\t\treturn ErrSecretBusy', 1)
EOF
mutate "kapanan kartın değeri bellekte kalıyor" desktop/internal/console/secrets.go $CO 'TestSaveSecret|TestShutdownDropsSecrets' <<'EOF'
s = s.replace('if run == "" || b.run == run {\n\t\tb.clear()', 'if run == "-" {\n\t\tb.clear()', 1)
EOF

echo "== Köprü =="
mutate "bilinmeyen hatanın metni arayüze gidiyor" desktop/internal/bridge/vynk.go $BR 'TestVynkErrorHidesTheText' <<'EOF'
s = s.replace('\treturn errors.New("vynk:failed")', '\treturn err', 1)
EOF
mutate "değer onaydan önce okunuyor" desktop/internal/bridge/vynkenv.go $BR 'TestVynk' <<'EOF'
s = s.replace('\tshown, err := withEnv(payload, mode, p.Keys, nil)\n', '\tearly, _ := b.deps.Vynk.Values(context.Background(), p.ID, p.Keys)\n\tshown, err := withEnv(payload, mode, p.Keys, early)\n', 1)
EOF
mutate "elle yazılan değer sessizce eziliyor" desktop/internal/bridge/vynkenv.go $BR 'TestVynkSelectionIsChecked' <<'EOF'
s = s.replace('if env.Has(key) {', 'if env.Has(key) && key == "" {', 1)
EOF
mutate "Vynk reddedince uygulama değersiz kuruluyor" desktop/internal/bridge/vynkenv.go $BR 'TestVynkRefusalSendsNothing' <<'EOF'
s = s.replace('\t\tif err != nil {\n\t\t\treturn nil, vynkError(err)\n\t\t}\n\t\tfull', '\t\tif err != nil {\n\t\t\tvalues = nil\n\t\t}\n\t\tfull', 1)
EOF

echo "== Kurulum =="
mutate "özeti tutmayan paket kuruluyor" desktop/internal/vynkapp/package.go $KU 'TestDownloadChecksSizeAndDigest|TestInstallLeavesNothingAfterAFailure' <<'EOF'
s = s.replace(' || hex.EncodeToString(sum.Sum(nil)) != p.SHA256', '', 1).replace('"encoding/hex"\n', '', 1)
EOF
mutate "http'ye yönlendirme izleniyor" desktop/internal/vynkapp/package.go $KU 'TestDownloadRefusesPlainHTTP' <<'EOF'
s = s.replace('req.URL.Scheme != "https" || ', '', 1)
EOF
mutate "güvensiz ad denetlenmiyor" desktop/internal/vynkapp/package.go $KU 'TestUnpackRefusesUnsafeEntries' <<'EOF'
s = s.replace(' || strings.ContainsAny(rel, `\\:`) || path.Clean(rel) != rel || !filepath.IsLocal(filepath.FromSlash(rel))', ' || path.Clean(rel) == ""', 1)
EOF
mutate "paketteki bağ dosya gibi açılıyor" desktop/internal/vynkapp/package.go $KU 'TestUnpackRefusesUnsafeEntries' <<'EOF'
s = s.replace('!ok || !f.Mode().IsRegular()', '!ok', 1)
EOF
mutate "açılan boyut sınırsız" desktop/internal/vynkapp/package.go $KU 'TestUnpackStopsAtTheLimit' <<'EOF'
s = s.replace('if err != nil || n > left {', 'if err != nil {', 1)
EOF
mutate "kullanıcının kendi Vynk'inin yanına ikincisi kuruluyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestInstallKeepsTheUsersOwnCopy' <<'EOF'
s = s.replace('case vynk.Current(a.root) != "" || a.ctl.OnPath():', 'case vynk.Current(a.root) != "":', 1)
EOF
mutate "açılmayan yeni sürüm kalıyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestUpdateGoesBackWhenTheNewOneDoesNotStart' <<'EOF'
s = s.replace('if running && a.ctl.Open(ctx) != nil {', 'if running && a.ctl.Open(ctx) != nil && old == "" {', 1)
EOF
mutate "durmayan Vynk'in dosyaları değiştiriliyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestVynkThatDoesNotStopIsLeftAlone' <<'EOF'
s = s.replace('\t\treturn false, ErrInUse', '\t\treturn true, nil', 1)
EOF
mutate "Kadran'ın yazmadığı dosya siliniyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestInstallAndRemove' <<'EOF'
s = s.replace('if name == keep || !strings.HasPrefix(name, tempPrefix) && !vynk.VersionPattern.MatchString(name) {', 'if name == keep || name == "current" {', 1)
EOF
mutate "çalışmayan paket kullanıma giriyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestInstallLeavesNothingAfterAFailure' <<'EOF'
s = s.replace('a.pkg.Version); err != nil {\n\t\treturn ErrPackage', 'a.pkg.Version); err != nil && a.root == "" {\n\t\treturn ErrPackage', 1)
EOF
mutate "yeni sürüme eskisi öneriliyor" desktop/internal/vynkapp/vynkapp.go $KU 'TestOlder|TestUpdate$' <<'EOF'
s = s.replace('\t\tif m != n {\n\t\t\treturn m < n', '\t\tif m != n {\n\t\t\treturn x[i] < y[i]', 1)
EOF
mutate "sürüm kaydındaki yol denetlenmiyor" internal/vynk/managed.go $VY 'TestCurrentVersion' <<'EOF'
s = s.replace('\tif !VersionPattern.MatchString(version) {\n\t\treturn ErrFailed', '\tif version == "-" {\n\t\treturn ErrFailed', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
