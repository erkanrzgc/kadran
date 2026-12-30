#!/usr/bin/env bash
# Dockerfile'sız kurulumun (K-209) testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Depodaki bir adın ya da kullanıcının komutunun Dockerfile'a satır eklemesi.
#   - Başka uygulamanın hazırlığının kullanılması ya da imajda kalması.
#   - kadran-git'in döndürdüğü yolun denetlenmeden derlenmesi.
#   - Eski sunucuda "kaydedildi" denmesi; komutun günlüğe ya da çıktıya yazılması.
#   - Kapanış sinyalinin uygulamaya ulaşmaması.
#
# İki modül ölçülür: kök ve desktop/. Düzenek diğerleriyle aynı: tek eşleşme
# (K-127), yeşil taban, derleme kapısı (K-096).
#
# kapsam: internal/autobuild/ cmd/kadran-git/builds.go internal/api/autobuild.go internal/cli/build.go
# kapsam: internal/gitref/inspect.go internal/sidecar/build.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/autobuild/autobuild.go internal/autobuild/node.go internal/autobuild/python.go internal/autobuild/archive.go
    cmd/kadran-git/builds.go internal/api/autobuild.go internal/api/deploycommand.go internal/cli/build.go internal/cli/mcp.go
    internal/preview/loop.go internal/preview/plan.go internal/sidecar/build.go internal/github/service.go
    desktop/internal/guard/payload.go desktop/internal/confirm/box.go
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


echo "== Şablonlar =="
mutate "komuttaki satır sonu Dockerfile'a geçiyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDetectExplainsWhatItCannotBuild' <<'EOF'
s = s.replace(' || strings.ContainsFunc(s, unicode.IsControl)', '', 1).replace('\t\"unicode\"\n', '', 1)
EOF
mutate "derleme argümanının adı denetlenmiyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDetectExplainsWhatItCannotBuild' <<'EOF'
s = s.replace('if !argPattern.MatchString(name) {', 'if !argPattern.MatchString("A") {', 1)
EOF
mutate "komut sinyali iletmeyen kabukta açılıyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDockerfilesFitTheExecutor' <<'EOF'
s = s.replace('[]string{"bash", "-c", command}', '[]string{"sh", "-c", command}', 1)
EOF
mutate "npm betiği sinyali iletmeyen kabukta" internal/autobuild/node.go ./internal/autobuild/ 'TestDockerfilesFitTheExecutor' <<'EOF'
s = s.replace(' npm_config_script_shell=/bin/bash', '', 1)
EOF
mutate "öbür uygulamanın dosyası Node imajında kalıyor" internal/autobuild/node.go ./internal/autobuild/ 'TestDockerfilesFitTheExecutor' <<'EOF'
s = s.replace('RUN rm -rf " + Dir + "\\n"', '" + ""', 1)
EOF
mutate "öbür uygulamanın dosyası Python imajında kalıyor" internal/autobuild/python.go ./internal/autobuild/ 'TestDockerfilesFitTheExecutor' <<'EOF'
s = s.replace('RUN rm -rf .kadran && chown', 'RUN chown', 1)
EOF
mutate "seçilen tür depodaki Dockerfile'a yeniliyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDetectPicksTheKind' <<'EOF'
s = s.replace('if kind == "" {', 'if kind == "" || f.has("Dockerfile") {', 1)
EOF
mutate "PHP deposu site sanılıyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDetectExplainsWhatItCannotBuild' <<'EOF'
s = s.replace('case f.has("composer.json"):', 'case f.has("composer.lock"):', 1)
EOF
mutate "uygulamanın portu imaja yazılmıyor" internal/autobuild/autobuild.go ./internal/autobuild/ 'TestDockerfilesFitTheExecutor' <<'EOF'
s = s.replace('uint64(o.Port)', 'uint64(8080)', 1)
EOF

echo "== Arşiv =="
mutate "bağ taşıyan arşiv kabul ediliyor" internal/autobuild/archive.go ./internal/autobuild/ 'TestArchive|TestRead|TestInspect|TestInject|TestOwn|Refus' <<'EOF'
s = s.replace('if err == nil && p.Dockerfile != "" && flaw != nil {', 'if err == nil && p.Dockerfile == "-" && flaw != nil {', 1)
EOF
mutate "kendi Dockerfile'ı olan depo bağ yüzünden reddediliyor" internal/autobuild/archive.go ./internal/autobuild/ 'TestOwnDockerfileIgnoresArchiveFlaws' <<'EOF'
s = s.replace('err == nil && p.Dockerfile != "" && flaw', 'err == nil && flaw', 1)
EOF
mutate "deponun kendi .kadran dizini geçiyor" internal/autobuild/archive.go ./internal/autobuild/ '.' <<'EOF'
s = s.replace('if name == Dir || strings.HasPrefix(name, Dir+"/") {', 'if name == "" && l.Entries < 0 {', 1)
EOF

