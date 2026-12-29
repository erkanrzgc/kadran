#!/usr/bin/env bash
# Yalnız kendi tablomuzu yönetiriz. SSH oturumu koparsa ilk engeli
# çekirdeğin süresi kaldırır; istemcinin geri bağlanması gerekmez.
set -euo pipefail
umask 077
export LC_ALL=C

PORTS_RUN=${PORTS_RUN:-/run/kadran-ports}
PORTS_CONF=${PORTS_CONF:-/etc/kadran/ports.conf}
NFT_BIN=${NFT_BIN:-/usr/sbin/nft}
SSHD_BIN=${SSHD_BIN:-/usr/sbin/sshd}
SS_BIN=${SS_BIN:-/usr/bin/ss}
SYSTEMCTL_BIN=${SYSTEMCTL_BIN:-/usr/bin/systemctl}
DOCKER_BIN=${DOCKER_BIN:-/usr/bin/docker}
FLOCK_BIN=${FLOCK_BIN:-flock}
pending=$PORTS_RUN/pending
status_dir=${PORTS_RUN}-status

die() { echo "ports: $1" >&2; exit 1; }
port_ok() { [[ $1 =~ ^[1-9][0-9]{0,4}$ && $1 -le 65535 ]]; }
pair_ok() { [[ $1 == tcp || $1 == udp ]] && port_ok "$2"; }

rules() {
    cat <<'NFT'
table inet kadran_ports {
  set blocked { type inet_proto . inet_service; flags timeout; }
  chain inbound {
    type filter hook input priority filter - 10; policy accept;
    iifname != "lo" tcp flags & (fin | syn | rst | ack) == syn meta l4proto . th dport @blocked counter drop
    iifname != "lo" meta l4proto udp ct state new meta l4proto . th dport @blocked counter drop
  }
  chain forwarded {
    type filter hook forward priority filter - 10; policy accept;
    ct state new ct status dnat meta l4proto . ct original proto-dst @blocked counter drop
  }
}
NFT
}

declare -A saved=() live=() ssh=() vpn=() listeners=()
read_config() {
    local line
    [[ ! -L $PORTS_CONF ]] || die "ports.conf must not be a symlink"
    [[ -e $PORTS_CONF ]] || return 0
    [[ -f $PORTS_CONF && -r $PORTS_CONF ]] || die "cannot read ports.conf"
    if [[ $OSTYPE == linux* ]]; then
        [[ $(stat -c '%u:%a' "$PORTS_CONF") == "$EUID:600" ]] || die "check ports.conf ownership and mode (0600)"
    fi
    while IFS= read -r line || [[ -n $line ]]; do
        [[ $line =~ ^(tcp|udp)' '([0-9]+)$ ]] && port_ok "${line#* }" || die "invalid entry in ports.conf"
        saved[$line]=1
    done <"$PORTS_CONF"
}

