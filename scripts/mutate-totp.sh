#!/usr/bin/env bash
# İki aşamalı girişi (TOTP, K-155) koruyan testlerin GERÇEKTEN bir şey
# koruduğunu sınar.
#
# Her mutasyon korunan bir özelliği KASTEN bozar; test kırmızıya dönmezse o
# özellik korunmuyor demektir. Düzenek mutate-proxyguard.sh'tan: tek eşleşme
# şartı (K-127), yeşil taban şartı, derleme kapısı (K-096).
#
# Windows'ta da koşar: bu testler unix soketi istemez.
set -uo pipefail

cd "$(dirname "$0")/.."
VRF=internal/totp/totp.go
REC=internal/totp/recovery.go
STO=internal/store/totp.go
SES=internal/api/session.go
HND=internal/api/totp.go
AUZ=internal/api/authz.go
CLI=internal/client/session.go
RST=cmd/kadrand/totpreset.go
KCL=internal/cli/totp.go
KQR=internal/cli/qr.go
POL=internal/totp/policy.go
SPO=internal/store/totp_policy.go
FRE=internal/api/freshcode.go
SPA=internal/api/sessionpolicy.go
TOK=internal/totp/token.go
CFR=internal/client/freshcode.go
SCL=internal/cli/session.go
FILES="$VRF $REC $STO $SES $HND $AUZ $CLI $RST $KCL $KQR $POL $SPO $FRE $SPA $TOK $CFR $SCL"
PKGS="./internal/totp/ ./internal/store/ ./internal/api/"

BAK=$(mktemp -d)
for f in $FILES; do mkdir -p "$BAK/$(dirname "$f")"; cp "$f" "$BAK/$f"; done
restore() { for f in $FILES; do cp "$BAK/$f" "$f"; done; }
trap 'restore; rm -rf "$BAK"' EXIT

fail=0

# Taban YEŞİL olmalı: kırmızı bir taban her mutantı "yakalandı" gösterirdi.
restore
# shellcheck disable=SC2086
if ! go test $PKGS ./internal/client/ ./cmd/kadrand/ ./internal/cli/ -count=1 >/dev/null 2>&1; then
    echo "!! TABAN KIRMIZI: mutasyonsuz kodda testler düşüyor — ölçüm YAPILMADI"
    exit 1
fi

# mutate <ad> <dosya> <python-ifadesi> [paketler]
mutate() {
    local name="$1" file="$2" expr="$3" pkgs="${4:-$PKGS}"
    restore
    if ! python -c "
import io,sys
class _S(str):
    def replace(self,a,b,*r):
        # TEK eşleşme şart (K-127).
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

    # MUTANT DERLENMELİ (K-096): derlenmeyen mutant sahte "yakalandı" üretir.
    local build_out
    # shellcheck disable=SC2086
    if ! build_out=$(go test $pkgs -run '^$' -count=1 2>&1); then
        echo "  !! MUTANT DERLENMİYOR: $name — ölçüm YAPILMADI. Derleyici:"
        echo "$build_out" | grep -vE '^(#|FAIL|ok)' | head -3 | sed 's/^/       /'
        fail=1
        return
    fi

    # shellcheck disable=SC2086
    if go test $pkgs -count=1 >/dev/null 2>&1; then
        echo "  KIRMIZI OLMADI: $name"
        fail=1
    else
        echo "  yakalandı: $name"
    fi
}

echo "== Kod doğrulama =="

mutate "pencere ±1 yerine ±2 adım" "$VRF" \
    "s=s.replace('for step := s - 1; step <= s+1; step++ {','for step := s - 2; step <= s+2; step++ {',1)"

# Tekrar iki katmanla kapalı: Verify son kabul edilen adımı atlıyor ve
# AcceptTOTPStep koşullu güncelliyor. API testi tek katmanlı mutantta yeşil
# kalıyor (öbür katman tutuyor, ölçüldü); her katmanı kendi testi koruyor.
mutate "Verify son kabul edilen adımı yok sayıyor" "$VRF" \
    "s=s.replace('\t\tif step <= lastStep {\n\t\t\tcontinue\n\t\t}\n','',1)"

