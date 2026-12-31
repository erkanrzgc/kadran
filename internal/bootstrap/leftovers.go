package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// ── Silinen uygulamaların artıkları (K-213) ───────────────────────────
//
// `app delete` veriyi, yedekleri, imajları ve boş ağı sunucuda bırakır. Onları
// silebilecek tek süreç root'tur; yürütücüye yeni yetki eklemek yerine iş
// kullanıcının kendi root yolundan gider (K-211 gibi).

const leftoversRefused = 3 // kurulu değil, sürüm eski ya da uygulama duruyor; hiçbir şey silinmedi

var appID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ValidAppID, adın bir uygulama adı olabileceğini söyler.
func ValidAppID(id string) bool { return appID.MatchString(id) }

// Leftover, artık kayıtlı olmayan bir uygulamanın sunucuda kalanı.
type Leftover struct {
	App      string
	Images   int
	Networks int
	// Bytes, diskteki veri ve yedekler; Archives uzak yedek için hazırlanmış şifreli arşivler.
	Bytes    int64
	Archives int
}

// Artık: kaydı da konteyneri de olmayan uygulama. Konteyneri olan ama kaydı
// olmayan uygulama (geri yüklenen eski yedekten sonra, K-211) artık DEĞİLDİR.
// Adaylar kayıtlardan ÖNCE toplanır: arada kurulan uygulama kayıtta görünür.
// Kayıt okunamıyorsa hiçbir şey artık sayılmaz. Silerken kayıt her uygulama için
// yeniden okunur: uzun bir listede o ada bu arada yenisi kurulmuş olabilir. Veri
// o okumanın hemen ardından, yavaş Docker işlerinden önce silinir.
const remoteLeftovers = `set -euo pipefail
id -u kadran >/dev/null 2>&1 || { echo "user kadran does not exist — is the server installed? run kadran bootstrap first" >&2; exit 3; }
cd /
v=/var/lib/kadran/volumes
a=/var/lib/kadran-volume-backup
stamp='[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]T[0-9][0-9][0-9][0-9][0-9][0-9]Z'
shopt -s nullglob
candidates() {
    docker image ls --format '{{.Repository}}:{{.Tag}}' | sed -n '/:<none>$/d; s#^kadran/\([^:]*\):.*#\1#p' || return 1
    docker network ls --filter label=kadran.app_id --format '{{.Label "kadran.app_id"}}' || return 1
    for d in "$v"/*/; do d=${d%/}; echo "${d##*/}"; done
}
in_use() {
    docker ps -a --filter label=kadran.app_id --format '{{.Label "kadran.app_id"}}' &&
    setpriv --reuid kadran --regid kadran --clear-groups -- \
        env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin /usr/local/lib/kadran/kadrand --list-apps 2>/dev/null
}
tags() { docker image ls --format '{{.Repository}}:{{.Tag}}' "kadran/$1" | { grep -v ':<none>$' || true; }; }
nets() { docker network ls -q --filter "label=kadran.app_id=$1"; }
all=$(candidates | sort -u | { grep -xE '[a-z][a-z0-9-]{0,31}' || true; }) || {
    echo "could not read this server's images and networks, so nothing was removed" >&2
    exit 3
}
u=$(in_use) || {
    echo "could not read this server's list of apps, so nothing was removed — upgrade the server with kadran bootstrap first" >&2
    exit 3
}
left=$(comm -23 <(printf '%s\n' "$all" | sed '/^$/d' | sort -u) <(printf '%s\n' "$u" | sort -u))
if [ "$1" = list ]; then
    for app in $left; do
        bytes=0
        [ ! -d "$v/$app" ] || bytes=$(du -sxB1 -- "$v/$app" | cut -f1)
        archives=("$a/kadran-hacim-$app-"$stamp.tar.zst.age)
        printf '%s %s %s %s %s\n' "$app" "$(tags "$app" | wc -l)" "$(nets "$app" | wc -l)" "$bytes" "${#archives[@]}"
    done
    exit 0
fi
shift
if [ "$1" != -all ]; then
    grep -qxF -- "$1" <<<"$left" || {
        if grep -qxF -- "$1" <<<"$u"; then
            echo "$1 is still on this server — delete it first with: kadran app delete $1" >&2
        else
            echo "nothing is left of $1 on this server" >&2
        fi
        exit 3
    }
    left=$1
fi
trap '' HUP PIPE
rc=0
for app in $left; do
    u=$(in_use) || { echo "stopped at $app: could not read this server's list of apps" >&2; exit 1; }
    if grep -qxF -- "$app" <<<"$u"; then
        echo "$app was created again, so it is left alone" >&2
        continue
    fi
    ok=1
    rm -rf --one-file-system -- "$v/$app" || ok=0
    rm -f -- "$a/kadran-hacim-$app-"$stamp.tar.zst.age || ok=0
    tagged=$(tags "$app") || ok=0
    linked=$(nets "$app") || ok=0
    for t in $tagged; do docker image rm "$t" >/dev/null || ok=0; done
    for n in $linked; do docker network rm "$n" >/dev/null || ok=0; done
    if [ "$ok" = 1 ]; then echo "$app"; else rc=1; fi
done
exit "$rc"`

