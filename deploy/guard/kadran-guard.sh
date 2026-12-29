#!/usr/bin/env bash
# Ana makineden yalnız ölçüm alır. Kalıcı dizinde yalnız apt önbelleği tutulur.
set -uo pipefail
export LC_ALL=C

CGROUP_KOK=${CGROUP_KOK:-/sys/fs/cgroup/system.slice}
FAIL2BAN_BIN=${FAIL2BAN_BIN:-/usr/bin/fail2ban-server}
FAIL2BAN_LOG=${FAIL2BAN_LOG:-/var/log/fail2ban.log}
NFT_BIN=${NFT_BIN:-/usr/sbin/nft}
APT_GET=${APT_GET:-/usr/bin/apt-get}
APT_LISTS=${APT_LISTS:-/var/lib/apt/lists}
DPKG_STATUS=${DPKG_STATUS:-/var/lib/dpkg/status}
REBOOT_REQUIRED=${REBOOT_REQUIRED:-/run/reboot-required}
STATE_DIRECTORY=${STATE_DIRECTORY:-/var/lib/kadran-guard}

# Ham satırları kabuğa, dosyaya veya hata günlüğüne taşımadan süz.
sinirli() { timeout -k 1s 10s "$@" 2>/dev/null; }

# Adını verip giremeyen her BAĞLANTI bir denemedir. Yalnız "Failed" saymak
# yetmez: parolası kapalı sshd onu yazmıyor, var olan hesaba gelen deneme
# "closed by authenticating user" diye bitiyor. Ölçüldü (Hetzner, 24 saat):
# 0 "Failed", 1018 böyle kapanış.
# Bağlantıyı süreç numarası tanır: satırdaki kullanıcı adını karşı taraf
# seçiyor, adres ve port ondan okunmaz. Sonunda girilmişse deneme sayılmaz.
# On dakika susan numara yeni bağlantıdır: çekirdek numaraları yeniden dağıtır.
ssh_say() {
    local ilk
    # Günlük 24 saatten yeniyse sayı eksik olurdu.
    ilk=$(sinirli journalctl --system -q --no-pager -o short-unix | head -n 1)
    ilk=${ilk%%.*}
    [[ $ilk =~ ^[0-9]{1,11}$ && 10#$ilk -le $1 ]] || return 1
    # Erişim uyarısı sıfır çıkış koduyla da gelebilir.
    timeout -k 1s 20s journalctl --system --no-pager --since "@$1" -o short-unix -t sshd -t sshd-session 2>&1 |
        timeout -k 1s 25s awk '
        /^(No journal files|Failed to open|Hint: You are currently not seeing)/ { exit 1 }
        $3 !~ /^sshd(-session)?\[[0-9]+\]:$/ { next }
        {
            if ($1-gorulen[$3] > 600) nesil[$3]++
            gorulen[$3]=$1
            k=$3 SUBSEP nesil[$3]
            sub(/^[^ ]+ +[^ ]+ +[^ ]+ /,"")
            if (/^Accepted [^ ]+ for /) delete d[k]
            else if (/^(Invalid user|Failed [^ ]+ for|Connection (closed|reset) by (authenticating|invalid) user|Disconnected from (authenticating|invalid) user) /) d[k]=1
        }
        END { for (k in d) n++; print n+0 }' 2>/dev/null
}

gunlukler() {
    # Günlük haftada bir döner; son başlatma eski dosyalarda kalmış olabilir.
    local i
    for i in 9 8 7 6 5 4 3 2 1; do
        if [[ -f $FAIL2BAN_LOG.$i.gz ]]; then
            sinirli gzip -dc "$FAIL2BAN_LOG.$i.gz" || return 1
        elif [[ -f $FAIL2BAN_LOG.$i ]]; then
            sinirli cat "$FAIL2BAN_LOG.$i" || return 1
        fi
    done
    sinirli cat "$FAIL2BAN_LOG"
}

yasaklar() {
    # fail2ban.log yerel saat taşır. Günlük yasak toplamı, süreç yeniden
    # başlasa da korunur. Restore Ban o toplamı artırmaz.
    # Uzun süre yeniden başlamayan sunucuda başlangıç satırı silinmiş olur:
    # hapsin kendi satırları da çalıştığını kanıtlar. Günlüklerden (haftalar)
    # eski olup hâlâ süren bir yasak o zaman sayılamaz.
    gunlukler | sinirli awk -v bas="$1" -v son="$2" '
        /^[0-9][0-9][0-9][0-9]-/ && substr($0,1,19)<=bas { tam=1 }
        /Starting Fail2ban/ { etkin=0; bozuk=0; denendi=0; delete adres }
        /Jail \047sshd\047 started/ { etkin=1; delete adres }
        /Jail \047sshd\047 stopped/ { etkin=0; delete adres }
        # Son deneme belirler: hata satırı kendi "Ban" satırından sonra gelir.
        /Failed to execute ban jail \047sshd\047/ { bozuk=1; delete adres[yeni] }
        /\[sshd\] Found / { etkin=1 }
        /\[sshd\] (Restore Ban|Ban|Unban) / {
            etkin=1
            if ($(NF-1)=="Unban") delete adres[$NF]
            else if ($(NF-1)=="Ban") {
                bozuk=0; denendi=1; yeni=$NF; adres[yeni]=1
                zaman=substr($0,1,19)
                if ($(NF-2)!="Restore" && zaman>=bas && zaman<=son) n++
            }
        }
        END {
            durum="unknown"; sayi="-"
            if (etkin && bozuk) durum="broken"
            else if (etkin) {
                durum="running"; sayi=0
                for (k in adres) sayi++
            }
            # Günlüğün başı 24 saatten yeniyse önceki yasaklar eksik olabilir.
            print durum, sayi, (tam ? n+0 : "-"), denendi+0
        }'
}

fail2ban_oku() {
    local olay="$CGROUP_KOK/fail2ban.service/cgroup.events" dolu bas son sonuc durum sayi denendi
    if [[ ! -e $FAIL2BAN_BIN ]]; then f2b=none; return; fi
    if [[ -x $CGROUP_KOK && ! -d $CGROUP_KOK/fail2ban.service ]]; then
        dolu=0
    else
        dolu=$(sinirli awk '$1=="populated" {print $2}' "$olay") || dolu=-
    fi
    if [[ $dolu == 0 ]]; then f2b=stopped; fi
    # Servis dursa da son 24 saatteki yasaklar günlükten okunabilir.
    [[ -f $FAIL2BAN_LOG && -r $FAIL2BAN_LOG ]] || return
    bas=$(sinirli date -d "@$((now-86400))" '+%F %T') || return
    son=$(sinirli date -d "@$now" '+%F %T') || return
    sonuc=$(yasaklar "$bas" "$son") || return
    read -r durum sayi bans denendi <<< "$sonuc"
    # Hiç yasak denenmemişse hata da görülmez; nft yoksa engellediği kanıtsızdır.
    if [[ $durum == running && $denendi == 0 && ! -x $NFT_BIN ]]; then durum=unknown; sayi=-; fi
    if [[ $dolu == 1 ]]; then f2b=$durum; banned=$sayi; fi
}

guncellemeler() {
    local liste paket icerik son anahtar eski zaman u s sonuc dosya="$STATE_DIRECTORY/apt"
    [[ -x $APT_GET && -d $APT_LISTS ]] || return
    liste=$(sinirli stat -c '%Y:%i:%y' "$APT_LISTS") || return
    # Dizin zamanı yerinde yazılan dosyada değişmez. Liste yenilenmesi
    # için dizin ile dosyaların en yeni mtime değerini yaklaşık zaman al.
    icerik=$(sinirli find "$APT_LISTS" -maxdepth 1 -type f ! -name lock -printf '%T@ %i %s\n' |
        sinirli sort -nr) || return
    [[ -n $icerik ]] || return
    lists=${liste%%:*}
    son=${icerik%%.*}
    if (( son > lists )); then lists=$son; fi
    [[ $lists =~ ^[1-9][0-9]{0,10}$ && $lists -le $((now+30)) ]] || lists=-
    [[ -f $DPKG_STATUS && -r $DPKG_STATUS ]] || return
    paket=$(sinirli stat -c '%i:%s:%y' "$DPKG_STATUS") || return
    icerik=$(sinirli cksum <<< "$icerik") || return
    anahtar="$liste/$paket/$icerik"
    if [[ -f $dosya ]] && read -r zaman u s eski < "$dosya" &&
        [[ $eski == "$anahtar" && $zaman =~ ^[1-9][0-9]{0,10}$ && $u =~ ^[0-9]{1,9}$ && $s =~ ^[0-9]{1,9}$ ]] &&
        (( zaman <= now && now - zaman < 86400 && 10#$s <= 10#$u )); then
        updates=$u; security=$s
        return
    fi
    # Paket adında "security" geçmesi yeterli değil, kaynağa bak.
    sonuc=$(timeout -k 2s 45s "$APT_GET" -s upgrade 2>/dev/null |
        timeout -k 2s 50s awk '
        /^Inst / {
            n++
            if (tolower($0) ~ /[( ].*\/[a-z0-9.-]+-security[ ,]/ || $0 ~ / Debian-Security:/) sec++
        }
        /^[0-9]+ upgraded,/ { toplam=$1; ozet=1 }
        END { if (!ozet || toplam!=n+0) exit 1; print n+0, sec+0 }' 2>/dev/null) || return
    read -r updates security <<< "$sonuc"
    # Aynı dizinde değiştir. Önbelleğin yazılamaması ölçümü düşürmez.
    printf '%s %s %s %s\n' "$now" "$updates" "$security" "$anahtar" > "$dosya.yeni" &&
        sinirli mv -f "$dosya.yeni" "$dosya"
}

# Haftalarca yenilenmemiş listede "bekleyen yok" bir şey kanıtlamaz: apt
# listeleri günde bir yeniler, 3 günden eskiyse sıfır yazılmaz.
eski_liste() {
    if [[ $lists != - ]] && (( now - lists <= 3*86400 )); then return; fi
    if [[ $updates == 0 ]]; then updates=-; fi
    if [[ $security == 0 ]]; then security=-; fi
}

dinleyiciler() {
    sinirli ss -H -lntu |
        sinirli awk '
        {
            if (($1!="tcp" && $1!="udp") || $5 !~ /:[0-9]+$/) exit 1
            a=tolower($5); p=a; sub(/^.*:/,"",p); sub(/:[0-9]+$/,"",a)
            gsub(/[][]/,"",a)
            if (a ~ /%lo$/) next
            sub(/%.*/,"",a)
            if (a ~ /^127\./ || a ~ /^[0:]+:0*1$/ || a ~ /^[0:]+:ffff:(127\.|7f[0-9a-f][0-9a-f]:)/) next
            if (p<1 || p+0>65535) exit 1
            print $1, p+0
        }' |
        sinirli sort -u -k1,1 -k2,2n |
        sinirli awk '
        NR<=40 { liste=liste (NR==1 ? "" : ",") $1 "/" $2 }
        END { print (NR ? liste : "-"), (NR>40 ? NR-40 : 0) }'
}

main() {
    local now=$1 ssh=- f2b=unknown banned=- bans=- updates=- security=- reboot=0 lists=- ports=unknown more=0 sonuc satir
    umask 077
    ssh=$(ssh_say "$((now-86400))") || ssh=-
    fail2ban_oku || :
    guncellemeler || :
    eski_liste
    [[ ! -e $REBOOT_REQUIRED ]] || reboot=1
    if sonuc=$(dinleyiciler); then read -r ports more <<< "$sonuc"; fi
    satir="v1 $now ssh=$ssh fail2ban=$f2b banned=$banned bans=$bans updates=$updates security=$security"
    satir+=" reboot=$reboot lists=$lists ports=$ports more=$more"
    printf '%-1023s\n' "$satir"
}

[[ "${BASH_SOURCE[0]}" == "$0" ]] || return 0
main "$EPOCHSECONDS"