mutate "kabul edilen adım tekrar kabul ediliyor (AcceptTOTPStep hep doğru)" "$STO" \
    "s=s.replace('WHERE id = 1 AND secret IS NOT NULL AND last_step < ?\`, step, step)','WHERE id = 1 AND secret IS NOT NULL AND ? > -1\`, step, step)',1)"

mutate "eşzamanlı ikinci giriş aynı kodla geçiyor (koşullu kabul yok sayılıyor)" "$HND" \
    "s=s.replace('\tif !accepted {','\tif false && !accepted {',1)"

mutate "boşluklu kod (123 456) reddediliyor" "$VRF" \
    "s=s.replace('return strings.ReplaceAll(code, \" \", \"\")','return strings.TrimSpace(code)',1)"

echo "== Oturum kapısı (CheckSession) =="

mutate "jeton başka bir anahtarla da geçiyor (parmak izi karşılaştırılmıyor)" "$SES" \
    "s=s.replace('if err != nil || c.Fingerprint == \"\" || c.Fingerprint != id.Fingerprint {','if err != nil {',1)"

# Kuşak denetimi artık yedek savunma: imza anahtarı her onayda dönüyor ve
# eski anahtarın jetonu imzadan düşüyor. Tek başına kaldırılması hiçbir şey
# açmadığı için mutantı yok; yerine anahtar dönüşü korunuyor.
mutate "yeniden kurulum imza anahtarını döndürmüyor (eski kopyayla jeton basılır)" "$STO" \
    "s=s.replace('prev_token_key = token_key, token_key = ?,','prev_token_key = token_key, token_key = COALESCE(token_key, ?),',1)"

mutate "yeniden kurulumdan önceki jeton 'süresi doldu' yerine 'geçersiz' alıyor" "$SES" \
    "s=s.replace('errors.Is(err, totp.ErrBadSignature) && prevKeyToken(','errors.Is(err, totp.ErrBadSignature) && false && prevKeyToken(',1)"

mutate "süresi dolan jeton geçiyor (süre denetimi yok)" "$SES" \
    "s=s.replace('if c.Generation != st.Generation || !s.now().Before(c.Expires) {','if c.Generation != st.Generation {',1)"

mutate "yönetici de jetonsuz geçiyor (dağıtım muafiyeti herkese)" "$SES" \
    "s=s.replace('if id.Role != connproto.RoleAdmin || sessionExempt[method] {','if true {',1)"

mutate "dağıtım rolü (CI) jeton istiyor" "$SES" \
    "s=s.replace('if id.Role != connproto.RoleAdmin || sessionExempt[method] {','if sessionExempt[method] {',1)"

mutate "akış çağrısında oturum denetimi yok (günlük akışı, dağıtım)" "$AUZ" \
    "s=s.replace('\t\tif err := gate.CheckSession(ss.Context(), id, info.FullMethod); err != nil {\n\t\t\treturn err\n\t\t}\n','',1)"

mutate "parmak izsiz yöneticiye login döngüsü (SSH yönlendirmesi yok)" "$SES" \
    "s=s.replace('\tif id.Fingerprint == \"\" {\n\t\treturn sessionDenied(id, method, \"no key identity\", msgSessionNoKey)\n\t}\n','',1)"

echo "== Kilit =="

mutate "kilitli anahtar yine deniyor (kilit denetimi yok)" "$STO" \
    "s=s.replace('\tif until > now.Unix() {','\tif false && until > now.Unix() {',1)"

mutate "giriş ve adım yükseltme denemeyi kod denenmeden önce saymıyor" "$HND" \
    "s=s.replace('\tattempt, err := s.reserveAttempt(ctx, action, fp, now)\n\tif err != nil {\n\t\treturn \"\", err\n\t}','\tattempt := store.LoginFailure{}',1)"

mutate "onay kodu kilide sayılmıyor" "$HND" \
    "s=s.replace('\tattempt, err := s.reserveAttempt(ctx, \"totp.confirm\", fp, now)\n\tif err != nil {\n\t\treturn nil, err\n\t}','\tattempt := store.LoginFailure{}',1)"

mutate "başarılı giriş sayacı ve kilit alarmını silmiyor" "$HND" \
    "s=s.replace('\tif err := s.clearAttempts(ctx, fp); err != nil {\n\t\treturn \"\", err\n\t}\n\tif detail == \"recovery\" {','\tif detail == \"recovery\" {',1)"

