#!/usr/bin/env bash
# Ağ araçları sahte. Linux'ta dosya izinleri, bağ ve flock gerçek.
set -euo pipefail
cd "$(dirname "$0")/.."
export K
K=$(mktemp -d)
trap 'rm -rf "$K"' EXIT
fail() { echo "HATA: $*" >&2; exit 1; }
trap 'fail "satır $LINENO"' ERR
export PORTS_RUN="$K/run" PORTS_CONF="$K/ports.conf"
status=$K/run-status/kadran-ports.status
check_status() {
    [[ -f $status && $(wc -l <"$status") == 1 ]] || fail "tek satırlık durum eksik"
    local version stamp value
    read -r version stamp value <"$status"
    [[ $version == v1 && $stamp =~ ^[0-9]+$ && $value == "blocked=$1" ]] || fail "durum: $(cat "$status")"
    if [[ $OSTYPE == linux* ]]; then
        [[ $(stat -c '%u:%a' "$status") == "$EUID:644" && $(stat -c %a "$K/run-status") == 755 ]]
    fi
}
export NFT_BIN="$K/nft" SSHD_BIN="$K/sshd" SS_BIN="$K/ss" SYSTEMCTL_BIN="$K/systemctl" DOCKER_BIN="$K/docker"
export SSH_CONNECTION="192.0.2.1 1111 192.0.2.2 2227"
cat >"$K/sshd" <<'SH'
#!/usr/bin/env bash
[[ $1 == -T ]] || exit 1
cat "$K/sshconfig"
SH
cat >"$K/ss" <<'SH'
#!/usr/bin/env bash
[[ ! -f $K/ssfail ]] || exit 1
echo 'tcp LISTEN 0 128 *:2225 *:* users:(("sshd",pid=6789,fd=3))'
echo 'tcp LISTEN 0 128 0.0.0.0:3306 *:* users:(("mysqld",pid=6788,fd=4))'
echo 'tcp LISTEN 0 128 [::]:3306 [::]:* users:(("/opt/bin/other",pid=6787,fd=3))'
echo 'udp UNCONN 0 0 [::]:5050 [::]:*'
echo 'tcp LISTEN 0 128 *:9090 *:* users:(("systemd",pid=1,fd=4))'
echo 'tcp LISTEN 0 128 *:2323 *:* users:(("systemd",pid=1,fd=5))'
echo 'tcp LISTEN 0 128 *:1194 *:* users:(("openvpn",pid=4,fd=5))'
echo 'udp UNCONN 0 0 *:53 *:* users:(("named",pid=4,fd=6))'
p=6000
for name in tailscaled charon wireguard-go zerotier-one nebula; do
    echo "udp UNCONN 0 0 *:$p *:* users:((\"$name\",pid=6,fd=4))"
    ((p++))
done
if [[ -f $K/vpn ]]; then echo 'tcp LISTEN 0 128 *:3306 *:* users:(("nebula",pid=9,fd=2))'; fi
echo 'tcp LISTEN 0 128 0.0.0.0:8800 *:* users:(("docker-proxy",pid=6784,fd=3))'
echo 'tcp LISTEN 0 128 127.0.0.1:6379 *:* users:(("redis",pid=6786,fd=3))'
echo 'tcp LISTEN 0 128 [::1]:6380 *:* users:(("redis",pid=6786,fd=3))'
echo 'tcp LISTEN 0 128 127.0.0.1:2228 *:* users:(("sshd",pid=6785,fd=3))'
SH
cat >"$K/systemctl" <<'SH'
#!/usr/bin/env bash
[[ ! -f $K/busfail ]] || exit 1
case "$*" in
"list-units --type=socket --plain --no-legend --all")
    [[ ! -f $K/listfail ]] || exit 1
    echo x >>"$K/discoveries"
    # sshd.socket listede olmasa bile ayrıca sorgulanmalı.
    for s in ssh admin per-connection cockpit local; do echo "$s.socket loaded active listening test"; done
    exit 0 ;;
