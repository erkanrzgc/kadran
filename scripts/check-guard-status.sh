#!/usr/bin/env bash
# Gerçek okuyucu, sahte günlükler ve PATH'ten gelen sahte komutlar.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C TZ=UTC
K=$(mktemp -d)
export K
trap 'rm -rf "$K"' EXIT
export STATE_DIRECTORY="$K/state" CGROUP_KOK="$K/cg" FAIL2BAN_LOG="$K/log"
export FAIL2BAN_BIN="$K/bin/fail2ban-server" APT_GET="$K/bin/apt-get"
export APT_LISTS="$K/lists" DPKG_STATUS="$K/dpkg" REBOOT_REQUIRED="$K/reboot"
mkdir -p "$STATE_DIRECTORY" "$K/bin" "$CGROUP_KOK/fail2ban.service" "$APT_LISTS"
export PATH="$K/bin:$PATH"
events="$CGROUP_KOK/fail2ban.service/cgroup.events"
echo 'populated 1' > "$events"
touch "$REBOOT_REQUIRED" "$DPKG_STATUS" "$FAIL2BAN_BIN"
touch -d '@1699998999' "$APT_LISTS/Packages"
touch -d '@1699999000' "$APT_LISTS"
cat > "$K/bin/journalctl" <<'FAKE'
#!/usr/bin/env bash
[[ "$*" == *"-t sshd -t sshd-session"* && "$*" == *"--since @"* && "$*" == *"-o cat"* ]] || exit 1
if [[ -e "$K/denied" ]]; then echo 'No journal files were opened due to insufficient permissions.' >&2; exit 0; fi
cat "$K/ssh"
if [[ -e "$K/error" ]]; then echo '192.0.2.1' >&2; exit 124; fi
FAKE
cat > "$K/bin/ss" <<'FAKE'
#!/usr/bin/env bash
cat "$K/ss"
if [[ -e "$K/error" ]]; then echo '192.0.2.1' >&2; exit 1; fi
FAKE
cat > "$APT_GET" <<'FAKE'
#!/usr/bin/env bash
[[ "$*" == "-s upgrade" && "$LC_ALL" == C ]] || exit 1
echo x >> "$K/calls"
echo 'Inst openssl [1] (2 Ubuntu:24.04/noble-security [amd64])'
echo 'Inst x [1] (2 Debian-Security:13/stable-security [amd64])'
echo 'Inst security-tool [1] (2 Ubuntu:24.04/noble-updates [amd64])'
if [[ -e "$K/error" ]]; then exit 100; fi
echo '3 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.'
FAKE
chmod +x "$K/bin/"*
cat > "$K/ssh" <<'LOG'
Invalid user guest from 192.0.2.1 port 10
Failed password for invalid user guest from 192.0.2.1 port 10 ssh2
Connection closed by invalid user guest 192.0.2.1 port 10 [preauth]
Failed password for root from 192.0.2.1 port 11 ssh2
Accepted publickey for root from 192.0.2.1 port 11 ssh2: ED25519 SHA256:x
Invalid user a b port 9 from 192.0.2.1 port 12
Connection closed by authenticating user root 192.0.2.1 port 13 [preauth]
Disconnected from authenticating user root 192.0.2.1 port 13 [preauth]
Connection reset by authenticating user root 192.0.2.1 port 14 [preauth]
Connection closed by 192.0.2.1 port 15 [preauth]
Accepted publickey for root from 192.0.2.1 port 16 ssh2: ED25519 SHA256:x
Disconnected from user root 192.0.2.1 port 16
LOG
cat > "$K/ss" <<'LOG'
udp UNCONN 0 0 *:443 *:*
tcp LISTEN 0 128 [::]:80 [::]:*
tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:*
tcp LISTEN 0 128 [::]:22 [::]:*
tcp LISTEN 0 128 127.42.0.1:1 *:*
tcp LISTEN 0 128 [::1]:2 *:*
tcp LISTEN 0 128 0.0.0.0%lo:3 *:*
tcp LISTEN 0 128 [::ffff:127.0.0.1]:4 *:*
tcp LISTEN 0 128 [0:0:0:0:0:0:0:1]:5 *:*
tcp LISTEN 0 128 [::1%lo]:6 *:*
tcp LISTEN 0 128 [::ffff:7f01:abcd]:7 *:*
LOG
# 1700000000 = 2023-11-14 22:13:20 UTC.
cat > "$FAIL2BAN_LOG.1" <<'LOG'
2023-11-13 20:00:00,100 fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.8
2023-11-14 02:00:00,100 fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.1
2023-11-14 02:00:01,100 fail2ban.actions [1]: ERROR Failed to execute ban jail 'sshd' action
LOG
cat > "$FAIL2BAN_LOG" <<'LOG'
2023-11-14 10:00:00,100 fail2ban.server [2]: INFO Starting Fail2ban v1.0
2023-11-14 10:00:01,100 fail2ban.jail [2]: INFO Jail 'sshd' started
2023-11-14 10:00:02,100 fail2ban.actions [2]: NOTICE [sshd] Restore Ban 192.0.2.1
2023-11-14 10:00:03,100 fail2ban.actions [2]: NOTICE [sshd] Ban 192.0.2.2
2023-11-14 10:00:04,100 fail2ban.actions [2]: NOTICE [sshd] Unban 192.0.2.2
2023-11-14 10:00:05,100 fail2ban.actions [2]: NOTICE [mail] Ban 192.0.2.5
LOG
# shellcheck source=/dev/null
source deploy/guard/kadran-guard.sh
now=1700000000
kos() {
    ( main "$now" ) > "$K/out" 2> "$K/err"
    if grep -rFq '192.0.2.' "$K/out" "$K/err" "$STATE_DIRECTORY"; then
        echo 'HATA: adres sızdı'; exit 1
    fi
    [[ $(wc -c < "$K/out") == 1024 && $(wc -l < "$K/out") == 1 ]] || { echo 'HATA: kayıt boyu'; exit 1; }
    read -r satir < "$K/out"
}
bekle() {
    [[ "$satir" == *"$1"* ]] || { echo "HATA: beklenen $1"; exit 1; }
}
kos
bekle "v1 $now ssh=4 fail2ban=running banned=1 bans=2 updates=3 security=2 reboot=1 lists=1699999000 ports=tcp/22,tcp/80,udp/443 more=0"
echo "2023-11-14 11:00:00,100 fail2ban.actions [2]: ERROR Failed to execute ban jail 'sshd' action 192.0.2.1" >> "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=broken'
[[ $(wc -l < "$K/calls") == 1 ]] || { echo 'HATA: önbellek'; exit 1; }
echo 'populated 0' > "$events"
kos
bekle 'fail2ban=stopped banned=- bans=2'
echo 'populated 1' > "$events"
echo x >> "$DPKG_STATUS"
touch "$K/error"
kos
bekle 'ssh=- fail2ban=broken'
bekle 'updates=- security=- reboot=1 lists=1699999000 ports=unknown more=0'
rm "$K/error" "$REBOOT_REQUIRED" "$FAIL2BAN_LOG"
: > "$K/ss"
: > "$K/ssh"
kos
bekle 'ssh=0 fail2ban=unknown banned=- bans=- updates=3 security=2 reboot=0'
bekle 'ports=- more=0'
[[ $(wc -l < "$K/calls") == 3 ]] || { echo 'HATA: dpkg değişimi'; exit 1; }
echo 'populated 0' > "$events"
touch -d '@1699999900' "$APT_LISTS"
for ((i=43;i>=1;i--)); do echo "tcp LISTEN 0 128 *:$i *:*"; done > "$K/ss"
kos
bekle 'fail2ban=stopped'
bekle 'lists=1699999900 ports=tcp/1,tcp/2,'
bekle ',tcp/40 more=3'
[[ $(wc -l < "$K/calls") == 4 ]] || { echo 'HATA: liste değişimi'; exit 1; }
now=$((now+86400))
kos
[[ $(wc -l < "$K/calls") == 5 ]] || { echo 'HATA: 24 saat'; exit 1; }
touch -d '@1700000010' "$APT_LISTS/Packages"
echo 'populated 1' > "$events"
rm "$FAIL2BAN_LOG.1"
: > "$FAIL2BAN_LOG"
touch "$K/denied"
kos
bekle 'ssh=- fail2ban=unknown banned=- bans=-'
bekle 'lists=1700000010 '
[[ $(wc -l < "$K/calls") == 6 ]] || { echo 'HATA: liste dosyasının değişimi'; exit 1; }
echo "2023-11-15 20:00:00,100 fail2ban.server [2]: INFO Starting Fail2ban v1.0" > "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=unknown banned=-'
rm "$APT_LISTS/Packages"
kos
bekle 'updates=- security=- reboot=0 lists=-'
rm "$APT_GET" "$FAIL2BAN_BIN"
kos
bekle 'fail2ban=none banned=- bans=- updates=- security=- reboot=0 lists=-'
echo 'Güvenlik kaydı doğru.'