echo "== Kurtarma kodu =="

mutate "kurtarma kodu biçimi normalleştirilmiyor (küçük harf/tire)" "$REC" \
    "s=s.replace('sha256.Sum256([]byte(strings.ToUpper(recoveryCleaner.Replace(code))))','sha256.Sum256([]byte(code))',1)"

mutate "kurtarma kodu ikinci kez kullanılabiliyor" "$STO" \
    "s=s.replace('WHERE hash = ? AND used_at IS NULL\`','WHERE hash = ?\`',1)"

echo "== Alarm yaşam döngüsü =="

mutate "kurtarma alarmı yalnız ilk kullanımda bildiriyor (sabit kimlik)" "$HND" \
    "s=s.replace('+ \":\" + fp + \":\" + use,','+ \":\" + fp + \":\" + use[:0],',1)"

mutate "kapatma kilit ve kurtarma alarmlarını kapatmıyor" "$HND" \
    "s=s.replace('\ts.clearTOTPAlarms(ctx, alarm.KindLoginLockout, alarm.KindLoginRecovery)\n','',1)"

mutate "sıfırlama kilit ve kurtarma alarmlarını kapatmıyor" "$RST" \
    "s=s.replace('\tif err := closeTOTPAlarms(ctx, db); err != nil {','\tif err := error(nil); err != nil {',1)" \
    "./cmd/kadrand/"

echo "== Adım yükseltme (kapatma, yeniden kurulum) =="

mutate "kapatma taze kod istemiyor (yanlış kod yok sayılıyor)" "$HND" \
    "s=s.replace('\tif err := s.stepUp(ctx, \"totp.disable\", msgDisableCode, fp, st, p, s.now()); err != nil {','\tif err := s.stepUp(ctx, \"totp.disable\", msgDisableCode, fp, st, p, s.now()); false && err != nil {',1)"

mutate "yeniden kurulum güncel kod istemiyor" "$HND" \
    "s=s.replace('\tif st.Enabled() {\n\t\tp := newProof(req.GetCurrentCode(), req.GetRecoveryCode())','\tif false && st.Enabled() {\n\t\tp := newProof(req.GetCurrentCode(), req.GetRecoveryCode())',1)"

echo "== İstemci =="

mutate "sarılmış oturum hatası tanınmıyor (login ipucu kaybolur)" "$CLI" \
    "s=s.replace('\tvar gs interface{ GRPCStatus() *status.Status }\n\tif !errors.As(err, &gs) {\n\t\treturn false\n\t}\n\tst := gs.GRPCStatus()','\tst, ok := status.FromError(err)\n\tif !ok || err == nil {\n\t\treturn false\n\t}',1)" \
    "./internal/client/"

echo "== Kurulum ve kod istemi (K-156) =="

mutate "6 rakam olmayan kod sunucuya gidiyor (kilide sayılır)" "$KCL" \
    "s=s.replace('return len(s) == totp.Digits &&','return true || len(s) == totp.Digits &&',1)" \
    "./internal/cli/"

mutate "boşluklu kod (123 456) yerelde reddediliyor" "$KCL" \
    "s=s.replace('code := strings.ReplaceAll(raw, \" \", \"\")','code := raw',1)" \
    "./internal/cli/"

mutate "bozuk girişte yeniden sorulmuyor (kurulumda yeni sır gerekir)" "$KCL" \
    "s=s.replace('if try == maxCodeTries {','if true {',1)" \
    "./internal/cli/"

mutate "kurulum anahtarı koda yazılınca söylenmiyor" "$KCL" \
    "s=s.replace('case len(code) >= 16 &&','case false && len(code) >= 16 &&',1)" \
    "./internal/cli/"

mutate "kurtarma kodu da 6 hane denetiminden geçiyor" "$KCL" \
    "s=s.replace('\tif recovery {\n\t\treturn c.prompt(\"recovery code\")','\tif false && recovery {\n\t\treturn c.prompt(\"recovery code\")',1)" \
    "./internal/cli/"

mutate "kurulum anahtarı boşlukla gruplanıyor (canlıda uygulama reddetti)" "$KCL" \
    "s=s.replace('b.GetSecretBase32())','b.GetSecretBase32()[:4]+\" \"+b.GetSecretBase32()[4:])',1)" \
    "./internal/cli/"