"cat gateway.service"|"cat per-connection@.service")
    [[ ! -f $K/catfail ]] || exit 1
    echo ExecStart=/usr/sbin/sshd; exit 0 ;;
"cat cockpit.service") echo ExecStart=/usr/lib/cockpit; exit 0 ;;
"cat ssh.service"|"cat sshd.service") echo ExecStart=/usr/sbin/sshd; exit 0 ;;
*admin.socket*) printf 'Listen=[::]:2323 (Stream) 2324 (Stream) 2325 (Datagram)\nAccept=no\nTriggers=gateway.service\n' ;;
*per-connection.socket*) printf 'Listen=*:2326 (Stream)\nAccept=yes\nTriggers=\n' ;;
*cockpit.socket*) printf 'Listen=[::]:9090 (Stream)\nAccept=no\nTriggers=cockpit.service\n' ;;
*local.socket*) echo 'Listen=/run/private:6666 (Stream)' ;;
*sshd.socket*) echo 'Listen=[::]:2224 (Stream)' ;;
*ssh.socket*) if [[ ! -f $K/empty ]]; then echo 'Listen=0.0.0.0:2223 (Stream) 2226 (Stream)'; fi ;;
*) exit 1 ;;
esac
echo LoadState=loaded
SH
cat >"$K/docker" <<'SH'
#!/usr/bin/env bash
echo '0.0.0.0:8800->80/tcp, [::]:8800->80/tcp, 1234/tcp, 0.0.0.0:8801-8802->81-82/udp, 127.0.0.1:8803->83/tcp, [::1]:8804->84/tcp'
SH
cat >"$K/nft" <<'SH'
#!/usr/bin/env bash
set -eu
case "$*" in
"list tables") if [[ -e $K/table ]]; then echo 'table inet kadran_ports'; fi ;;
"-n list table inet kadran_ports") cat "$K/table" ;;
"-f -")
    cat >"$K/batch"
    if [[ -e $K/stagecheck ]]; then
        grep -Fxq "tcp 3306" "$PORTS_CONF" || exit 1
    fi
    echo x >>"$K/writes"
    [[ ! -e $K/nftfail ]] || exit 1
    if grep -q '^table inet' "$K/batch"; then sed -n '1,/^}$/p' "$K/batch" >"$K/table"; fi
    if [[ -f $K/after ]]; then mv "$K/after" "$K/table"; fi ;;
*) exit 1 ;;
esac
SH
chmod +x "$K"/{nft,sshd,ss,systemctl,docker}
if [[ $OSTYPE == msys* ]]; then
    export FLOCK_BIN=true
fi

ports() { bash deploy/ports/kadran-ports.sh "$@"; }
reject() {
    if ports "$@" >"$K/out" 2>"$K/err"; then fail "kabul edildi: $*"; fi
}
config() { printf 'PoRt 2221\nListenAddress [::]:2222\n' >"$K/sshconfig"; }
config
out=$(ports list)
grep -Fxq '9090/tcp systemd open' <<<"$out"
grep -Fxq '2323/tcp systemd protected' <<<"$out"
grep -Fxq '5050/udp - protected' <<<"$out"
grep -Fxq '1194/tcp openvpn protected' <<<"$out"
grep -Fxq '53/udp named open' <<<"$out"
for p in 2323 2324 2326; do reject hold tcp "$p"; done
for p in 5050 6000 6001 6002 6003 6004; do
    reject hold udp "$p"
    grep -Fxq 'ports: this port may carry a VPN connection' "$K/err"
done
reject hold tcp 1194
grep -Fxq 'ports: this port may carry a VPN connection' "$K/err"
for p in 22 80 443 2221 2222 2223 2224 2225 2226 2227 2228; do
    reject hold tcp "$p"
    reject hold udp "$p"
done
for p in 0 -1 +1 022 65536 '2;id'; do reject hold tcp "$p"; reject open udp "$p"; done
reject hold sctp 123
reject open TCP 123
: >"$K/sshconfig"
reject hold tcp 3306
echo 'port wrong' >"$K/sshconfig"
reject hold tcp 3306
config
for flag in ssfail busfail empty listfail catfail; do
    touch "$K/$flag"; reject hold tcp 3306; rm "$K/$flag"