// ListLeftovers, silinmiş uygulamalardan sunucuda kalanları listeler.
func ListLeftovers(ctx context.Context, opts KeyOptions) ([]Leftover, error) {
	out, err := runRoot(ctx, opts, "leftovers list", remoteLeftovers, leftoversRefused, "list")
	if err != nil {
		return nil, err
	}
	var found []Leftover
	for line := range strings.Lines(out) {
		l, err := parseLeftover(line)
		if err != nil {
			return nil, err
		}
		found = append(found, l)
	}
	return found, nil
}

func parseLeftover(line string) (Leftover, error) {
	bad := fmt.Errorf("leftovers list: the server sent an unexpected line %.80q", line)
	f := strings.Fields(line)
	if len(f) != 5 || !ValidAppID(f[0]) {
		return Leftover{}, bad
	}
	var n [4]int64
	for i := range n {
		v, err := strconv.ParseInt(f[i+1], 10, 64)
		if err != nil || v < 0 {
			return Leftover{}, bad
		}
		n[i] = v
	}
	return Leftover{App: f[0], Images: int(n[0]), Networks: int(n[1]), Bytes: n[2], Archives: int(n[3])}, nil
}

// RemoveLeftovers, silinmiş app'in (boşsa hepsinin) verisini, yedeklerini,
// imajlarını ve ağını siler; bütünüyle silinenleri döndürür. Hata yarıda
// kalmayı da anlatır.
func RemoveLeftovers(ctx context.Context, opts KeyOptions, app string) ([]string, error) {
	if app == "" {
		app = "-all"
	} else if !ValidAppID(app) {
		return nil, fmt.Errorf("%q is not an app name", app)
	}
	out, err := runRoot(ctx, opts, "leftovers remove", remoteLeftovers, leftoversRefused, "remove", app)
	apps := slices.DeleteFunc(strings.Fields(out), func(app string) bool { return !ValidAppID(app) })
	return apps, err
}

// runRoot, betiği kullanıcının root yolundan koşturur. refused, betiğin hiçbir
// şey değiştirmeden durduğu ve nedenini kendisinin yazdığı koddur. Hata olsa da
// o ana kadarki çıktı döner.
func runRoot(ctx context.Context, opts KeyOptions, what, script string, refused int, args ...string) (string, error) {
	if err := opts.validate(); err != nil {
		return "", err
	}
	var stdout, stderr bytes.Buffer
	o := opts.options()
	o.Stderr = &stderr
	code, err := sshRun(ctx, o, privileged(o, script, args...), nil, &stdout)
	if err != nil {
		return stdout.String(), fmt.Errorf("%s: %w", what, err)
	}
	msg := printable(strings.TrimSpace(stderr.String()))
	switch code {
	case 0:
		return stdout.String(), nil
	case refused:
		return "", errors.New(msg)
	default:
		return stdout.String(), remoteFailure(what, opts.Sudo, code, msg)
	}
}

// printable, sunucunun hata metnindeki denetim karakterlerini atar: kaçış
// dizisi terminalde sahte satır çizebilir.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