mutate "kurulumda QR yazılmıyor" "$KCL" \
    "s=s.replace('\t\tfmt.Fprint(c.sensitive(), q)','\t\t_ = q',1)" \
    "./internal/cli/"

mutate "QR'a tam link giriyor (varsayılanlar atılmıyor, kod büyüyor)" "$KCL" \
    "s=s.replace('qrBlock(qrLink(b.GetOtpauthUri()))','qrBlock(b.GetOtpauthUri())',1)" \
    "./internal/cli/"

mutate "QR normal renkli (açık modül blok, beyaz kutu)" "$KQR" \
    "s=s.replace('return code.Black(x-qrQuiet, y-qrQuiet)','return !code.Black(x-qrQuiet, y-qrQuiet)',1)" \
    "./internal/cli/"

mutate "QR sessiz bölgesi 4 değil 1 modül" "$KQR" \
    "s=s.replace('const qrQuiet = 4','const qrQuiet = 1',1)" \
    "./internal/cli/"

mutate "QR hata düzeltmesi M (kod büyüyor)" "$KQR" \
    "s=s.replace('qr.Encode(text, qr.L)','qr.Encode(text, qr.M)',1)" \
    "./internal/cli/"

mutate "QR linkinden varsayılan olmayan değer de atılıyor (8 hane)" "$KQR" \
    "s=s.replace('if len(q[k]) == 1 && q[k][0] == v {','if len(q[k]) == 1 && (q[k][0] == v || true) {',1)" \
    "./internal/cli/"

mutate "bozuk link QR için yeniden yazılıyor" "$KQR" \
    "s=s.replace('\tif err != nil {\n\t\treturn uri','\tif false && err != nil {\n\t\treturn uri',1)" \
    "./internal/cli/"

echo "== Kurulum etiketi (K-157) =="

mutate "etikette kurulum tarihi yok (yeniden kurulum aynı adlı kayıt bırakır)" "$HND" \
    "s=s.replace('return host + \" \" + now.UTC().Format(time.DateOnly)','return host',1)"

mutate "etiketteki gün UTC değil, sunucunun yerel saati" "$HND" \
    "s=s.replace('now.UTC().Format(time.DateOnly)','now.Format(time.DateOnly)',1)"

echo "== Oturum seçenekleri (K-177) =="

mutate "bilinmeyen politika 7 gün sayılıyor" "$POL" \
    "s=s.replace('if p == PolicySevenDays {\n\t\treturn sevenDays','if p != PolicyEightHours {\n\t\treturn sevenDays',1)"

mutate "seçenek değişince eski jetonlar yaşıyor" "$SPO" \
    "s=s.replace('generation = generation + 1','generation = generation',1)"

mutate "seçenek başka kuruluma yazılıyor" "$SPO" \
    "s=s.replace('token_key = ?','(token_key = ? OR 1)',1)"

mutate "seçenek başka kuşağa yazılıyor" "$SPO" \
    "s=s.replace('AND generation = ?','AND (generation = ? OR 1)',1)"

mutate "doğrulanmamış sır etkin oluyor" "$STO" \
    "s=s.replace('AND pending_secret = ?','AND (pending_secret = ? OR pending_secret IS NOT NULL)',1)"

mutate "7 günlük jetonu eski sunucu da okuyor" "$TOK" \
    "s=s.replace('if c.Long {','if false {',1)"

mutate "7 günlük giriş kısa jeton basıyor" "$HND" \
    "s=s.replace('Long: p != totp.PolicyEightHours','Long: false',1)"

mutate "yinelenen kod kurtarma kodunu harcatıyor" "$FRE" \
    "s=s.replace('len(md.Get(totp.CodeMetadataKey)) > 1 || ','',1)"

mutate "silme taze kod istemiyor" "$SES" \
    "s=s.replace('return s.checkFreshCode(ctx, id.Fingerprint, method, st)','return nil',1)"

mutate "sınıflanmamış yöntem kodsuz geçiyor" "$FRE" \
    "s=s.replace('return needs || !listed','return needs && listed',1)"

mutate "8 saatlik oturumda da kod isteniyor" "$FRE" \
    "s=s.replace('st.Policy == totp.PolicyEightHours || !needsFreshCode(method)','!needsFreshCode(method)',1)"