done
[[ ! -f $K/writes ]]
SSH_CONNECTION= reject hold tcp 3306
NFT_BIN="$K/absent" reject hold tcp 3306
grep -qi 'install nftables first' "$K/err"
out=$(NFT_BIN="$K/absent" ports list)
[[ $out == *"Kernel state unknown"* ]]
[[ $out == *other* && $out != */opt/bin* ]]
[[ $out == *3306/tcp*mysqld* && $out == *2225/tcp*protected* && $out == *5050/udp* && $out == *8800/tcp* && $out == *8802/udp* && $out != *1234/tcp* && $out != *6788* && $out != *0.0.0.0* ]]
[[ $out != *6379* && $out != *6380* && $out != *8803* && $out != *8804* && $out != *2228* ]] # yalnız loopback

echo 'table inet kadran_ports { }' >"$K/table"
reject hold tcp 3306
[[ ! -f $K/writes ]]
rm "$K/table"
: >"$K/discoveries"
id=$(ports hold tcp 3306)
[[ $(cat "$K/discoveries") == x ]]
check_status -
[[ $id =~ ^[0-9a-f]{32}$ && ! -e $PORTS_CONF ]]
grep -Fq 'tcp . 3306 timeout 90s' "$K/batch"
sed -n '/^table inet kadran_ports {$/,/^}$/p' docs/specs/2026-12-29-port-kapatma-design.md | cmp - "$K/table"
cp "$K/table" "$K/base"
SSH_CONNECTION= ports boot
snapshot() { sed "s/flags timeout;/flags timeout; elements = { $1 };/" "$K/base" >"$K/table"; }
after() { sed "s/flags timeout;/flags timeout; elements = { $1 };/" "$K/base" >"$K/after"; }
reject keep "$id"
snapshot '6 . 3306 timeout 1m30s expires 1m'
sed 's/chain forwarded/chain foreign/' "$K/table" >"$K/broken"
mv "$K/broken" "$K/table"
reject keep "$id"
snapshot '6 . 3306 timeout 1m30s expires 1m'
[[ $(ports list) == *"3306/tcp mysqld,other blocked (waiting for confirmation)"* ]]
[[ $(ports list) == *"8800/tcp Docker open"* ]]
reject keep ffffffffffffffffffffffffffffffff
SSH_CONNECTION= reject keep "$id"
snapshot '6 . 3306'
reject keep "$id"
snapshot '6 . 3306 timeout 1m30s expires 1m'
# nft liste çıktısında küme satırları noktalı virgülsüz ve öncelik sayısal olabilir.
sed -e 's/inet_service;/inet_service/' -e 's/timeout; elements/timeout elements/' \
    -e 's/filter - 10/-10/g' "$K/table" >"$K/numeric"
