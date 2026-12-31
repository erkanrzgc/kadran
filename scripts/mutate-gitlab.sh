#!/usr/bin/env bash
# GitLab bağlantısının (K-215) testleri GERÇEKTEN bir şey koruyor mu, onu ölçer.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
#   - Anahtarın GitLab'ın gösterdiği başka adrese, bir hata iletisine ya da kök
#     olmayan bir hesaba gitmesi.
#   - Hesabın tamamını açan eski tür anahtarın kabul edilmesi.
#   - gitlab.com deposu yerine aynı adlı github.com deposunun derlenmesi.
#   - Bir sitenin istek sınırının ötekinin dağıtımlarını durdurması.
#
# İki modül ölçülür: kök ve desktop/. Düzenek mutate-autobuild.sh ile aynı.
#
# kapsam: internal/gitlab/ internal/githost/ cmd/kadran-git/gitlab.go cmd/kadran-git/hosts.go
# kapsam: internal/api/gitlab.go internal/bootstrap/gitlab.go internal/cli/gitlab.go internal/gitref/inspect.go
set -uo pipefail

cd "$(dirname "$0")/.."

FILES=(
    internal/gitlab/client.go internal/gitlab/connect.go internal/gitlab/service.go internal/gitlab/state.go
    internal/githost/githost.go cmd/kadran-git/gitlab.go cmd/kadran-git/hosts.go internal/api/gitlab.go
    internal/bootstrap/gitlab.go internal/cli/gitlab.go internal/cli/app.go internal/gitref/inspect.go
    internal/autodeploy/loop.go internal/preview/loop.go internal/sidecar/overview.go
    desktop/internal/guard/payload.go desktop/internal/fleet/model.go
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


echo "== anahtar =="
mutate "yönlendirme izleniyor" internal/gitlab/client.go ./internal/gitlab/ 'TestRedirectIsNotFollowed' <<'EOF'
s = s.replace('return http.ErrUseLastResponse', 'return nil', 1)
EOF
mutate "eski tür anahtar kabul ediliyor" internal/gitlab/connect.go ./internal/gitlab/ 'TestConnect' <<'EOF'
s = s.replace('len(self.Scopes) != 1 || self.Scopes[0] != granularScope', 'len(self.Scopes) == 0', 1)
EOF
mutate "granular yanında geniş kapsam geçiyor" internal/gitlab/connect.go ./internal/gitlab/ 'TestConnect' <<'EOF'
s = s.replace('len(self.Scopes) != 1 || self.Scopes[0]', 'len(self.Scopes) < 1 || self.Scopes[0]', 1)
EOF
mutate "her 403 geçerli anahtar sayılıyor" internal/gitlab/connect.go ./internal/gitlab/ 'TestConnect' <<'EOF'
s = s.replace('if !bytes.Contains(body, []byte("insufficient_granular_scope")) {', 'if !bytes.Contains(body, nil) {', 1)
EOF
mutate "biçimsiz değer GitLab'a gönderiliyor" internal/gitlab/connect.go ./internal/gitlab/ 'TestConnect' <<'EOF'
s = s.replace('if !ValidToken(token) {', 'if token == "" {', 1)
EOF
mutate "bitiş günü saklanmıyor" internal/gitlab/connect.go ./internal/gitlab/ 'TestConnect' <<'EOF'
s = s.replace('if self.ExpiresAt != "" {', 'if self.ExpiresAt == "-" {', 1)
EOF
mutate "reddedilen anahtar yeniden gönderiliyor" internal/gitlab/service.go ./internal/gitlab/ 'TestRejectedToken' <<'EOF'
s = s.replace('s.rejected = token', 's.rejected = ""', 1)
EOF
mutate "biten anahtar gönderiliyor" internal/gitlab/service.go ./internal/gitlab/ 'TestExpiredToken' <<'EOF'
s = s.replace('!s.now().Before(st.ExpiresAt)', 's.now().IsZero()', 1)
EOF
mutate "bozuk kayıt bağlantı sayılıyor" internal/gitlab/state.go ./internal/gitlab/ 'TestBrokenState' <<'EOF'
s = s.replace(' || !tokenPattern.MatchString(s.Token)', '', 1)
EOF

echo "== depo =="
mutate "özel depo Docker'ın git'ine bırakılıyor" internal/gitlab/service.go ./internal/gitlab/ 'TestDecide' <<'EOF'
s = s.replace('return github.DecisionArchive, nil', 'return github.DecisionNotConnected, nil', 1)
EOF
mutate "kodu üyelere açık proje herkese açık sayılıyor" internal/gitlab/service.go ./internal/gitlab/ 'TestDecide' <<'EOF'
s = s.replace(' && p.CodeAccess != "private"', '', 1)
EOF
mutate "okunamayan proje derlemeyi düşürüyor" internal/gitlab/service.go ./internal/gitlab/ 'TestDecide' <<'EOF'
s = s.replace('errors.Is(err, github.ErrForbidden), errors.Is(err, github.ErrNotConnected)', 'errors.Is(err, github.ErrNotConnected)', 1)
EOF
mutate "bağlantı yokken 'depo yok' deniyor" internal/gitlab/service.go ./internal/gitlab/ 'TestErrorsSayWhatToDo|TestDecide|TestResolveBranch' <<'EOF'
s = s.replace('return nil, github.ErrNotConnected', 'return nil, github.ErrNotFound', 1)
EOF
mutate "başka dalın yanıtı kabul ediliyor" internal/gitlab/service.go ./internal/gitlab/ 'TestResolveBranch' <<'EOF'
s = s.replace('b.Name != name || ', '', 1)
EOF
mutate "eksik dal listesi tam sanılıyor" internal/gitlab/service.go ./internal/gitlab/ 'TestListBranches' <<'EOF'
s = s.replace('header.Get("X-Next-Page") != ""', 'header == nil', 1)
EOF
mutate "bekleme süresi okunmuyor" internal/gitlab/client.go ./internal/gitlab/ 'TestErrorsSayWhatToDo' <<'EOF'
s = s.replace('time.Duration(n) * time.Second', 'time.Duration(n)', 1)
EOF

echo "== site =="
mutate "GitLab isteği GitHub'a gidiyor" cmd/kadran-git/hosts.go ./cmd/kadran-git/ 'TestRequestsGoToTheirOwnHost|TestBrokerHosts' <<'EOF'
s = s.replace('return b.gitlab\n\t}', 'return githubHost{b.Service}\n\t}', 1)
EOF
mutate "iki sitenin hazırlığı karışıyor" cmd/kadran-git/hosts.go ./cmd/kadran-git/ 'TestStagedBuildBelongsToItsHost' <<'EOF'
s = s.replace('strings.ToLower(s.name+"/"+s.owner', 'strings.ToLower(s.owner', 1)
EOF
mutate "eski sunucunun GitHub yanıtı kabul ediliyor" internal/gitref/inspect.go ./internal/gitref/ 'TestInspectBuildRefuses' <<'EOF'
s = s.replace('resp.GetGitHost() != req.GetGitHost()', 'resp == nil', 1)
EOF
mutate "bir sitenin sınırı hepsini durduruyor" internal/autodeploy/loop.go ./internal/api/ 'TestRateLimitStopsOnlyItsOwnHost' <<'EOF'
s = s.replace('l.cooldown[host] = time.Now()', 'l.cooldown[""], l.cooldown["github.com"], l.cooldown["gitlab.com"] = time.Now(), time.Now().Add(time.Hour), time.Now()', 1)
EOF
mutate "iki sitenin önizleme dalları karışıyor" internal/preview/loop.go ./internal/api/ 'TestPreviewsOfTwoHosts' <<'EOF'
s = s.replace('repoKey{a.GitHost, a.Previews.RepoID}', 'repoKey{"", a.Previews.RepoID}', 1)
EOF
mutate "bağlantı denetime yazılmıyor" internal/api/gitlab.go ./internal/api/ 'TestGitLabConnectionIsAuditedOnce' <<'EOF'
s = s.replace('if conn.GetConnected() {', 'if conn == nil {', 1)
EOF

echo "== komut =="
mutate "anahtar argümana yazılıyor" internal/bootstrap/gitlab.go ./internal/bootstrap/ 'TestGitLabTokenIsSentOnlyToRoot|TestGitLabErrors' <<'EOF'
s = s.replace('privileged(o, remoteGitLab, verb), strings.NewReader(token)', 'privileged(o, remoteGitLab, verb, token), strings.NewReader(token)', 1)
EOF
mutate "kök olmayan hesaba anahtar gidiyor" internal/bootstrap/gitlab.go ./internal/bootstrap/ 'TestGitLabTokenIsSentOnlyToRoot' <<'EOF'
s = s.replace('if token != "" {\n\t\tif err := checkPrivilege', 'if token == "" {\n\t\tif err := checkPrivilege', 1)
EOF
mutate "hata iletisi anahtarı taşıyor" internal/bootstrap/gitlab.go ./internal/bootstrap/ 'TestGitLab' <<'EOF'
s = s.replace('"[hidden]"', 'token', 1)
EOF
mutate "geniş anahtar reddi başka hata sanılıyor" cmd/kadran-git/gitlab.go ./cmd/kadran-git/ 'TestExitCodesDiffer' <<'EOF'
s = s.replace('return exitTooBroad', 'return exitRejected', 1)
EOF
mutate "alt grup için genel hata" internal/cli/app.go ./internal/cli/ 'TestSplitRepoRejectsWrongShape' <<'EOF'
s = s.replace('len(parts) > 3 && parts[0] == githost.GitLab', 'len(parts) > 30 && parts[0] == githost.GitLab', 1)
EOF

echo "== masaüstü =="
mutate "başka site uygulamaya geçiyor" desktop/internal/guard/payload.go ./desktop/internal/guard/ 'TestBuildPayload' <<'EOF'
s = s.replace('!githost.Supported(host) ||', 'host == "" ||', 1)
EOF
mutate "satır GitLab'ı söylemiyor" internal/sidecar/overview.go ./internal/sidecar/ 'Overview' <<'EOF'
s = s.replace('a.Host = githost.GitLab', 'a.Host = ""', 1)
EOF
mutate "bilinmeyen site kaydediliyor" desktop/internal/fleet/model.go ./desktop/internal/fleet/ 'Test' <<'EOF'
s = s.replace('a.Host != "" && a.Host != githost.GitLab', 'a.Host != "" && len(githost.GitLab) == 0', 1)
EOF

restore
if [ "$fail" -ne 0 ]; then
    echo "SONUÇ: en az bir mutant yakalanmadı ya da ölçülemedi."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