echo "== kadran-git =="
mutate "başka commit'in hazırlığı veriliyor" cmd/kadran-git/builds.go ./cmd/kadran-git/ 'Build|Stage|Archive' <<'EOF'
s = s.replace('if b.source != source {', 'if b.source == "" && source != "" {', 1)
EOF
mutate "hazırlıklar sınırsız birikiyor" cmd/kadran-git/builds.go ./cmd/kadran-git/ 'Build|Stage|Archive' <<'EOF'
s = s.replace('len(s.builds) > maxStagedBuilds', 'len(s.builds) > 1000*maxStagedBuilds', 1)
EOF
mutate "kapsanan özel depo jetonsuz isteniyor" internal/github/service.go ./internal/github/ 'Build' <<'EOF'
s = s.replace('if err == nil && d == DecisionArchive {', 'if err == nil && d == DecisionArchive && owner == "" {', 1)
EOF

echo "== Sunucu =="
mutate "dönen yol denetlenmiyor" internal/api/autobuild.go ./internal/api/ 'TestDeployStopsWhenTheBuildCannotBePrepared' <<'EOF'
s = s.replace('!stagedPath.MatchString(plan.Path)', '!stagedPath.MatchString(".kadran/0123456789abcdef/Dockerfile")', 1)
EOF
mutate "dönen komut denetlenmiyor" internal/api/autobuild.go ./internal/api/ 'TestDeployStopsWhenTheBuildCannotBePrepared' <<'EOF'
s = s.replace(' || !cleanText(plan.Start, maxShownStart)', '', 1).replace('const maxShownStart = 1024\n', '', 1)
EOF
mutate "kullanıcının komutu dağıtım çıktısında" internal/api/autobuild.go ./internal/api/ 'TestDeployBuildsWithTheStagedDockerfile' <<'EOF'
s = s.replace('" · start: your own command"', '" · start: " + app.Build.Start', 1)
EOF
mutate "Docker'ın CMD satırı komutu yazıyor" internal/api/autobuild.go ./internal/api/ 'TestDeployBuildsWithTheStagedDockerfile' <<'EOF'
s = s.replace('app.Build.Start == "" || req.GetDockerfilePath() == "" {', 'app.Build.Start != "" || req.GetDockerfilePath() == "" {', 1)
EOF
mutate "parça parça gelen CMD satırı sızıyor" internal/api/autobuild.go ./internal/api/ 'TestDeployBuildsWithTheStagedDockerfile|TestHideStart' <<'EOF'
s = s.replace("return pass(bytes.LastIndexByte(held, '\\n') + 1)", 'return pass(len(held) + 0*bytes.Count(held, nil))', 1)
EOF
mutate "komut denetim günlüğünde" internal/api/deploycommand.go ./internal/api/ 'TestDeployBuildsWithTheStagedDockerfile' <<'EOF'
s = s.replace('auditCommand(params, "build_start", b.GetStart())', 'params["build_start"] = b.GetStart()', 1)
EOF
mutate "Dockerfile'lı uygulama da kadran-git'e gidiyor" internal/api/autobuild.go ./internal/api/ 'TestDeployWithoutAutoBuildAsksNothing' <<'EOF'
s = s.replace('if !app.Build.Auto {', 'if !app.Build.Auto && app.ID == "" {', 1)
EOF
mutate "önizleme ayarı almıyor" internal/preview/loop.go ./internal/api/ 'TestPreviewBuildsLikeItsParent' <<'EOF'
s = s.replace(' Build: a.Build,', '', 1)
EOF
mutate "ayar değişince önizleme eskide kalıyor" internal/preview/plan.go ./internal/api/ 'TestPreviewBuildsLikeItsParent' <<'EOF'
s = s.replace('a.StopFirst, a.Build}', 'a.StopFirst, store.AppBuild{}}', 1)
EOF

echo "== İstemciler =="
mutate "eski sunucuda kaydedildi deniyor" internal/cli/build.go ./internal/cli/ 'TestOldServerDoesNotClaimAutoBuild' <<'EOF'
s = s.replace('if asked != nil && !proto.Equal', 'if asked == nil && !proto.Equal', 1)
EOF
mutate "yalnız komut değişince tür siliniyor" internal/cli/build.go ./internal/cli/ 'TestUpdateKeepsTheOtherBuildSettings' <<'EOF'
s = s.replace('return o.apply(now), nil', 'return o.apply(&kadranv1.AppBuild{}), nil', 1)
EOF
mutate "komut yapay zekâ yardımcısına gidiyor" internal/cli/mcp.go ./internal/cli/ 'MCP|Mcp' <<'EOF'
s = s.replace('commands = append(commands, &spec.Build.Start)', 'commands = append(commands, &spec.PreDeploy)', 1)
EOF
mutate "eski sunucu ile tanınmayan depo ayrılmıyor" internal/sidecar/build.go ./internal/sidecar/ 'TestInspectAnswers' <<'EOF'
s = s.replace('return buildInfo{}, nil', 'return buildInfo{Supported: true}, nil', 1)
EOF
mutate "bozuk ayar onay kutusuna ulaşıyor" desktop/internal/guard/payload.go ./desktop/internal/guard/ 'TestBuildPayload' <<'EOF'
s = s.replace('return autobuild.Options{Kind: kind, Start: start, Port: 1}.Validate()', 'return autobuild.Options{Port: 1}.Validate()', 1)
EOF
mutate "sunucuda koşacak komut kutuda görünmüyor" desktop/internal/confirm/box.go ./desktop/internal/confirm/ 'TestBuildSettingsAreShown' <<'EOF'
s = s.replace('if truthy(get(b, "start")) {', 'if b == nil {', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