mv "$K/numeric" "$K/table"
echo 'port 3306' >>"$K/sshconfig"
reject keep "$id"
config
touch "$K/vpn"
reject keep "$id"
grep -Fq 'VPN connection' "$K/err"
rm "$K/vpn"
cp "$PORTS_RUN/pending" "$K/saved"
echo "$id tcp 3306 1" >"$PORTS_RUN/pending"
reject keep "$id"
cp "$K/saved" "$PORTS_RUN/pending"
echo 'udp 5050' >"$PORTS_CONF"
chmod 600 "$PORTS_CONF"
: >"$K/writes"
touch "$K/nftfail"
reject keep "$id"
[[ $(cat "$PORTS_CONF") == 'udp 5050' && $(cat "$K/writes") == x ]]
rm "$K/nftfail"
: >"$K/stagecheck"
: >"$K/writes"
echo -e '#!/usr/bin/env bash\nexit 1' >"$K/mv"
chmod +x "$K/mv"
PATH="$K:$PATH" reject keep "$id"
# Liste yazılamadıysa çekirdeğe hiç dokunulmaz: engel süreyle kalkar.
[[ $(cat "$PORTS_CONF") == 'udp 5050' && ! -s "$K/writes" ]]
# Taşıma başarılı bildirilse de geçici dosya duruyorsa onay tamamlanmadı.
echo -e '#!/usr/bin/env bash\nexit 0' >"$K/mv"
PATH="$K:$PATH" reject keep "$id"
[[ ! -s "$K/writes" ]]
rm "$K/mv"
: >"$K/writes"
after '6 . 3306, 17 . 5050 timeout 90s expires 1m'
: >"$K/discoveries"
ln "$status" "$K/previous"
ports keep "$id"
[[ $(cat "$K/discoveries") == x ]]
grep -q ' blocked=-$' "$K/previous"
check_status tcp/3306
rm "$K/stagecheck"
[[ $(cat "$K/writes") == x ]]
printf '%s element inet kadran_ports blocked { tcp . 3306 }\n' add delete add | cmp - "$K/batch"
grep -Fxq 'tcp 3306' "$PORTS_CONF"
grep -Fxq 'udp 5050' "$PORTS_CONF"
reject keep "$id"
snapshot 'tcp . 3306, 6 . 2326 timeout 90s expires 12s'
echo 'port 3306' >>"$K/sshconfig"
out=$(ports list)
[[ $out == *"blocked, but SSH uses it"* && $out == *"out of sync"* ]]
: >"$K/writes"
after '17 . 5050'
ports boot 2>"$K/log"
check_status udp/5050
[[ $(cat "$K/writes") == x ]]
grep -q 3306 "$K/log"
grep -q 'udp . 5050' "$K/batch"
printf '%s element inet kadran_ports blocked { tcp . 3306 }\n' add delete | cmp - <(grep 3306 "$K/batch")
printf '%s element inet kadran_ports blocked { tcp . 2326 }\n' add delete | cmp - <(grep 2326 "$K/batch")
snapshot 'tcp . 3306'
touch "$K/nftfail"
reject open tcp 3306
check_status udp/5050
grep -Fxq 'tcp 3306' "$PORTS_CONF"
rm "$K/nftfail"
cp "$K/base" "$K/after"
ports open tcp 3306
check_status -
[[ $(cat "$PORTS_CONF") == 'udp 5050' ]]
grep -q 'delete element .*tcp . 3306' "$K/batch"
config
cp "$K/base" "$K/table"
old=$(ports hold udp 1122)
new=$(ports hold udp 1123)
snapshot '17 . 1122 timeout 90s expires 80s, 17 . 1123 timeout 90s expires 80s'
reject keep "$old"
ports open udp 1123
reject keep "$new"
for p in 9090 2325 6666 5050; do ports hold tcp "$p" >/dev/null; done
ports hold udp 53 >/dev/null
# Kaybolan tablo yeniden kurulur. Kaydedilmiş ama çekirdekte olmayan kayıt görünmez.
rm "$K/table"
ports boot
grep -q '^table inet kadran_ports' "$K/batch"
grep -Fq 'udp . 5050' "$K/batch"
check_status -
many= expected=
for p in {4001..4065}; do
    echo "tcp $p" >>"$PORTS_CONF"
    many="${many:+$many, }6 . $p"
    if (( p <= 4064 )); then expected="${expected:+$expected,}tcp/$p"; fi
done
after "$many"
ports boot
check_status "$expected more=1"
after "${many%,*}"
ports boot
check_status "$expected"
if [[ $OSTYPE == linux* ]]; then
    [[ $(stat -c %a "$PORTS_CONF") == 600 ]]
    (exec 8>"$PORTS_RUN/lock"; flock 8; reject hold udp 9900)
    grep -q 'another port change' "$K/err"
    mv "$PORTS_CONF" "$K/real"
    ln -s "$K/real" "$PORTS_CONF"
    reject boot; reject hold tcp 3306; reject open udp 5050
    rm "$PORTS_CONF"
fi
for line in 'tcp 0' 'tcp 99999' 'tcp 1 extra' 'udp 2;id' 'x 42' ''; do
    echo "$line" >"$PORTS_CONF"
    reject boot; reject hold tcp 3306; reject open udp 5050
done
echo "Port denetimleri geçti."
