#!/usr/bin/env bash
# Agents sayfasının, MCP'nin değiştiren araçlarının (K-208) ve kurulumun koyduğu komutun (K-212) testleri
# GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - İzinsiz iş: kapalı izinle ya da seçilmemiş uygulamada dağıtma, geri alma, yedek.
#   - Okunamayan izin dosyasının izin sayılması; kapatılan iznin açık oturumda sürmesi.
#   - Masaüstünün yerel onay göstermeden izin genişletmesi.
#   - Kayda geçmeyen iş; başarısız dağıtımın başarı diye bildirilmesi.
#
# İki modül ölçülür: kök ve desktop/. Düzenek mutate-vynk.sh ile aynı.
#
# kapsam: internal/agents/ internal/mcp/ internal/cli/mcp.go internal/cli/mcpwrite.go
# kapsam: desktop/internal/bridge/agents.go desktop/internal/confirm/agents.go
# kapsam: internal/cli/path.go desktop/internal/packed/
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/agents/agents.go internal/agents/log.go internal/mcp/server.go internal/cli/mcpwrite.go
    desktop/internal/bridge/agents.go desktop/internal/confirm/agents.go
    internal/cli/path.go desktop/internal/packed/packed.go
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

AG=./internal/agents/
CL=./internal/cli/
BR=./desktop/internal/bridge/

echo "== İzin dosyası =="
mutate "dosya yokken dağıtmaya izin var" internal/agents/agents.go $AG 'TestMissingFileAllowsOnlyReading' <<'EOF'
s = s.replace('return Permissions{Read: true}, nil', 'return Permissions{Read: true, Deploy: true}, nil', 1)
EOF
mutate "uygulama listesi denetlenmiyor" internal/agents/agents.go $AG 'TestWritesStayInsideTheChosenApps' <<'EOF'
s = s.replace('(action == Deploy || action == Rollback) && !slices', 'action == Deploy && !slices', 1)
EOF
mutate "bozuk dosyada okuma açık kalıyor" internal/agents/agents.go $AG 'TestUnreadableFileAllowsNothing' <<'EOF'
s = s.replace('dec.Decode(&body) != nil || body.Target != canonical(target) || !body.Permissions.valid() {\n\t\treturn Permissions{}, ErrDamaged', 'dec.Decode(&body) != nil || body.Target != canonical(target) || !body.Permissions.valid() {\n\t\treturn Permissions{Read: true}, ErrDamaged', 1)
EOF
mutate "başka sunucunun izni geçiyor" internal/agents/agents.go $AG 'TestUnreadableFileAllowsNothing' <<'EOF'
s = s.replace('body.Target != canonical(target) || ', '', 1)
EOF
mutate "başka yazılan adres izni atlıyor" internal/agents/agents.go $AG 'TestOtherSpellingsShareThePermissions' <<'EOF'
s = s.replace('sha256.Sum256([]byte(canonical(target)))', 'sha256.Sum256([]byte(target))', 1)
EOF
mutate "bilinmeyen izin adı yutuluyor" internal/agents/agents.go $AG 'TestUnreadableFileAllowsNothing' <<'EOF'
s = s.replace('\tdec.DisallowUnknownFields()\n', '', 1)
EOF
mutate "yeni sürümün dosyası eziliyor" internal/agents/agents.go $AG 'TestUnreadableFileAllowsNothing' <<'EOF'
s = s.replace('err != nil && !errors.Is(err, ErrDamaged) {', 'err != nil && !errors.Is(err, ErrDamaged) && !errors.Is(err, ErrNewer) {', 1)
EOF

echo "== İş kaydı =="
mutate "biten iş ayrı satır oluyor" internal/agents/log.go $AG 'TestRecentShowsTheLastStateOfEachWork' <<'EOF'
s = s.replace('\t\t\t\tlist[i].Outcome = e.Outcome\n\t\t\t\tcontinue\n', '\t\t\t\tlist[i].Outcome = e.Outcome\n', 1)
EOF
mutate "kayıt sınırsız büyüyor" internal/agents/log.go $AG 'TestLogStaysSmall' <<'EOF'
s = s.replace('info.Size() >= maxLog', 'info.Size() >= 100*maxLog', 1)
EOF
mutate "okumalar değişikliği kayıttan düşürüyor" internal/agents/log.go $AG 'TestReadsDoNotPushOutChanges' <<'EOF'
s = s.replace('\tif e.Change {\n\t\tpath = s.changes(target)\n\t}\n', '', 1)
EOF
mutate "değişiklik okuma kaydına yazılıyor" internal/cli/mcpwrite.go $CL 'TestUnrecordedWorkIsNotDone' <<'EOF'
s = s.replace('\t\te.Change = true\n', '', 1)
EOF
mutate "agent'ın adı temizlenmeden yazılıyor" internal/agents/log.go $AG 'TestAgentNameIsCleaned' <<'EOF'
s = s.replace('e.Agent = cleanName(e.Agent)', '_ = cleanName', 1)
EOF

