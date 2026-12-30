#!/usr/bin/env bash
# Kurulum betiğinin authorized_keys yazıcısını koruyan senaryoların
# (scripts/check-install-sh.sh) GERÇEKTEN bir şey koruduğunu sınar.
#
# ── Neyin bozulması EN PAHALI ───────────────────────────────────────
#
# Root'un kadran-client'ın dizininde bir bağı izlemesi: o kullanıcı root'a
# istediği dosyaya kendi satırlarını yazdırır ya da istediği dizini kendine
# devrettirir (K-137). Hemen arkasından authorized_keys'e kısıtsız bir
# satır düşmesi (K-131) ve okuma hatasında dağıtım satırlarının sessizce
# silinmesi.
#
# Düzenek mutate-goc.sh'tan: tek eşleşme şartı (K-127), yeşil taban
# şartı, derleme kapısı (K-096; kabuk için `bash -n`), tam yoldan yedek.
#
# Root'suz koşmalı (CI öyle): okuma hatası senaryosu root'ta kurulamaz,
# o mutant root'ta ÖLÇÜLMEDİ diye basılır.
#
# K-139 mutantları (yazmanın kadran-client olarak yapılması) gerçek bir
# kullanıcı ve setpriv ister, yalnız root'ta ölçülür. CI bu betiği root'suz
# koşturuyor; KADRAN_TEST_REAL_SUDO=1 ile her ölçümde check-install-sh.sh'ı
# bir kez de `sudo -n` ile koşturur ve o mutantlar ZORUNLU olarak ölçülür.
set -uo pipefail

cd "$(dirname "$0")/.."
INST=internal/bootstrap/install.sh
FILES=("$INST")

BAKDIR=$(mktemp -d)
bak() { printf '%s/%s' "$BAKDIR" "${1//\//__}"; }
for f in "${FILES[@]}"; do cp "$f" "$(bak "$f")"; done
restore() { for f in "${FILES[@]}"; do cp "$(bak "$f")" "$f"; done; }
trap restore EXIT

fail=0

# Root bölümü ölçülebiliyor mu: root'uz ya da CI'da parolasız sudo var.
KOK_OLCULUR=0
if [ "$(id -u)" -eq 0 ]; then
    KOK_OLCULUR=1
elif [ "${KADRAN_TEST_REAL_SUDO:-}" = 1 ]; then
    sudo -n true || { echo "!! KADRAN_TEST_REAL_SUDO=1 ama parolasız sudo yok — ölçüm YAPILMADI"; exit 1; }
    KOK_OLCULUR=2
fi

olc() {
    bash scripts/check-install-order.sh >/dev/null 2>&1 || return 1
    # KADRAN_MUTATE_ONLY=order: yalnız göç sırası ölçülür (Windows'ta
    # check-install-sh.sh'ın bağ/izin bölümleri platform yüzünden kırmızı).
    [ "${KADRAN_MUTATE_ONLY:-}" = order ] && return 0
    bash scripts/check-install-sh.sh >/dev/null 2>&1 || return 1
    if [ "$KOK_OLCULUR" = 2 ]; then
        sudo -n env KADRAN_TEST_REQUIRE_ROOT=1 bash scripts/check-install-sh.sh >/dev/null 2>&1 || return 1
    fi
}

