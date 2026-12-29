#!/usr/bin/env bash
# Gerçek okuyucu, sahte günlükler ve PATH'ten gelen sahte komutlar.
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C TZ=UTC
K=$(mktemp -d)
export K
trap 'rm -rf "$K"' EXIT
export STATE_DIRECTORY="$K/state" CGROUP_KOK="$K/cg" FAIL2BAN_LOG="$K/log"
export NFT_BIN="$K/bin/nft" FAIL2BAN_BIN="$K/bin/fail2ban-server" APT_GET="$K/bin/apt-get"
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
if [[ -e "$K/denied" ]]; then echo 'No journal files were opened due to insufficient permissions.' >&2; exit 0; fi
[[ "$*" == *"--system"* && "$*" == *"-o short-unix"* ]] || exit 1
if [[ "$*" != *"--since"* ]]; then cat "$K/ilk"; exit 0; fi
[[ "$*" == *"-t sshd -t sshd-session"* && "$*" == *"--since @"* ]] || exit 1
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
if [[ -e "$K/guncel" ]]; then echo '0 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.'; exit 0; fi
echo 'Inst openssl [1] (2 Ubuntu:24.04/noble-security [amd64])'
echo 'Inst x [1] (2 Debian-Security:13/stable-security [amd64])'
echo 'Inst security-tool [1] (2 Ubuntu:24.04/noble-updates [amd64])'
if [[ -e "$K/error" ]]; then exit 100; fi
echo '3 upgraded, 0 newly installed, 0 to remove and 0 not upgraded.'
FAKE
chmod +x "$K/bin/"*
echo '1699000000.5 h systemd[1]: Started.' > "$K/ilk"
cat > "$K/ssh" <<'LOG'
1699990000.1 h sshd[10]: Invalid user guest from 192.0.2.1 port 10
1699990000.2 h sshd[10]: Failed password for invalid user guest from 192.0.2.1 port 10 ssh2
1699990000.3 h sshd[10]: Connection closed by invalid user guest 192.0.2.1 port 10 [preauth]
1699990001.1 h sshd[11]: Failed password for root from 192.0.2.1 port 11 ssh2
1699990001.2 h sshd[11]: Accepted publickey for root from 192.0.2.1 port 11 ssh2: ED25519 SHA256:x
1699990002.1 h sshd[12]: Failed password for invalid user a ssh2: b from 192.0.2.1 port 12 ssh2
1699990003.1 h sshd-session[13]: Connection closed by authenticating user root 192.0.2.1 port 13 [preauth]
1699990003.2 h sshd-session[13]: Disconnected from authenticating user root 192.0.2.1 port 13 [preauth]
1699990004.1 h sshd[14]: Connection reset by authenticating user root 192.0.2.1 port 14 [preauth]
1699990005.1 h sshd[15]: Connection closed by 192.0.2.1 port 15 [preauth]
1699999000.1 h sshd[12]: Accepted publickey for root from 192.0.2.1 port 12 ssh2: ED25519 SHA256:x
1699990006.1 h sshd[16]: Accepted publickey for root from 192.0.2.1 port 14 ssh2: ED25519 SHA256:x
1699990006.2 h sshd[16]: Disconnected from user root 192.0.2.1 port 14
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
gzip -c > "$FAIL2BAN_LOG.2.gz" <<'LOG'
2023-11-13 20:00:00,100 fail2ban.actions [1]: NOTICE [sshd] Ban 192.0.2.8
LOG
cat > "$FAIL2BAN_LOG.1" <<'LOG'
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
2023-11-14 10:00:05,200 fail2ban.actions [2]: ERROR Failed to execute ban jail 'mail' action 192.0.2.5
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
cat >> "$FAIL2BAN_LOG" <<'LOG'
2023-11-14 11:00:00,100 fail2ban.actions [2]: NOTICE [sshd] Ban 192.0.2.6
2023-11-14 11:00:00,200 fail2ban.actions [2]: ERROR Failed to execute ban jail 'sshd' action 192.0.2.6
LOG
kos
bekle 'fail2ban=broken banned=- bans=3'
# Onarılınca (nftables kuruldu) son deneme belirler; engellenmeyen adres sayılmaz.
cp "$FAIL2BAN_LOG" "$K/log.once"
echo "2023-11-14 12:00:00,100 fail2ban.actions [2]: NOTICE [sshd] Ban 192.0.2.3" >> "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=running banned=2 bans=4'
mv "$K/log.once" "$FAIL2BAN_LOG"
[[ $(wc -l < "$K/calls") == 1 ]] || { echo 'HATA: önbellek'; exit 1; }
echo 'populated 0' > "$events"
kos
bekle 'fail2ban=stopped banned=- bans=3'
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
rm "$FAIL2BAN_LOG.1" "$FAIL2BAN_LOG.2.gz"
: > "$FAIL2BAN_LOG"
touch "$K/denied"
kos
bekle 'ssh=- fail2ban=unknown banned=- bans=-'
bekle 'lists=1700000010 '
[[ $(wc -l < "$K/calls") == 6 ]] || { echo 'HATA: liste dosyasının değişimi'; exit 1; }
echo "2023-11-15 20:00:00,100 fail2ban.server [2]: INFO Starting Fail2ban v1.0" > "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=unknown banned=-'
# Haftalık döndürme başlangıç satırını düşürür; hapsin kendi satırı da çalıştığını kanıtlar.
echo "2023-11-15 21:00:00,100 fail2ban.filter [2]: INFO [sshd] Found 192.0.2.4 - 2023-11-15 21:00:00" > "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=unknown banned=- bans=-' # hiç yasak denenmedi ve nft yok: engellediği kanıtsız
cp "$FAIL2BAN_LOG" "$K/onceki"
cat > "$FAIL2BAN_LOG" <<'EOF'
2023-11-15 20:00:00,100 fail2ban.actions [2]: NOTICE [sshd] Ban 192.0.2.4
2023-11-15 20:10:00,100 fail2ban.server [3]: INFO Starting Fail2ban v1.0
2023-11-15 20:10:01,100 fail2ban.jail [3]: INFO Jail 'sshd' started
EOF
kos
bekle 'fail2ban=unknown banned=- bans=-' # önceki sürecin yasağı yenisini kanıtlamaz
cp "$K/onceki" "$FAIL2BAN_LOG"
touch "$NFT_BIN"; chmod +x "$NFT_BIN"
kos
bekle 'fail2ban=running banned=0 bans=-'
echo "2023-11-15 21:00:01,100 fail2ban.jail [2]: INFO Jail 'sshd' stopped" >> "$FAIL2BAN_LOG"
kos
bekle 'fail2ban=unknown banned=-'
# Günlük son 24 saati kapsamıyorsa sayı eksiktir, sıfır yazılmaz.
rm "$K/denied"
kos
bekle ' ssh=0 '
echo "$((now-3600)).5 h systemd[1]: Started." > "$K/ilk"
kos
bekle ' ssh=- '
# "Bekleyen yok" yalnız taze listeyle söylenir.
touch "$K/guncel"; echo y >> "$DPKG_STATUS"
kos
bekle 'updates=0 security=0 reboot=0'
eski=$now; now=$((1700000010+3*86400+1))
kos
bekle 'updates=- security=- reboot=0 lists=1700000010'
now=$eski; rm "$K/guncel" "$APT_LISTS/Packages"
kos
bekle 'updates=- security=- reboot=0 lists=-'
rm "$APT_GET" "$FAIL2BAN_BIN"
kos
bekle 'fail2ban=none banned=- bans=- updates=- security=- reboot=0 lists=-'
echo 'Güvenlik kaydı doğru.'
