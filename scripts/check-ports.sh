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
echo 'tcp LISTEN 0 128 0.0.0.0:8800 *:* users:(("docker-proxy",pid=6784,fd=3))'
echo 'tcp LISTEN 0 128 127.0.0.1:6379 *:* users:(("redis",pid=6786,fd=3))'
echo 'tcp LISTEN 0 128 [::1]:6380 *:* users:(("redis",pid=6786,fd=3))'
echo 'tcp LISTEN 0 128 127.0.0.1:2228 *:* users:(("sshd",pid=6785,fd=3))'
SH
cat >"$K/systemctl" <<'SH'
#!/usr/bin/env bash
[[ ! -f $K/busfail ]] || exit 1
if [[ -f $K/empty ]]; then echo LoadState=loaded; exit 0; fi
case "$*" in
*sshd.socket*) echo 'Listen=[::]:2224 (Stream)' ;;
*ssh.socket*) echo 'Listen=0.0.0.0:2223 (Stream) 2226 (Stream)' ;;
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
    if grep -q '^table inet' "$K/batch"; then sed -n '1,/^}$/p' "$K/batch" >"$K/table"; fi ;;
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
config() { printf 'port 2221\nlistenaddress [::]:2222\n' >"$K/sshconfig"; }
config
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
for flag in ssfail busfail empty; do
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
id=$(ports hold tcp 3306)
[[ $id =~ ^[0-9a-f]{32}$ && ! -e $PORTS_CONF ]]
grep -Fq 'tcp . 3306 timeout 90s' "$K/batch"
sed -n '/^table inet kadran_ports {$/,/^}$/p' docs/specs/2026-12-29-port-kapatma-design.md | cmp - "$K/table"
cp "$K/table" "$K/base"
SSH_CONNECTION= ports boot
snapshot() { sed "s/flags timeout;/flags timeout; elements = { $1 };/" "$K/base" >"$K/table"; }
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
ports keep "$id"
rm "$K/stagecheck"
[[ $(cat "$K/writes") == x ]]
printf '%s element inet kadran_ports blocked { tcp . 3306 }\n' add delete add | cmp - "$K/batch"
grep -Fxq 'tcp 3306' "$PORTS_CONF"
grep -Fxq 'udp 5050' "$PORTS_CONF"
reject keep "$id"
snapshot 'tcp . 3306'
echo 'port 3306' >>"$K/sshconfig"
out=$(ports list)
[[ $out == *"blocked, but SSH uses it"* && $out == *"out of sync"* ]]
ports boot 2>"$K/log"
grep -q 3306 "$K/log"
grep -q 'udp . 5050' "$K/batch"
if grep -q 'add .*3306' "$K/batch"; then fail "SSH geri yüklendi"; fi
touch "$K/nftfail"
reject open tcp 3306
grep -Fxq 'tcp 3306' "$PORTS_CONF"
rm "$K/nftfail"
ports open tcp 3306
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