protect() {
    port_ok "$1" || die "cannot identify the SSH port"
    ssh[$1]=1
}
protected() {
    local port=${1#* }
    [[ $port == 22 || $port == 80 || $port == 443 || -n ${ssh[$port]-} || -n ${vpn[$1]-} ]]
}

# Standart soketler henüz yüklenmemiş olsa da sorgulanır. Özel
# soketlerde yalnız TCP dinleyicisi olanların hizmetini okumak yeterli.
discover_sockets() {
    local units unit rest data line addr accept text
    local entry='^([^(]+)[[:space:]]+\(([^)]+)\)[[:space:]]*(.*)$'
    local -A sockets=([ssh.socket]=1 [sshd.socket]=1)
    local -a ports triggers
    units=$("$SYSTEMCTL_BIN" list-units --type=socket --plain --no-legend --all) ||
        die "cannot list systemd sockets"
    while read -r unit rest; do
        [[ -n $unit ]] || continue
        [[ $unit == *.socket ]] || die "cannot parse systemd socket list"
        sockets[$unit]=1
    done <<<"$units"
    for unit in "${!sockets[@]}"; do
        data=$("$SYSTEMCTL_BIN" show -p LoadState -p Listen -p Accept -p Triggers "$unit") ||
            die "cannot inspect systemd socket"
        [[ $data != *LoadState=not-found* ]] || continue
        [[ $data == *LoadState=loaded* || $data == *LoadState=masked* ]] || die "unknown socket state"
        ports=()
        triggers=()
        accept=no
        while IFS= read -r line; do
            case $line in
                Accept=*) accept=${line#Accept=} ;;
                Triggers=*) read -ra triggers <<<"${line#Triggers=}" ;;
                Listen=*)
                    rest=${line#Listen=}
                    while [[ $rest =~ $entry ]]; do
                        addr=${BASH_REMATCH[1]}
                        rest=${BASH_REMATCH[3]}
                        [[ ${BASH_REMATCH[2]} == Stream ]] || continue
                        case $addr in /*|@*|vsock:*) continue ;; esac
                        ports+=("${addr##*:}")
                    done
                    [[ -z $rest ]] || die "cannot parse systemd socket" ;;
            esac
        done <<<"$data"
        if [[ $unit == ssh.socket || $unit == sshd.socket ]]; then
            (( ${#ports[@]} )) || [[ $data == *LoadState=masked* ]] || die "missing SSH socket listener"
        else
            (( ${#ports[@]} )) || continue
            if [[ $accept == yes ]]; then
                triggers=("${unit%.socket}@.service")
            elif (( ! ${#triggers[@]} )); then
                triggers=("${unit%.socket}.service")
            fi
            text=$("$SYSTEMCTL_BIN" cat "${triggers[@]}") || die "cannot inspect socket service"
            [[ ${text,,} == *sshd* ]] || continue
        fi
        for addr in "${ports[@]}"; do protect "$addr"; done
    done
}

discover() {
    local cfg key addr rest found=0 rows proto port name yer
    cfg=$("$SSHD_BIN" -T) || die "cannot read sshd configuration"
    while read -r key addr rest; do
        case "${key,,}" in
            port) protect "$addr"; found=1 ;;
            listenaddress) protect "${addr##*:}" ;;
        esac
    done <<<"$cfg"
    (( found )) || die "missing SSH port in sshd configuration"
    discover_sockets
    if [[ -n ${SSH_CONNECTION-} ]]; then
        read -r _ _ _ port rest <<<"$SSH_CONNECTION"
        protect "$port"
    fi

    # Yalnız yerel port ve süreç adı çıkar. ss'in adresi, PID'si ve
    # tanımlayıcıları kullanıcı çıktısına girmez. Yalnız loopback dinleyen
    # port dışarıya kapalıdır: listelenmez, sshd ise yine de korunur.
    rows=$("$SS_BIN" -H -lntup | awk '
        $1=="tcp" || $1=="udp" {
            p=$5; sub(/^.*:/,"",p)
            yer=($5 ~ /^(127\.|\[::1\]|\[::ffff:127\.)/) ? "local" : "any"
            names=substr($0,index($0,"users:"))
            seen=0
            while(match(names, /"[^"]*"/)) {
                name=substr(names,RSTART+1,RLENGTH-2)
                names=substr(names,RSTART+RLENGTH)
                sub(/^.*\//,"",name)
                if (name !~ /^[a-zA-Z0-9_.+-]+$/) name="-"
                print $1,p,name,yer
                seen=1
            }
            if (!seen) print $1,p,"-",yer
            count++
        }
        END {if(!count) exit 1}') || die "cannot inspect listening ports"
    while read -r proto port name yer; do
        pair_ok "$proto" "$port" || die "invalid listener"
        [[ $name != docker-proxy ]] || name=Docker
        if [[ $name == sshd || $name == sshd-session ]]; then protect "$port"; fi
        # boot kısıtlı birimde çalışır. Süreç adlarını göremediğinde
        # bütün UDP dinleyicilerini çekirdek VPN'i sanmamak için bu
        # denetimi yalnız list, hold ve keep sırasında yap.
        if [[ $1 != boot ]]; then
            case $name in
                openvpn|tailscaled|charon|wireguard-go|zerotier-one|nebula) vpn["$proto $port"]=1 ;;
                -) if [[ $proto == udp ]]; then vpn["$proto $port"]=1; fi ;;
            esac
        fi
        [[ $yer == local ]] || listener "$proto $port" "$name"
    done <<<"$rows"
}

listener() {
    local prev=${listeners[$1]-}
    case ",$prev," in
        *",$2,"*) return ;;
    esac
    listeners[$1]="${prev:+$prev,}$2"
}

docker_ports() {
    local ports line proto start end p
    [[ -x $DOCKER_BIN ]] || return 0
    ports=$("$DOCKER_BIN" ps --format '{{.Ports}}') || { echo "Warning: cannot list Docker ports"; return 0; }
    while IFS= read -r line; do
        [[ $line =~ ^(.*):([0-9]+)(-([0-9]+))?-\>[0-9-]+/(tcp|udp)$ ]] || continue
        start=${BASH_REMATCH[2]}
        end=${BASH_REMATCH[4]:-$start}
        proto=${BASH_REMATCH[5]}
        case ${BASH_REMATCH[1]} in 127.*|::1|'[::1]') continue ;; esac
        port_ok "$start" && port_ok "$end" || continue
        for ((p=start;p<=end;p++)); do listener "$proto $p" Docker; done
    done <<<"${ports//, /$'\n'}"
}

# -n, hizmet adları yerine port numarası verir. Aynı adlı yabancı
# tablonun kümelerine ekleme yapma. Yalnız blocked öğelerini ayrıştır.
snapshot() {
    local tables table pairs proto port kind
    live=()
    exists=0
    tables=$("$NFT_BIN" list tables) || die "cannot list nftables tables"
    grep -Fxq 'table inet kadran_ports' <<<"$tables" || return 0
    table=$("$NFT_BIN" -n list table inet kadran_ports) || die "cannot inspect the port table"
    pairs=$(awk '
        {s=s " " $0}
        END {
            gsub(/[[:space:]]+/," ",s)
            if (s !~ /set blocked \{ type inet_proto \. inet_service;? flags timeout/ ||
                s !~ /chain inbound \{ type filter hook input priority (-10|filter - 10); policy accept;[^}]*@blocked[^}]*@blocked/ ||
                s !~ /chain forwarded \{ type filter hook forward priority (-10|filter - 10); policy accept;[^}]*@blocked/) exit 1
            sub(/^.*set blocked \{ /,"",s)
            sub(/\}.*/,"",s)
            if (s !~ /elements = \{/) exit 0
            sub(/^.*elements = \{ */,"",s)
            n=split(s,a,",")
            for (i=1;i<=n;i++) {
                split(a[i],b," ")
                proto=b[1]
                if (proto=="6") proto="tcp"
                if (proto=="17") proto="udp"
                if (b[2]!=".") exit 1
                print proto,b[3],(a[i] ~ / (timeout|expires) / ? "timed" : "fixed")
            }
        }' <<<"$table") || die "unexpected kadran_ports table"
    exists=1
    while read -r proto port kind; do
        [[ -n $proto ]] || continue
        pair_ok "$proto" "$port" || die "unexpected blocked element"
        live["$proto $port"]=$kind
    done <<<"$pairs"
}

