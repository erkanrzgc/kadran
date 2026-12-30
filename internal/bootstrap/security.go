package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strings"
	"time"
)

// Security yalnız yönetici SSH bağlantısını kullanır. value, unban için
// adres, updates için boş değer veya "install" olabilir.
func Security(ctx context.Context, opts KeyOptions, verb, value string, stdout io.Writer) error {
	if err := opts.validate(); err != nil {
		return err
	}
	args := []string{verb}
	limit := 4 * time.Minute
	switch verb {
	case "ports", "close", "open":
		return securityPorts(ctx, opts, verb, value, stdout)
	case "unban":
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.Zone() != "" {
			return errors.New("enter one IPv4 or IPv6 address without a zone")
		}
		args = append(args, ip.String())
	case "updates":
		limit = 12 * time.Minute
		if value == "install" {
			args = append(args, value)
			limit = 70 * time.Minute
		} else if value != "" {
			return errors.New("use -install to apply updates")
		}
	case "fail2ban", "bans":
		if value != "" {
			return errors.New("give only the admin target")
		}
		if verb == "fail2ban" {
			limit = 30 * time.Minute
		}
	default:
		return errors.New("unknown security command")
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var stderr bytes.Buffer
	o := opts.options()
	o.Stderr = &stderr
	cmd := privileged(o, remoteSecurity, args...)
	if verb == "fail2ban" && opts.Sudo {
		// sudo SSH_CONNECTION'ı silebilir. Adres sudo argümanlarına girmesin.
		cmd = `printf '%s\n' "${SSH_CONNECTION-}" | ` + cmd
	}
	code, err := sshRun(ctx, o, cmd, nil, stdout)
	if err != nil {
		return fmt.Errorf("security %s: %w", verb, err)
	}
	if code == 0 {
		return nil
	}
	// SSH, apt ve güvenlik duvarı tanıları adres içerebilir.
	if code == sshTransportFailure {
		if verb == "updates" && value == "install" {
			return errors.New("SSH disconnected. Check apt history before retrying. The upgrade may still be running")
		}
		return errors.New("check the admin SSH connection and try again")
	}
	for _, line := range strings.Split(stderr.String(), "\n") {
		if msg, ok := strings.CutPrefix(line, "security: "); ok {
			return errors.New(msg)
		}
	}
	return errors.New("check the admin SSH account, passwordless sudo and the server logs")
}

// install_updates biriminin kilidi SSH oturumundan bağımsızdır. Sabit
// işlevler dosyadan okunur, systemd komut satırında $ genişletmesi olmaz.
// in_rules adresi tam öğe olarak arar. Okuma hatası yasağın kalktığını göstermez.
// Guard yenilenemese de komut başarılı olabilir. Kurulumda yalnız Docker
// notu için stdout kullanılır. SSH koparsa SIGPIPE alt kabukta kalır.
const remoteSecurity = `set -euo pipefail
export LC_ALL=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
exec 3>&2 2>/dev/null
die() { echo "security: $1" >&3; exit "${2:-1}"; }
limited() { timeout -k 5 "$@" 9>&-; }
lock() {
    exec 9< /etc/kadran
    flock -w 90 9 || die "another change is running. Try again later" 10
}
require_apt() {
    local ID=
    . /etc/os-release
    [[ $ID == debian || $ID == ubuntu ]] && command -v apt-get >/dev/null ||
        die "use a Debian or Ubuntu server with apt"
}
apt() { local seconds=$1; shift; limited "$seconds" apt-get -o DPkg::Lock::Timeout=90 "$@" </dev/null; }
refresh() {
    apt 300 -o APT::Update::Error-Mode=any update >/dev/null || die "check apt sources and retry apt-get update" 11
}
refresh_guard() { limited 30 systemctl restart kadran-guard.service || :; }
docker_note() {
    if grep -qE '^Inst[[:space:]]+(docker-ce|docker\.io)[[:space:]]' <<<"$1"; then
        (echo "note: upgrading Docker can restart your apps, so sites may be unreachable for a short time") || :
    fi
}
reboot_status() {
    if [[ -e /run/reboot-required ]]; then echo "reboot required: yes"; else echo "reboot required: no"; fi
}
updates() {
    local plan
    lock
    refresh
    plan=$(apt 120 -s upgrade) || die "check apt-get -s upgrade on the server" 12
    if [[ $1 == install ]]; then
        if grep -Eq '^(Remv|Purg)[[:space:]]|[1-9][0-9]* to remove' <<<"$plan"; then
            die "upgrade would remove packages. Review apt-get -s upgrade" 13
        fi
        docker_note "$plan"
        exec >/dev/null
        apt 3000 -y --no-remove -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade ||
            die "upgrade failed. Check apt history and dpkg status before retrying" 14
        return
    fi
    awk '
    $1=="Inst" {
        old="-"; i=3
        if ($3 ~ /^\[/) {old=substr($3,2,length($3)-2); i++}
        if ($i !~ /^\(/) exit 1
        ver=substr($i,2)
        sub(/\)$/, "", ver)
        security=0
        for (j=i+1;j<=NF;j++) if (tolower($j) ~ /[-\/]security([,\/:]|$)/) security=1
        print $2,old,"→",ver,(security ? "(security)" : "(regular)")
        n++
    }
    END {print "total:",n+0}' <<<"$plan" || die "check the format of apt-get -s upgrade"
    docker_note "$plan"
}

install_updates() {
    local job rc=0
    job=$(mktemp /run/kadran-upgrade.XXXXXXXX)
    {
        echo 'set -euo pipefail'
        echo 'rm -f -- "$0"'
        echo 'exec 3>&2 2>/dev/null'
        echo 'export LC_ALL=C DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l'
        declare -f die limited lock apt refresh docker_note updates
        echo 'updates install'
    } >"$job"
    limited 3800 systemd-run --quiet --wait --pipe --collect -p RuntimeMaxSec=3600 /bin/bash "$job" </dev/null || rc=$?
    rm -f -- "$job"
    case $rc in
    0) echo "upgrade completed" ;;
    10) die "another change is running. Try again later" ;;
    11) die "check apt sources and retry apt-get update" ;;
    12) die "check apt-get -s upgrade on the server" ;;
    13) die "upgrade would remove packages. Review apt-get -s upgrade" ;;
    *) die "check systemd and apt history before retrying the upgrade" ;;
    esac
}

f2b() { limited 5 fail2ban-client "$@"; }
address() {
    [[ $1 != *%* ]] && limited 5 python3 -I -c 'import ipaddress,sys; print(ipaddress.ip_address(sys.argv[1]))' "$1"
}
read_bans() {
    bans=$(f2b get sshd banip | awk '{for (i=1;i<=NF;i++) print $i}') ||
        die "fail2ban is not running or the sshd jail is disabled. Check fail2ban status"
}
blocked() { grep -Fxq -- "$1" <<<"$bans"; }
firewall() {
    local actions
    actions=$(f2b get sshd actions) || die "check the sshd jail actions"
    case $actions in
    *iptables*) backend=iptables; [[ $1 != *:* ]] || backend=ip6tables ;;
    *) backend=nft ;;
    esac
}
rules() {
    if [[ $backend == nft ]]; then
        limited 5 nft list ruleset
    else
        limited 5 "$backend" -S
    fi
}
read_rules() {
    snapshot=$(rules) || die "cannot read firewall rules. Check the fail2ban action and firewall tools"
}
in_rules() {
    awk -v ip="$1" -v backend="$backend" '
    backend=="nft" {gsub(/[,{}]/," "); for(i=1;i<=NF;i++) if ($i==ip) found=1}
    backend!="nft" && $1=="-A" && $2=="f2b-sshd" && $3=="-s" {
        sub(/\/(32|128)$/, "", $4); if ($4==ip) found=1
    }
    END {exit !found}' <<<"$snapshot"
}
unblock() {
    local attempt
    f2b set sshd unbanip "$1" >/dev/null || die "cannot lift the ban. Check fail2ban logs"
    for ((attempt=0;attempt<4;attempt++)); do
        read_bans
        read_rules
        if ! blocked "$1" && ! in_rules "$1"; then return 0; fi
        sleep 1
    done
    die "the ban remains. Check the sshd jail and firewall rules"
}

jail=/etc/fail2ban/jail.d/zz-kadran-sshd.local
tmp= backup= probe= changed=no
cleanup() {
    local rc=$?
    trap - EXIT
    set +e
    if [[ -n $probe ]]; then
        f2b set sshd unbanip "$probe" >/dev/null
    fi
    if [[ $rc != 0 && $changed == yes ]]; then
        if [[ -n $backup ]]; then
            mv -f "$backup" "$jail" || die "restore the previous Kadran jail from its backup in jail.d"
        else
            rm -f "$jail"
        fi
        f2b reload >/dev/null
    fi
    if [[ -n $tmp ]]; then rm -f "$tmp"; fi
    if [[ -n $backup ]]; then rm -f "$backup"; fi
    exit "$rc"
}
configure_jail() {
    local file ports
    for file in /etc/fail2ban/jail.local /etc/fail2ban/jail.d/*.local; do
        [[ $file != "$jail" && -e $file ]] || continue
        if grep -Eiq '^[[:space:]]*\[[[:space:]]*sshd[[:space:]]*\]' "$file"; then
            echo "keeping existing sshd settings"
            return
        else
            [[ $? == 1 ]] || die "check permissions on fail2ban jail files"
        fi
    done
    ports=$(limited 10 sshd -T | awk '
        $1=="port" {
            if ($2 !~ /^[0-9]+$/ || $2<1 || $2>65535) exit 1
            if (!seen[$2]++) {printf "%s%s",sep,$2; sep=","}
        } END {if (!sep) exit 1}') || die "check SSH ports with sshd -T"
    [[ ! -L $jail ]] || die "replace the Kadran jail symlink with a regular file"
    tmp=$(mktemp "$jail.tmp.XXXXXXXX")
    printf '[sshd]\nenabled = true\nport = %s\n' "$ports" > "$tmp"
    if [[ -e $jail ]]; then
        [[ -f $jail ]] || die "check the Kadran jail file"
        backup=$(mktemp "$jail.bak.XXXXXXXX")
        cp -p "$jail" "$backup"
    fi
    changed=yes
    mv -f "$tmp" "$jail"
    tmp=
}
setup() {
    local peer=$1 candidate i
    local -a packages=()
    require_apt
    if ! command -v fail2ban-client >/dev/null; then
        packages=(fail2ban nftables)
    elif ! command -v nft >/dev/null; then
        packages=(nftables)
    fi
    if (( ${#packages[@]} )); then
        refresh
        apt 600 install -y --no-remove "${packages[@]}" >/dev/null ||
            die "check apt and install fail2ban and nftables"
    fi
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    configure_jail
    limited 60 systemctl enable --now fail2ban >/dev/null || die "check systemctl status fail2ban"
    for ((i=0;i<15;i++)); do
        if f2b ping >/dev/null; then break; fi
        sleep 1
    done
    (( i<15 )) || die "check fail2ban startup logs"
    if [[ $changed == yes ]]; then
        limited 30 fail2ban-client reload >/dev/null || die "check fail2ban configuration and logs"
    fi
    for ((i=0;i<15;i++)); do
        if f2b status sshd >/dev/null; then break; fi
        sleep 1
    done
    (( i<15 )) || die "check that the sshd jail is enabled and running"
    read_bans
    if [[ -n $peer ]]; then
        peer=$(address "$peer") || die "check the SSH connection address"
        if blocked "$peer"; then firewall "$peer"; unblock "$peer"; fi
    fi
    firewall "192.0.2.1"
    read_rules
    for ((i=1;i<255;i++)); do
        candidate=192.0.2.$i
        if [[ $candidate != "$peer" ]] && ! blocked "$candidate"; then
            if ! in_rules "$candidate"; then probe=$candidate; break; fi
        fi
    done
    [[ -n $probe ]] || die "no free test address. Check the sshd bans"
    f2b set sshd banip "$probe" >/dev/null || die "check the sshd jail and test ban permissions"
    for ((i=0;i<6;i++)); do
        read_rules
        if in_rules "$probe"; then break; fi
        sleep 1
    done
    (( i<6 )) || die "fail2ban is running but does not block anything. Check the sshd action and firewall tools"
    unblock "$probe"
    probe=
    echo "fail2ban is running and SSH blocking was verified"
}

case "$1" in
updates)
    require_apt
    if [[ ${2-} == install ]]; then install_updates; else updates plan; fi
    refresh_guard
    reboot_status ;;
bans|unban)
    command -v fail2ban-client >/dev/null || die "fail2ban is not installed. Run kadran security fail2ban"
    if [[ $1 == unban ]]; then
        ip=$(address "$2") || die "enter one IPv4 or IPv6 address without a zone"
        lock
    fi
    read_bans
    if [[ $1 == bans ]]; then
        echo "${bans:-nobody is blocked}"
    elif ! blocked "$ip"; then
        echo "$ip is not blocked"
    else
        firewall "$ip"
        unblock "$ip"
        refresh_guard
        echo "$ip is unblocked"
    fi ;;
fail2ban)
    conn=${SSH_CONNECTION-}
    if [[ -z $conn ]]; then IFS= read -r -t 2 conn || conn=; fi
    lock
    setup "${conn%% *}"
    refresh_guard ;;
*) exit 2 ;;
esac`