# mutate_in <dosya> <ad> <python-ifadesi>
mutate_in() {
    local file="$1" name="$2" expr="$3"
    restore
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart: aranan metin bir yorumda da geçiyorsa
        # replace(…,1) İLKİNİ, yani yorumu değiştirir (K-127).
        n=self.count(a)
        if n!=1:
            sys.stderr.write('REPLACE '+str(n)+' KEZ ESLESTI (1 olmali): '+repr(a[:70])+chr(10))
            sys.exit(8)
        return _S(str.replace(self,a,b,*r))
p='$file'
s=_S(io.open(p,encoding='utf-8').read())
o=s
$expr
if s==o:
    sys.exit(9)
io.open(p,'w',encoding='utf-8',newline='\n').write(s)
"; then
        echo "  !! MUTASYON UYGULANAMADI: $name — betik bozuk, ölçüm YAPILMADI"
        fail=1
        return
    fi

    # ── MUTANT DERLENMELİ (K-096) ───────────────────────
    # Sözdizimi bozuk bir kabuk mutantı her denetimi düşürür ve sahte
    # "yakalandı" üretirdi.
    local build_out
    if ! build_out=$(bash -n "$INST" 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Çıktı:"
        echo "$build_out" | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    if olc; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

# Taban YEŞİL olmalı: kırmızı bir taban her mutantı "yakalandı" gösterirdi.
if ! olc; then
    echo "!! TABAN KIRMIZI: mutasyonsuz kodda denetimler düşüyor — ölçüm YAPILMADI"
    exit 1
fi

echo "== Göç sırası: aracı soketi kadrand'dan önce (B2/I4) =="

mutate_in "$INST" "eski Caddy ikilisi kabul ediliyor (bütün siteler rotasız kalır)" \
    "s=s.replace('| grep -Fqx \"\$module\" || die','| grep -Fqx \"\$module\" || true || die',1)"

mutate_in "$INST" "Caddy ikilisi hiç denetlenmiyor" \
    "s=s.replace('\ncaddy_modulleri_denetle \"\$caddy_deneme\"\n','\n',1)"

mutate_in "$INST" "Caddy ikilisi yerine konduktan SONRA denetleniyor" \
    "x='caddy_modulleri_denetle \"\$caddy_deneme\"\n'; s=s.replace(x,'',1); s=s.replace('\nsay \"installed into','\n'+x+'say \"installed into',1)"

mutate_in "$INST" "Caddy ikilisi göç eski kurulumu durdurduktan SONRA denetleniyor" \
    "x='caddy_modulleri_denetle \"\$caddy_deneme\"\n'; s=s.replace(x,'',1); s=s.replace('\nstep \"Groups and users\"\n','\n'+x+'step \"Groups and users\"\n',1)"

mutate_in "$INST" "denetim yeni yerine kurulu eski ikiliye bakıyor" \
    "s=s.replace('\"\$STAGE/kadran-caddy\" \"\$caddy_deneme\"','\"\$LIB_DIR/kadran-caddy\" \"\$caddy_deneme\"',1)"

mutate_in "$INST" "göçte aracı önhazırlığı hiç çağrılmıyor" \
    "s=s.replace('    # başlamadan ÖNCE var olmalı (B2/I4).\n    vekil_araci_onhazirla\n','    # başlamadan ÖNCE var olmalı (B2/I4).\n',1)"

mutate_in "$INST" "göçte aracı önhazırlığı kadrand'dan SONRA çağrılıyor" \
    "s=s.replace('    # başlamadan ÖNCE var olmalı (B2/I4).\n    vekil_araci_onhazirla\n','    # başlamadan ÖNCE var olmalı (B2/I4).\n',1); s=s.replace('fi\nsystemctl restart kadrand.service\n','fi\nsystemctl restart kadrand.service\nvekil_araci_onhazirla\n',1)"

echo "== Ters vekil kadrand'dan hemen önce yeniden başlıyor (K-169) =="

mutate_in "$INST" "vekil başlatması yine hazırlığın hemen ardında (SSH/git/executor boyunca site kapalı)" \
    "s=s.replace('    ters_vekil_hazirla\nfi\n','    ters_vekil_hazirla\n    ters_vekil_baslat\nfi\n',1); s=s.replace('    ters_vekil_baslat\nfi\nsystemctl restart kadrand.service\n','    :\nfi\nsystemctl restart kadrand.service\n',1)"

mutate_in "$INST" "executor vekil başlatmasıyla kadrand arasında yeniden başlıyor" \
    "s=s.replace('systemctl restart kadran-exec.service\n# Ters vekil','# Ters vekil',1); s=s.replace('    ters_vekil_baslat\nfi\nsystemctl restart kadrand.service\n','    ters_vekil_baslat\nfi\nsystemctl restart kadran-exec.service\nsystemctl restart kadrand.service\n',1)"

mutate_in "$INST" "vekil başlatması kadrand'dan SONRA (rotalar izleyicinin turunu bekler)" \
    "s=s.replace('    ters_vekil_baslat\nfi\nsystemctl restart kadrand.service\n','    :\nfi\nsystemctl restart kadrand.service\nters_vekil_baslat\n',1)"

mutate_in "$INST" "grup denetimi başlatmada yok (göçte yeniden adlandırılan kullanıcı denetlenmez)" \
    "s=s.replace('    fi\n\n    vekil_grup_denetimi\n\n    install','    fi\n\n    install',1)"

mutate_in "$INST" "grup denetimi hazırlıkta yok (yükseltme değişiklikten sonra düşer)" \
    "s=s.replace('    # henüz yok, denetim boş geçer; başlatmada yeniden koşar).\n    vekil_grup_denetimi\n','    # henüz yok, denetim boş geçer; başlatmada yeniden koşar).\n',1)"

echo "== Göç: aracı önhazırlığı =="

mutate_in "$INST" "önhazırlık aracı servisini de başlatıyor (eski vekil portları tutarken)" \
    "s=s.replace('    systemctl restart kadran-proxy.socket\n}','    systemctl restart kadran-proxy.socket\n    systemctl start kadran-proxy.service\n}',1)"

mutate_in "$INST" "önhazırlık soketi başlatmıyor" \
    "s=s.replace('    systemctl enable kadran-proxy.socket\n    systemctl restart kadran-proxy.socket\n}','    systemctl enable kadran-proxy.socket\n}',1)"

mutate_in "$INST" "önhazırlık tmpfiles dizinini kurmuyor" \
    "s=s.replace('    vekil_araci_kullanicisi\n    vekil_araci_tmpfiles\n    vekil_araci_birimleri\n    systemctl enable','    vekil_araci_kullanicisi\n    vekil_araci_birimleri\n    systemctl enable',1)"

mutate_in "$INST" "önhazırlıkta birimler tmpfiles'tan önce kuruluyor" \
    "s=s.replace('    vekil_araci_tmpfiles\n    vekil_araci_birimleri\n    systemctl enable','    vekil_araci_birimleri\n    vekil_araci_tmpfiles\n    systemctl enable',1)"

mutate_in "$INST" "önhazırlıkta broker kullanıcısı kurulmuyor" \
    "s=s.replace('    vekil_araci_kullanicisi\n    vekil_araci_tmpfiles\n    vekil_araci_birimleri\n    systemctl enable','    vekil_araci_tmpfiles\n    vekil_araci_birimleri\n    systemctl enable',1)"

if [ "${KADRAN_MUTATE_ONLY:-}" = order ]; then
    restore
    echo
    [[ "$fail" -ne 0 ]] && { echo "En az bir mutasyon yakalanmadı."; exit 1; }
    echo "Bütün mutasyonlar yakalandı."
    exit 0
fi

echo "== Güvenlik: kadran-client'ın dizininde bağ denetimi (K-137) =="

mutate_in "$INST" "yonetici_satiri_yaz bağlı authorized_keys'i yeniden yazıyor" \
    "s=s.replace('    if [ -L \"\$auth_file\" ] || { [ -e','    if { [ -e',1)"

mutate_in "$INST" "yonetici_satiri_yaz FIFO'da takılıyor (düzenli dosya denetimi yok)" \
    "s=s.replace(' || { [ -e \"\$auth_file\" ] && [ ! -f \"\$auth_file\" ]; }; then',' ; then',1)"

mutate_in "$INST" "yonetici_satiri_yaz tahmin edilebilir geçici ad kullanıyor" \
    "s=s.replace('gecici=\"\$(mktemp \"\$f.XXXXXX\")\"','gecici=\"\$f.yeni\"',1)"

mutate_in "$INST" "yonetici satırı yol üzerinden ekleniyor (kopyaya değil)" \
    "s=s.replace('\"\$satir\" >> \"\$gecici\"','\"\$satir\" >> \"\$f\"',1)"

mutate_in "$INST" "ssh_dizini_hazirla bağlı .ssh'yi izliyor" \
    "s=s.replace('    if [ -L \"\$dizin\" ]; then','    if false; then',1)"

if [ "$(id -u)" -ne 0 ]; then
    mutate_in "$INST" "okuma hatası yutuluyor (dağıtım satırları düşer)" \
        "s=s.replace('        [ \"\$rc\" -le 1 ] || {','        true || {',1)"
else
    echo "  ölçülmedi (root): okuma hatası yutuluyor — root'suz koşturun (CI öyle)"
fi

echo "== Güvenlik: yazma kadran-client olarak (K-139) =="

# Sınama düzeneğinin kendi kapısı: root'suz koşuda başka bir kullanıcı
# istenirse reddetmeli. Root'ta o dal hiç koşmaz.
if [ "$(id -u)" -ne 0 ]; then
    mutate_in "$INST" "istemci_olarak root'suzken başka kullanıcıya geçiyor" \
        "s=s.replace(' && [ \"\$kullanici\" != \"\$(id -un 2>/dev/null)\" ]; then',' && false; then',1)"
else
    echo "  ölçülmedi (root): istemci_olarak'ın root'suz kapısı — root'suz koşturun (CI öyle)"
fi

if [ "$KOK_OLCULUR" != 0 ]; then
    mutate_in "$INST" "istemci_olarak setpriv'i atlıyor (root olarak yazıyor)" \
        "s=s.replace('onek=(setpriv --reuid \"\$kullanici\" --regid \"\$grup\" --clear-groups --)','onek=()',1)"

    mutate_in "$INST" "yonetici_satiri_yaz yazıcıyı root olarak çağırıyor" \
        "s=s.replace('istemci_olarak \"\$kullanici\" \"\$grup\" ak_yaz_istemci','ak_yaz_istemci',1)"

    mutate_in "$INST" "ssh_dizini_hazirla .ssh'yi root olarak kuruyor" \
        "s=s.replace('istemci_olarak \"\$kullanici\" \"\$grup\" install -d -m 0700 \"\$dizin\"','install -d -m 0700 -o \"\$kullanici\" -g \"\$grup\" \"\$dizin\"',1)"
else
    echo "  ölçülmedi (root yok): K-139'un üç root mutantı — root'la ya da KADRAN_TEST_REAL_SUDO=1 ile koşturun (CI öyle)"
fi

echo "== İkililer: aynısı yeniden yazılmıyor (K-158) =="

# Sahiplik root ister: check-install-sh.sh bu bölümü yalnız root'ta koşar.
if [ "$KOK_OLCULUR" != 0 ]; then
    mutate_in "$INST" "aynı ikili her kurulumda yeniden yazılıyor (çalışan servis silinmiş dosyada kalır)" \
        "s=s.replace('    if [ -f \"\$2\" ] && [ ! -L \"\$2\" ] && cmp -s \"\$1\" \"\$2\"; then','    if false; then',1)"

    mutate_in "$INST" "aynı ikilide izin düzeltilmiyor" \
        "s=s.replace('        chmod 0755 \"\$2\"\n','',1)"

    mutate_in "$INST" "aynı ikilide sahip düzeltilmiyor" \
        "s=s.replace('        chown root:root \"\$2\"\n','',1)"

    mutate_in "$INST" "ikili_kur bağı izliyor (bağın hedefinin sahibi ve izni değişir)" \
        "s=s.replace(' && [ ! -L \"\$2\" ] && cmp -s',' && cmp -s',1)"
else
    echo "  ölçülmedi (root yok): K-158'in dört root mutantı — root'la ya da KADRAN_TEST_REAL_SUDO=1 ile koşturun (CI öyle)"
fi

echo "== Erişim: tek satır (K-131) =="

mutate_in "$INST" "iki satırlı anahtar dosyası kabul ediliyor" \
    "s=s.replace('-eq 1 ] || return 1','-ge 1 ] || return 1',1)"

mutate_in "$INST" "CR taşıyan anahtar kabul ediliyor" \
    "s=s.replace(') return 1 ;; esac',') : ;; esac',1)"

echo "== Docker adres havuzu (K-150) =="

mutate_in "$INST" "var olan daemon.json eziliyor" \
    "s=s.replace('    elif [ -e \"\$f\" ] || [ -L \"\$f\" ]; then','    elif false; then',1)"

mutate_in "$INST" "kırık bağın hedefine yazılıyor (-L yok)" \
    "s=s.replace('    elif [ -e \"\$f\" ] || [ -L \"\$f\" ]; then','    elif [ -e \"\$f\" ]; then',1)"

mutate_in "$INST" "ağ başına /16 yazılıyor (16 uygulamada dolar)" \
    "s=s.replace('docker_havuzu_metni 24 >','docker_havuzu_metni 16 >',1)"

mutate_in "$INST" "Kadran'ın eski dosyası genişletilmiyor" \
    "s=s.replace('= \\\"\$(docker_havuzu_metni 16)\\\"','= \\\"-\\\"',1)"

mutate_in "$INST" "havuz 192.168'e sabitleniyor" \
    "s=s.replace('\"base\": \"172.16.0.0/12\", \"size\": %s}','\"base\": \"192.168.0.0/16\", \"size\": %s}',1)"

echo "== kadran-git ön koşulları: resolved yoksa atla, kuruluysa dur (K-167, I1) =="

mutate_in "$INST" "resolved yokken hiç kurulmamış sunucu da duruyor (eski davranış)" \
    "s=s.replace('    GIT_ARACI=0\n    git_resolved_uyarisi\n}','    die \"kadran-git needs systemd-resolved (stub resolver at 127.0.0.53)\"\n}',1)"

mutate_in "$INST" "atlamada GIT_ARACI=0 yazılmıyor (aracı yine kurulur)" \
    "s=s.replace('    GIT_ARACI=0\n','',1)"

mutate_in "$INST" "atlamada uyarı basılmıyor" \
    "s=s.replace('    GIT_ARACI=0\n    git_resolved_uyarisi\n','    GIT_ARACI=0\n',1)"

mutate_in "$INST" "resolved varken de aracı atlanıyor" \
    "s=s.replace('    GIT_ARACI=1\n','    GIT_ARACI=0\n',1)"

mutate_in "$INST" "kadran-git kuruluyken de atlanıyor (kurulu aracı sessizce bozulur)" \
    "s=s.replace('        if [ -e \"\${KOK:-}/etc/systemd/system/\$birim\" ] || [ -L \"\${KOK:-}/etc/systemd/system/\$birim\" ]; then','        if false; then',1)"

mutate_in "$INST" "yalnız servis dosyasına bakılıyor (soket artığı görülmüyor)" \
    "s=s.replace('for birim in kadran-git.service kadran-git-admin.socket kadran-git-fetch.socket; do','for birim in kadran-git.service; do',1)"

mutate_in "$INST" "git_araci_kur atlama bayrağına bakmıyor (resolved'sız sunucuya birim kurar)" \
    "s=s.replace('    if [ \"\$GIT_ARACI\" != 1 ]; then\n        say \"skipped:','    if false; then\n        say \"skipped:',1)"

mutate_in "$INST" "etkinlik denetimi atlanan aracının soketlerini de istiyor" \
    "s=s.replace('if [ \"\$GIT_ARACI\" = 1 ]; then\n    izlenen_birimler+=','if true; then\n    izlenen_birimler+=',1)"

mutate_in "$INST" "kurulum özeti uyarıyı yinelemiyor" \
    "s=s.replace('if [ \"\$GIT_ARACI\" != 1 ]; then\n    git_resolved_uyarisi\nfi\n','',1)"

echo "== kadran-git ön koşulları: eski K-146 drop-in'inin ağ satırları (K-167, I2) =="

mutate_in "$INST" "ağ satırı denetimi hiç eşleşmiyor (root yürütücü ağa açık kalır)" \
    "s=s.replace(\"'^[[:space:]]*(RestrictAddressFamilies=.*AF_INET|IPAddress(Deny|Allow)=)'\",\"'^KADRAN_HIC_ESLESMEZ\$'\",1)"

mutate_in "$INST" "IPAddressAllow= satırı görülmüyor" \
    "s=s.replace('|IPAddress(Deny|Allow)=)','|IPAddressDeny=)',1)"

mutate_in "$INST" "ağ denetiminde satır başı çapası yok (yorum da durdurur)" \
    "s=s.replace(\"'^[[:space:]]*(RestrictAddressFamilies=\",\"'(RestrictAddressFamilies=\",1)"

mutate_in "$INST" "ağ iletisi --git-credentials iletisini eziyor" \
    "s=s.replace('sorun=\"\${sorun:+\$sorun\$nl}remove the','sorun=\"remove the',1)"

echo "== Uzak yedek çözücüsü (K-168) =="

mutate_in "$INST" "ön koşul hiç çağrılmıyor" \
    "s=s.replace('if offsite_ns=\"\$(offsite_cozucu_kotu','if false && offsite_ns=\"\$(offsite_cozucu_kotu',1)"

mutate_in "$INST" "sorun kurulumu durdurmuyor, yalnız yazılıyor" \
    "s=s.replace('    die \"kadran-offsite needs systemd-resolved','    say \"kadran-offsite needs systemd-resolved',1)"

mutate_in "$INST" "resolved'ın durumu okunmuyor, 'active' sayılıyor" \
    "s=s.replace('\"\$(systemctl is-active systemd-resolved 2>/dev/null || true)\"','active',1)"

mutate_in "$INST" "eski adlı zamanlayıcıya bakılmıyor (göç)" \
    "s=s.replace(' /etc/systemd/system/panely-offsite.timer)\"; then',')\"; then',1)"

mutate_in "$INST" "maskeli zamanlayıcı kurulu sayılıyor" \
    "s=s.replace('        [ \"\$(readlink \"\$z\")\" = /dev/null ] && continue\n','',1)"

mutate_in "$INST" "resolved kapalıyken de stub'a güveniliyor" \
    "s=s.replace('    if [ \"\$durum\" = active ] &&\n        awk','    if awk',1)"

mutate_in "$INST" "stub denetimi her çözücüyü kabul ediyor" \
    "s=s.replace('\$2 == \"127.0.0.53\" { f = 1 }','{ f = 1 }',1)"

mutate_in "$INST" "link-local çözücü (GCP) görülmüyor" \
    "s=s.replace(r'169\.254\.|','',1)"

mutate_in "$INST" "resolv.conf'taki 127.0.0.53 de kötü sayılıyor" \
    "s=s.replace('\$2 != \"127.0.0.53\" &&','',1)"

echo
if [[ "$fail" -ne 0 ]]; then
    echo "En az bir mutasyon yakalanmadı — denetimler iddia ettikleri şeyi korumuyor."
    exit 1
fi
echo "Bütün mutasyonlar yakalandı."