mutate "birden çok oturum jetonundan ilki deneniyor" "$FRE" \
    "s=s.replace('if len(v) != 1 {','if len(v) == 0 {',1)"

mutate "seçenek taze kodsuz değişiyor" "$SPA" \
    "s=s.replace('if err := s.stepUp(ctx, \"session.policy\", msgPolicyCode, fp, st, p, now); err != nil {','if err := s.stepUp(ctx, \"session.policy\", msgPolicyCode, fp, st, p, now); false {',1)"

mutate "giriş seçeneğin süresini kullanmıyor" "$HND" \
    "s=s.replace('now.Add(p.Lifetime())','now.Add(totp.TokenLifetime)',1)"

# İstemci tarafı: kod sorma ve komut.
mutate "kod yazılırken komutun süresi işliyor" "$CFR" \
    "s=s.replace('context.WithTimeout(asker.base, left)','context.WithTimeout(asker.base, min(left, time.Until(deadline)))',1)" "./internal/client/"

mutate "ikinci deneme sınırsız" "$CFR" \
    "s=s.replace('if limited {','if false && limited {',1)" "./internal/client/"

mutate "kurtarma kodu uygulama kodu diye gidiyor" "$CFR" \
    "s=s.replace('if p.Recovery != \"\" {\n\t\tkey, value = totp.RecoveryMetadataKey','if p.Recovery != \"\" {\n\t\tkey, value = totp.CodeMetadataKey',1)" "./internal/client/"

mutate "akışta kod sorulmuyor" "$CFR" \
    "s=s.replace('if err != nil && !s.received && s.cancel == nil {','if false {',1)" "./internal/client/"

mutate "akışta istek yeniden gönderilmiyor" "$CFR" \
    "s=s.replace('\ts.request = m\n','',1)" "./internal/client/"

mutate "her hata kod sorduruyor" "$CFR" \
    "s=s.replace('asker.ask == nil || !IsFreshCodeError(err)','asker.ask == nil',1)" "./internal/client/"

mutate "destek öğrenilemeden TOTP yarım açılıyor" "$SCL" \
    "s=s.replace('\tdefault: // öğrenilemedi','\tcase codes.DeadlineExceeded:\n\t\treturn nil\n\tdefault: // öğrenilemedi',1)" "./internal/cli/"

mutate "seçeneği bilmeyen sunucuda TOTP yarım açılıyor" "$SCL" \
    "s=s.replace('\t\treturn errors.New(msgPolicyUnsupported)\n\tdefault','\t\treturn nil\n\tdefault',1)" "./internal/cli/"

mutate "vazgeçilen çağrı kod gelince yine yapılıyor" "$CFR" \
    "s=s.replace('\tif errors.Is(ctx.Err(), context.Canceled) {\n\t\treturn nil','\tif false && errors.Is(ctx.Err(), context.Canceled) {\n\t\treturn nil',1).replace('\t\tif errors.Is(ctx.Err(), context.Canceled) {\n\t\t\tcancel()','\t\tif false && errors.Is(ctx.Err(), context.Canceled) {\n\t\t\tcancel()',1)" "./internal/client/"

mutate "arada kapanan TOTP başarı sayılıyor" "$SCL" \
    "s=s.replace('if !st.GetEnabled() {','if false {',1)" "./internal/cli/"

mutate "istem Ctrl+C ile bitmiyor" "$KCL" \
    "s=s.replace('\t\treturn r.line, r.err\n\tcase <-c.done:\n\t\treturn \"\", context.Canceled\n','\t\treturn r.line, r.err\n',1)" "./internal/cli/"

mutate "yeni jeton kaydedilmiyor" "$SCL" \
    "s=s.replace('if err := c.saveSession(raw, resp.GetSessionToken(), exp); err != nil {','if err := error(nil); err != nil {',1)" "./internal/cli/"

mutate "kurtarma kodunun yanacağı söylenmiyor" "$SCL" \
    "s=s.replace('\tfmt.Fprintln(c.stderr, msgRecoveryBurn)\n','',1)" "./internal/cli/"

restore
if [[ $fail -ne 0 ]]; then
    echo
    echo "En az bir mutasyon yakalanmadı — testler iddia ettikleri şeyi korumuyor."
    exit 1
fi

echo
echo "Bütün mutasyonlar yakalandı."