list_ports() {
    local key port state sync
    docker_ports
    for key in "${!saved[@]}" "${!live[@]}"; do
        listeners[$key]=${listeners[$key]:--}
    done
    for key in "${!listeners[@]}"; do
        port=${key#* }
        state=open
        sync=
        if [[ -n ${live[$key]-} ]]; then
            state=blocked
            if [[ -n ${ssh[$port]-} ]]; then state="blocked, but SSH uses it"; fi
            if [[ ${live[$key]} == timed ]]; then sync=" (waiting for confirmation)"
            elif [[ -z ${saved[$key]-} ]]; then sync=" (out of sync)"; fi
        else
            if protected "$key"; then state=protected; fi
            if [[ -n ${saved[$key]-} ]]; then sync=" (out of sync)"; fi
        fi
        printf '%s/%s %s %s%s\n' "$port" "${key% *}" "${listeners[$key]}" "$state" "$sync"
    done | sort -n
}

element() {
    printf '%s element inet kadran_ports blocked { %s . %s%s }\n' "$1" "${2% *}" "${2#* }" "${3-}"
}

# Süre işlem sırasında dolsa da silinecek bir öğe olsun. Üç satır
# çekirdeğe aynı işlemde gider.
replace_element() {
    element add "$1"
    element delete "$1"
    element add "$1" "${2-}"
}

apply() { "$NFT_BIN" -f - || die "cannot apply nftables rules"; }
init_table() { if (( !exists )); then rules; fi; }

tmp=
cleanup() {
    if [[ -n $tmp && -e $tmp ]]; then
        rm -f -- "$tmp"
    fi
}

stage() {
    local key
    tmp=$(mktemp "$PORTS_CONF.tmp.XXXXXXXX")
    for key in "${!saved[@]}"; do echo "$key"; done | sort >"$tmp"
}
commit_file() {
    mv -fT -- "$tmp" "$PORTS_CONF" || die "cannot replace ports.conf"
    [[ ! -e $tmp ]] || die "ports.conf was not replaced"
    tmp=
}

check_close() {
    protected "$*" || return 0
    [[ -z ${vpn[$*]-} ]] || die "this port may carry a VPN connection"
    die "this port is protected"
}

hold() {
    local id expires
    check_close "$@"
    [[ ${live[$*]-} != timed ]] || die "this port is waiting for a confirmation. Try again in 90 seconds"
    [[ -z ${live[$*]-} ]] || die "this port is already blocked"
    id=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
    [[ $id =~ ^[a-f0-9]{32}$ ]] || die "cannot create confirmation"
    expires=$(( $(date +%s) + 90 ))
    { init_table; element add "$*" " timeout 90s"; } | apply
    tmp=$(mktemp "$pending.XXXXXXXX")
    echo "$id $* $expires" >"$tmp"
    mv -fT -- "$tmp" "$pending"
    tmp=
    echo "$id"
}

keep() {
    local id proto port expires extra key onceki
    [[ $1 =~ ^[a-f0-9]{32}$ && -f $pending && ! -L $pending ]] &&
        read -r id proto port expires extra <"$pending" &&
        [[ $id == "$1" && -z $extra && $expires =~ ^[1-9][0-9]{0,10}$ ]] &&
        pair_ok "$proto" "$port" || die "invalid port confirmation"
    key="$proto $port"
    check_close "$proto" "$port"
    [[ ${live[$key]-} == timed ]] || die "temporary block not found"
    onceki=${saved[$key]-}
    saved[$key]=1
    stage
    [[ $(date +%s) -lt $expires ]] || die "port confirmation expired"
    # Önce liste, sonra çekirdek. Arada ölürse engel süreyle kalkar, `list`
    # uyumsuzluğu gösterir, açılışta yeniden kurulur: SSH bu porttan bağımsız
    # olduğunu ikinci bağlantıyla zaten kanıtladı.
    trap '' HUP INT TERM
    commit_file
    if ! replace_element "$key" | "$NFT_BIN" -f - >&2; then
        [[ -n $onceki ]] || unset 'saved[$key]'
        stage
        commit_file
        die "cannot apply nftables rules. The block is temporary"
    fi
    rm -f -- "$pending"
    echo "$port/$proto blocked"
}

open_port() {
    local id proto port rest
    unset 'saved[$*]'
    stage
    if [[ -n ${live[$*]-} ]]; then
        { element add "$*"; element delete "$*"; } | apply
    fi
    commit_file
    if [[ -f $pending ]] && read -r id proto port rest <"$pending" && [[ "$proto $port" == "$*" ]]; then
        rm -f -- "$pending"
    fi
    echo "Kadran block removed for $2/$1"
}

boot() {
    local key
    {
        init_table
        for key in "${!live[@]}"; do
            if protected "$key"; then
                element add "$key"
                element delete "$key"
            fi
        done
        for key in "${!saved[@]}"; do
            if protected "$key"; then
                echo "ports: skipping protected port $key" >&2
            elif [[ ${live[$key]-} == timed ]]; then
                replace_element "$key"
            else
                element add "$key"
            fi
        done
    } | apply
}

# Aynı kilit altında çekirdeği yeniden oku. Eksik ya da hâlâ süreli
# bir öğeyi kalıcı engel olarak yayımlama.
write_status() {
    local key stamp
    snapshot
    stamp=$(date +%s)
    tmp=$(mktemp "$status_dir/.status.XXXXXXXX")
    for key in "${!saved[@]}"; do
        if [[ ${live[$key]-} == fixed ]]; then echo "$key"; fi
    done | sort -k1,1 -k2,2n | awk -v stamp="$stamp" '
        NR <= 64 { ports = ports (NR > 1 ? "," : "") $1 "/" $2 }
        END { print "v1 " stamp " blocked=" (NR ? ports : "-") (NR > 64 ? " more=1" : "") }
    ' >"$tmp"
    chmod 0644 "$tmp"
    mv -fT -- "$tmp" "$status_dir/kadran-ports.status"
    tmp=
}

main() {
    local action=${1-}
    case $action in
        hold|open) [[ $# == 3 ]] && pair_ok "$2" "$3" || die "expected tcp or udp and a port from 1 to 65535" ;;
        keep) [[ $# == 2 ]] || die "expected a confirmation" ;;
        list|boot) [[ $# == 1 ]] || die "unexpected argument" ;;
        *) die "expected list, hold, keep, open or boot" ;;
    esac
    mkdir -p "$PORTS_RUN"
    exec 9>"$PORTS_RUN/lock"
    "$FLOCK_BIN" -w 10 9 || die "another port change is running"
    if [[ $action != list ]]; then
        # RuntimeDirectory iki dizini de 0700 açar. Yalnız durum
        # dizinini okunabilir yap, pending ve kilit özel kalsın.
        mkdir -p "$status_dir"
        chmod 0755 "$status_dir"
    fi
    trap cleanup EXIT
    trap 'exit 1' HUP INT TERM
    read_config
    if [[ ! -x $NFT_BIN ]]; then
        [[ $action == list ]] || die "install nftables first"
        echo "Warning: nftables unavailable. Kernel state unknown"
        discover "$action"
        list_ports
        return
    fi
    if [[ $action == hold || $action == keep ]]; then
        [[ -n ${SSH_CONNECTION-} ]] || die "cannot identify the current SSH connection"
    fi
    if [[ $action != open ]]; then discover "$action"; fi
    # Keşif süresince geçici öğenin süresi dolmuş olabilir.
    snapshot
    case $action in
        hold) hold "$2" "$3" ;;
        keep) keep "$2" ;;
        open) open_port "$2" "$3" ;;
        list) list_ports; return ;;
        boot) boot ;;
    esac
    write_status
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
    main "$@"
fi