echo "== MCP araçları =="
mutate "izinsiz dağıtılıyor" internal/cli/mcpwrite.go $CL 'TestAgentCannotWriteWithoutPermission' <<'EOF'
s = s.replace('if err := s.permit(action, e.App); err != nil {', 'if err := s.permit(agents.Read, e.App); err != nil {', 1)
EOF
mutate "okuma izni denetlenmiyor" internal/cli/mcpwrite.go $CL 'TestDamagedPermissionsStopEveryTool' <<'EOF'
s = s.replace('if err := s.permit(agents.Read, e.App); err != nil {', 'if err := s.permit(agents.Read, e.App); err != nil && e.App == "-" {', 1)
EOF
mutate "kaydedilemeyen iş yapılıyor" internal/cli/mcpwrite.go $CL 'TestUnrecordedWorkIsNotDone' <<'EOF'
s = s.replace('if s.record(e, agents.Started) != nil {', 'if s.record(e, agents.Started) != nil && e.App == "-" {', 1)
EOF
mutate "iki iş aynı anda sürüyor" internal/cli/mcpwrite.go $CL 'TestLongDeployContinuesInTheBackground' <<'EOF'
s = s.replace('if s.job != nil && s.job.running() {', 'if s.job != nil && s.job.running() && e.App == "-" {', 1)
EOF
mutate "sonucu gelmeyen dağıtım başarı sayılıyor" internal/cli/mcpwrite.go $CL 'TestDeployFailuresAreReported' <<'EOF'
s = s.replace('if live == "" {', 'if live == "-" {', 1)
EOF
mutate "sunucunun hatası olduğu gibi gidiyor" internal/cli/mcpwrite.go $CL 'TestConnectionFailureHidesTheAddress' <<'EOF'
s = s.replace('return "", errors.New("could not connect to the server; the terminal command `kadran status` shows why")', 'return "", err', 1)
EOF
mutate "dağıtma zararsız diye duyuruluyor" internal/cli/mcpwrite.go $CL 'TestAgentToolsSayWhatTheyChange' <<'EOF'
s = s.replace('Title: "Deploy an app", Effect: mcp.Changes,', 'Title: "Deploy an app",', 1)
EOF
mutate "değiştiren araç salt okur görünüyor" internal/mcp/server.go ./internal/mcp/ 'TestToolsAnnounceWhatTheyChange' <<'EOF'
s = s.replace('"readOnlyHint": tool.Effect == Reads', '"readOnlyHint": true', 1)
EOF

echo "== Masaüstü =="
mutate "izin onaysız genişliyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('if widens(now, next) &&', 'if false && widens(now, next) &&', 1)
EOF
mutate "vazgeçilen izin kaydediliyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('\t\tif !ok {\n\t\t\treturn Cancelled{Cancelled: true}, nil\n\t\t}\n\t}\n\tif err := store', '\t\t_ = ok\n\t}\n\tif err := store', 1)
EOF
mutate "yeni uygulama sorulmadan ekleniyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('next.Allows(action, app) == nil && now.Allows(action, app) != nil', 'next.Allows(action, app) == nil && now.Allows(action, app) != nil && !now.Deploy', 1)
EOF
mutate "yedek izni sorulmadan açılıyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace(' || next.Backup && !now.Backup', '', 1)
EOF
mutate "uygulamasız açılan izin sorulmuyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('return next.Deploy && !now.Deploy || next.Rollback && !now.Rollback', 'return false', 1)
EOF
mutate "bilinmeyen izin kabul ediliyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('\tdec.DisallowUnknownFields()\n', '', 1)
EOF
mutate "bozuk dosya sorunsuz görünüyor" desktop/internal/bridge/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('state.Problem = "damaged"', 'state.Problem = ""', 1)
EOF
mutate "onay kutusu uygulamaları yazmıyor" desktop/internal/confirm/agents.go $BR 'TestWhichAgentChangesAsk|TestAgentAccessGrowsOnlyWithConfirmation|TestAgentPermissionsRejectBadInput|TestAgentStateShowsWorkAndProblems' <<'EOF'
s = s.replace('t("Apps it can change: ", "Değiştirebildiği uygulamalar: ")+apps', 't("Apps it can change: ", "Değiştirebildiği uygulamalar: ")+apps[:0]', 1)
EOF
mutate "Path'teki dizin ikinci kez ekleniyor" internal/cli/path.go ./internal/cli/ 'TestPathEdit' <<'EOF'
s = s.replace('\t\t\treturn raw, false\n', '\t\t\tbreak\n', 1)
EOF
mutate "Path'ten başka girdi de siliniyor" internal/cli/path.go ./internal/cli/ 'TestPathEdit' <<'EOF'
s = s.replace('strings.EqualFold(strings.TrimRight(expand(item), `\\`), strings.TrimRight(dir, `\\`))', 'strings.HasPrefix(strings.ToLower(item), strings.ToLower(dir))', 1)
EOF
mutate "Path'teki değişken açılmıyor" internal/cli/path.go ./internal/cli/ 'TestPathEdit' <<'EOF'
s = s.replace('expand(item)', 'item', 1)
EOF
mutate "kurulumun komutu göreli yolda aranıyor" desktop/internal/bridge/agents.go $BR 'TestSetupCommand' <<'EOF'
s = s.replace('!filepath.IsAbs(path) || ', '', 1)
EOF
mutate "sıkıştırılmış dosyanın boyu yanlış" desktop/internal/packed/packed.go ./desktop/internal/packed/ 'TestFS' <<'EOF'
s = s.replace('size: int64(len(body))', 'size: info.Size()', 1)
EOF
mutate "bozuk arayüz dosyası yok sayılıyor" desktop/internal/packed/packed.go ./desktop/internal/packed/ 'TestFS' <<'EOF'
s = s.replace('\t\treturn nil, fmt.Errorf("%s: %w", name, err)\n\t}\n\tbody', '\t\treturn nil, fs.ErrNotExist\n\t}\n\tbody', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
