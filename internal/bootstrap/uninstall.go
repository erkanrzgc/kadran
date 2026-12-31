package bootstrap

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// ── Kadran'ı sunucudan kaldırma (K-214) ───────────────────────────────
//
// install.sh'ın kurduğunun tersi. Kadran kendini kaldıramaz (servisleri
// durduran süreç kendisi olurdu); iş kullanıcının kendi root yolundan gider.
// TestUninstallCoversTheInstaller, install.sh'ın yazdığı her yolun ve açtığı
// her kullanıcının burada karşılığı olduğunu denetler.

const uninstallRefused = 3 // kurulu değil ya da Docker yanıt vermiyor; hiçbir şey değişmedi

var errUnfinished = errors.New("uninstall: the server did not confirm that Kadran is gone; run it again")

// Açılacak portlar iş başlamadan yazılır ve /etc/kadran en son silinir: bağlantı
// kopsa da, yarım kalan iş yeniden koşsa da liste kaybolmaz.
//
// Adımlar tek tek düşebilir; betik durmaz, sonunda kalanı kendisi sayar. Tek
// istisna konteynerler: hepsinin gittiği görülmeden veriye dokunulmaz. Birimler
// adıyla silinir; kullanıcının kendi kadran-… birimi kalır.
// Docker'ın kendisi, güvenlik duvarı ve sshd'nin öbür ayarları kullanıcınındır;
// `security fail2ban`in kuralı da kalır: silmek sunucunun SSH korumasını düşürürdü;
// daemon.json yalnız Kadran'ın yazdığının aynısıysa silinir. Konteynerler
// öldürülmeden önce durdurulur: veri kalacaksa veritabanları düzgün kapanmalı.
// "delete" imajların kendi açtığı adsız Docker disklerini de siler (`-v`);
// "keep"te uygulama imajları, veritabanı, kasa anahtarı, diskler, arşivler ve sahipleri kalır; yeniden
// kurulum onları bulur, uygulamaları da o imajlardan kendisi başlatır. Bağlı kalan diskin üstünden veri silinmez, "kaldı" denir.
const remoteUninstall = `set -uo pipefail
data=$1
units=/etc/systemd/system
cd /
shopt -s nullglob
[ -e /usr/local/lib/kadran ] || [ -e "$units/kadrand.service" ] || [ -e /etc/kadran ] || id -u kadran >/dev/null 2>&1 || {
    echo "Kadran is not installed on this server" >&2; exit 3; }
has_docker=0
if command -v docker >/dev/null 2>&1; then
    docker version >/dev/null 2>&1 || {
        echo "Docker does not answer, so the apps could not be removed; nothing was changed. Start Docker and try again" >&2; exit 3; }
    has_docker=1
elif [ -S /run/docker.sock ]; then
    echo "Docker runs on this server but its command is missing, so the apps could not be removed; nothing was changed" >&2; exit 3
fi
trap '' HUP PIPE
[ ! -f /etc/kadran/ports.conf ] || grep -E '^(tcp|udp) [0-9]{1,5}$' /etc/kadran/ports.conf | sed 's/^/reopened /'

names="kadran-guard.timer kadran-notify.timer kadran-offsite.timer kadran-ports.timer kadran-volume-backup.timer"
names="$names kadran-caddy-admin.socket kadran-git-admin.socket kadran-git-fetch.socket kadran-proxy.socket"
names="$names kadrand.service kadran-exec.service kadran-git.service kadran-proxy.service kadran-caddy.service"
names="$names kadran-guard.service kadran-notify.service kadran-notify-failure@.service kadran-offsite.service kadran-ports.service kadran-volume-backup.service"
own_units() { for u in $names; do [ ! -e "$units/$u" ] || echo "$u"; done; }
firewall() { command -v nft >/dev/null 2>&1 && nft list table inet kadran_ports >/dev/null 2>&1; }
containers() { [ "$has_docker" = 0 ] || docker ps -aq --filter label=kadran.app_id; }
networks() { [ "$has_docker" = 0 ] || docker network ls -q --filter label=kadran.app_id; }
images() { [ "$has_docker" = 0 ] || docker image ls --format '{{.Repository}}:{{.Tag}}' | { grep '^kadran/' || true; } | { grep -v ':<none>$' || true; }; }

for u in $(own_units); do systemctl disable --now "$u" >/dev/null 2>&1; done
systemctl stop 'kadran-notify-failure@*.service' >/dev/null 2>&1

ids=$(containers)
if [ -n "$ids" ]; then
    docker stop -t 30 $ids >/dev/null
    if [ "$data" = delete ]; then docker rm -f -v $ids >/dev/null; else docker rm -f $ids >/dev/null; fi
fi
if ! ids=$(containers) || [ -n "$ids" ]; then
    echo "Docker could not remove every app, so no data was deleted. Kadran is stopped; run this again" >&2
    exit 1
fi
for n in $(networks); do docker network rm "$n" >/dev/null; done
if [ "$data" = delete ]; then for i in $(images); do docker image rm "$i" >/dev/null; done; fi

systemctl disable --now var-lib-kadran-volumes.mount >/dev/null 2>&1
if mountpoint -q /var/lib/kadran/volumes; then umount /var/lib/kadran/volumes; fi
if firewall; then nft delete table inet kadran_ports; fi

if [ -e /etc/ssh/sshd_config.d/60-kadran.conf ]; then
    rm -f /etc/ssh/sshd_config.d/60-kadran.conf
    if "$(command -v sshd || echo /usr/sbin/sshd)" -t; then
        systemctl reload ssh 2>/dev/null || systemctl reload sshd
    fi
fi

for u in $names; do rm -rf -- "$units/$u" "$units/$u.d"; done
rm -rf -- "$units"/var-lib-kadran-volumes.mount /etc/tmpfiles.d/kadran.conf /etc/tmpfiles.d/kadran-proxy.conf \
    /etc/tmpfiles.d/kadran-caddy.conf /usr/local/lib/kadran /run/kadran /run/kadran-*
systemctl daemon-reload
systemctl reset-failed 'kadran*' >/dev/null 2>&1

pool() { printf '{\n  "default-address-pools": [\n    {"base": "172.16.0.0/12", "size": %s}\n  ]\n}' "$1"; }
f=/etc/docker/daemon.json
if [ ! -L "$f" ] && [ -f "$f" ]; then
    now=$(cat "$f")
    if [ "$now" = "$(pool 24)" ] || [ "$now" = "$(pool 16)" ]; then rm -f "$f"; fi
fi

users="kadran-client kadran-proxy kadran-caddy kadran-git"
gone="/var/lib/kadran-client /var/lib/kadran-caddy /var/lib/kadran-git /var/lib/kadran-guard /var/lib/kadran-notify"
gone="$gone /var/lib/private/kadran-guard /var/lib/private/kadran-notify"
if [ "$data" = delete ]; then
    users="$users kadran"
    gone="$gone /var/lib/kadran /var/lib/kadran-exec /var/lib/kadran-volume-backup"
fi
for d in $gone; do
    if [ "$d" = /var/lib/kadran ] && mountpoint -q /var/lib/kadran/volumes; then continue; fi
    rm -rf --one-file-system -- "$d"
done
for h in "$HOME" "$(getent passwd "${SUDO_USER:-root}" | cut -d: -f6)"; do
    [ -z "$h" ] || rm -rf -- "$h/.kadran-upload"
done
for u in $users; do
    if id -u "$u" >/dev/null 2>&1; then
        pkill -KILL -u "$u"
        for _ in 1 2 3 4 5; do userdel "$u" 2>/dev/null && break; sleep 1; done
    fi
    if getent group "$u" >/dev/null; then groupdel "$u"; fi
done

left=
for u in $(own_units); do left="$left $u"; done
for d in $gone /usr/local/lib/kadran /etc/ssh/sshd_config.d/60-kadran.conf; do [ ! -e "$d" ] || left="$left $d"; done
for u in $users; do if id -u "$u" >/dev/null 2>&1; then left="$left user:$u"; fi; done
if ids=$(containers) && linked=$(networks) && { [ "$data" = keep ] || tagged=$(images); }; then
    for c in $ids; do left="$left container:$c"; done
    for n in $linked; do left="$left network:$n"; done
    if [ "$data" = delete ]; then for i in $tagged; do left="$left $i"; done; fi
else
    left="$left (Docker did not answer)"
fi
if firewall; then left="$left firewall-table:kadran_ports"; fi
if mountpoint -q /var/lib/kadran/volumes; then left="$left /var/lib/kadran/volumes"; fi
if [ -n "$left" ]; then
    echo "still on the server:$left" >&2
    exit 1
fi
rm -rf /etc/kadran
if [ -e /etc/kadran ]; then echo "still on the server: /etc/kadran" >&2; exit 1; fi
echo removed`

// Uninstall, Kadran'ı ve kurduğu uygulamaları sunucudan kaldırır. deleteData
// yanlışsa veritabanı, kasa anahtarı ve uygulama verisi yerinde kalır. Dönen
// liste, `security close`un kapattığı ve artık açık olan portlardır ("tcp 5432");
// kaldırma yarıda kalsa da doludur.
func Uninstall(ctx context.Context, opts KeyOptions, deleteData bool) ([]string, error) {
	data := "keep"
	if deleteData {
		data = "delete"
	}
	out, err := runRoot(ctx, opts, "uninstall", remoteUninstall, uninstallRefused, data)
	var reopened []string
	removed := false
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if port, ok := strings.CutPrefix(line, "reopened "); ok && validPort(port) {
			reopened = append(reopened, port)
		}
		removed = line == "removed"
	}
	if err == nil && !removed {
		err = errUnfinished
	}
	return reopened, err
}

// validPort, "tcp 5432" biçimini tanır; başka satır ekrana gitmez.
func validPort(s string) bool {
	proto, number, ok := strings.Cut(s, " ")
	n, err := strconv.ParseUint(number, 10, 16)
	return ok && (proto == "tcp" || proto == "udp") && err == nil && n > 0
}
