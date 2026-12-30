#!/usr/bin/env bash
# K-182: yoklama, kilit altındaki karar, kayıt ve yetki.
# kapsam: internal/autodeploy internal/api internal/store
set -euo pipefail
cd "$(dirname "$0")/.."

testler() {
    local paketler=(./internal/api/ ./internal/autodeploy/)
    case "${aktif}" in
        '') paketler+=(./internal/github/ ./internal/gitclient/ ./cmd/kadran-git/) ;;
        internal/github/*|internal/gitclient/*|cmd/kadran-git/*) paketler=("./${aktif%/*}/") ;;
    esac
    go test -count=1 -run "$1" "${paketler[@]}"
}

aktif=''
secim='^Test(AutoDeploy|RetryAfter|RepositoryID|AdminGetRepositoryID)'
if ! testler "$secim"; then
    echo "!! TABAN KIRMIZI: ölçüm yapılmadı"
    exit 1
fi

yedek=$(mktemp -d)
restore() {
    if [[ -n "$aktif" ]]; then
        cp "$yedek/original" "$aktif" || exit 1
        aktif=''
    fi
}
trap 'restore; rm -rf "$yedek"' EXIT
trap 'exit 1' INT TERM HUP
fail=0

mutate() {
    local ad="$1" dosya="$2"
    restore
    cp "$dosya" "$yedek/original"
    aktif="$dosya"
    if ! python3 - "$dosya" "$3" "$4" <<'PY'
from pathlib import Path
import sys

path = Path(sys.argv[1])
old, new = sys.argv[2:]
source = path.read_bytes()
needle = old.encode()
count = source.count(needle)
if count != 1:
    sys.exit(f"{path}: {count} KEZ ESLESTI (1 olmali): {old!r}")
if old == new:
    sys.exit("Aynı metin")
path.write_bytes(source.replace(needle, new.encode(), 1))
PY
    then
        echo "!! MUTASYON UYGULANAMADI: $ad"
        fail=1
    elif ! testler '^$' >"$yedek/log" 2>&1; then
        echo "!! MUTANT DERLENMİYOR: $ad"
        cat "$yedek/log"
        fail=1
    elif testler "$secim" >"$yedek/log" 2>&1; then
        echo "  KIRMIZI OLMADI: $ad"
        fail=1
    elif grep -qE '^--- FAIL: Test(AutoDeploy|RetryAfter|RepositoryID|AdminGetRepositoryID)' "$yedek/log"; then
        echo "  yakalandı: $ad"
    else
        echo "!! TEST HATASI: $ad"
        cat "$yedek/log"
        fail=1
    fi
}

mutate "uç dağıtımdan önce yazılmıyor" internal/store/autodeploy.go 'sha, now, sha, now, id' '"", now, sha, now, id'
mutate "başlamış deneme kayboluyor" internal/store/autodeploy.go "outcome='running',detail=''" "outcome='success',detail=''"
mutate "taban da dağıtılıyor" internal/autodeploy/apply.go ' && a.SeenSHA != sha' ''
mutate "eski commit yeniden dağıtılıyor" internal/autodeploy/apply.go 'attempt = !exists' 'attempt = !exists || attempt'
mutate "başarısız deneme yeniden deneniyor" internal/autodeploy/apply.go 'a.SeenSHA != sha' '(a.SeenSHA != sha || a.Outcome == "interrupted")'
mutate "meşgul uygulama beklemeye alınıyor" internal/autodeploy/apply.go 'if expired && ctx.Err() == nil' 'if expired && ctx.Err() != nil'
mutate "kilit bekleme sınırı uzuyor" internal/autodeploy/apply.go '5 * time.Second' '9 * time.Second'
mutate "kilitte kapatılan uygulama işleniyor" internal/autodeploy/apply.go '!a.Enabled || ' ''
mutate "kilitte değişen sunucuya gidiliyor" internal/autodeploy/apply.go ' || !githost.Supported(a.Host)' ''
mutate "yeni kuşağın bekleme kaydı eskiye yazılıyor" internal/autodeploy/apply.go 'b.bind(a)' ''
mutate "eski uygulama yenisini bekletiyor" internal/autodeploy/loop.go 'b.instance != a.Instance || ' ''
mutate "eski kuşak yenisini bekletiyor" internal/autodeploy/loop.go ' || b.generation != a.Generation' ''
mutate "dağıtım süresi uzuyor" internal/autodeploy/apply.go '45 * time.Minute' '46 * time.Minute'
mutate "süre aşımı kesinti sayılıyor" internal/autodeploy/apply.go 'outcome = TimedOut' 'outcome = Interrupted'
mutate "süre aşımı başarıyı eziyor" internal/autodeploy/apply.go 'outcome != Success && ' ''
mutate "süre aşımı boşaltma hatasını eziyor" internal/autodeploy/apply.go ' && outcome != DrainFailed' ''
mutate "süre aşımı vekil beklemesini eziyor" internal/autodeploy/apply.go ' && outcome != ProxyPending' ''
mutate "farklı depo kabul ediliyor" internal/autodeploy/apply.go ' || repoID != a.RepoID' ' || repoID < 0'
mutate "iki sıfır kimlik eşleşiyor" internal/autodeploy/apply.go 'a.RepoID <= 0 || ' ''
mutate "kimlik sorgusu hatası yutuluyor" internal/autodeploy/apply.go 'repoID, err := l.Git.RepositoryID(ctx, repoOf(a))' 'repoID, err := l.Git.RepositoryID(ctx, repoOf(a)); err = nil'
mutate "depo dal ucundan önce denetleniyor" internal/autodeploy/apply.go 'sha, err := l.Git.ResolveBranch' 'if err := l.checkRepository(ctx, a); err != nil { return err }; sha, err := l.Git.ResolveBranch'
mutate "açarken kimlik dal ucundan önce okunuyor" internal/api/autodeploy.go 'sha, err := git.ResolveBranch' 'if _, err := git.RepositoryID(ctx, repoOf(app)); err != nil { return err }; sha, err := git.ResolveBranch'
mutate "depo değişikliği alarmı yok" internal/autodeploy/apply.go 'l.raise(ctx, a.AppID, repositoryChanged)' ''
mutate "açık alarm eski hatayı gösteriyor" internal/store/alarms.go 'n == 0 && a.Kind == "auto_deploy_failed"' 'n == 0 && a.Kind == ""'
mutate "sıfır kimlikle açılıyor" internal/api/autodeploy.go 'if repoID <= 0' 'if repoID < 0'
mutate "açarken kimlik saklanmıyor" internal/store/autodeploy.go 'branch, repoID, sha, time.Now()' 'branch, 0, sha, time.Now()'
mutate "kapatınca kimlik kalıyor" internal/store/autodeploy.go 'enabled=0,repo_id=0,' 'enabled=0,'
mutate "kaynak değişince kimlik kalıyor" internal/store/migrations/0016_autodeploy.sql 'THEN repo_id ELSE 0 END' 'THEN repo_id ELSE repo_id END'
mutate "dal değişince kimlik siliniyor" internal/store/migrations/0016_autodeploy.sql 'THEN repo_id ELSE 0 END' 'THEN 0 ELSE 0 END'
mutate "GitHub sıfır kimlik döndürüyor" internal/github/branch.go 'result.ID <= 0' 'result.ID < 0'
mutate "istemci sıfır kimlik kabul ediyor" internal/gitclient/client.go 'resp.GetRepositoryId() <= 0' 'resp.GetRepositoryId() < 0'
mutate "eski git hizmeti başarılı sayılıyor" internal/gitclient/client.go 'return 0, mapError(err, repo.Host)' 'return 0, nil'
mutate "geçersiz depo adı işleniyor" cmd/kadran-git/hosts.go 'at == nil || !at.ValidRepoRef(req.GetOwner(), req.GetRepo())' 'at == nil'
mutate "depo kimliği hatası eşlenmiyor" cmd/kadran-git/handlers.go 'id, err := src.at.RepositoryID(ctx, src.owner, src.repo)' 'id, err := src.at.RepositoryID(ctx, src.owner, src.repo); err = nil'
mutate "kuyrukta duraklatılan dal işleniyor" internal/autodeploy/apply.go ' || a.Paused()' ''
mutate "duraklatılan dal kuyruğa giriyor" internal/autodeploy/loop.go ' || a.Paused()' ''
mutate "etikete düşebilen sorgu" internal/api/autodeploy.go '"heads/"+app.GitBranch' 'app.GitBranch'
mutate "kapatmak da bağlantı istiyor" internal/api/autodeploy.go 'if !enabled {' 'if !enabled && s.git != nil {'
mutate "başka sunucuda izleme açılıyor" internal/api/autodeploy.go '!githost.Supported(app.GitHost)' 'app.GitHost == ""'
mutate "bağlantısız açılıyor" internal/api/autodeploy.go 'conn.GetState() != kadranv1.GitHubConnection_STATE_CONNECTED || ' ''
mutate "yeniden bağlantı koşulu atlanıyor" internal/api/autodeploy.go ' || conn.GetReconnectRequired()' ''
mutate "ayar taze kod istemiyor" internal/api/freshcode.go 'KadranService_SetAutoDeploy_FullMethodName:      true' 'KadranService_SetAutoDeploy_FullMethodName:      false'
mutate "dal değişimi taze kod istemiyor" internal/api/appupdate.go 'if a.Enabled {' 'if !a.Enabled {'
mutate "derleme hatası başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.BuildFailed' 'result = autodeploy.Success'
mutate "vekil beklemesi başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.ProxyPending' 'result = autodeploy.Success'
mutate "kapanmayan konteyner başarı sayılıyor" internal/api/deploy.go 'result = autodeploy.DrainFailed' 'result = autodeploy.Success'
mutate "açılışta kesinti tanınmıyor" internal/autodeploy/outcome.go 'a.Outcome == "running"' 'a.Outcome == "pending"'
mutate "iptal kesinti sayılmıyor" internal/autodeploy/apply.go 'outcome = Interrupted' 'outcome = TimedOut'
mutate "hata alarmı açılmıyor" internal/autodeploy/outcome.go 'outcome != Success' 'outcome == Success'
mutate "başarıda alarm kalıyor" internal/api/deploy.go 's.clearAutoAlarm(ctx, appID)' 's.clearAutoAlarm(ctx, "")'
mutate "kapatınca alarm kalıyor" internal/api/autodeploy.go 's.clearAutoAlarm(ctx, app.ID)' 's.clearAutoAlarm(ctx, "")'
mutate "kota diğer uygulamaları durdurmuyor" internal/autodeploy/loop.go 'time.Now().Before(b.until) || time.Now().Before(l.cooldown[a.Host])' 'time.Now().Before(b.until)'
mutate "bir saatlik sınır kalkıyor" internal/autodeploy/loop.go 'min(info.GetRetryDelay().AsDuration(), time.Hour)' 'info.GetRetryDelay().AsDuration()'
mutate "bekleme kaydı kayboluyor" internal/autodeploy/loop.go 'l.retry = next' 'l.retry = nil'
mutate "silme izlemeyi açık bırakıyor" internal/api/appdelete.go 's.store.DisableAutoDeploy(ctx, appID)' 'ctx.Err()'
mutate "denetim aktörü yanlış" internal/api/autodeploy.go 'Origin: "auto-deploy"' 'Origin: "unknown"'

restore
if ((fail)); then
    echo "SONUÇ: ölçüm eksik veya yakalanmayan mutasyon var."
    exit 1
fi
echo "SONUÇ: tüm mutasyonlar yakalandı."
