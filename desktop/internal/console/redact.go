package console

import (
	"regexp"
	"slices"
	"strings"
)

const redacted = "***"

// maskedFlags, değeri arıtılan bayraklar: env ve build-arg KEY=değer
// biçiminde sır taşır, dağıtım ve başlatma komutları her biçimde. Geçmişten geri çağrılan *** değerini reddeden denetim (R9) de bu
// listeye bakar.
var maskedFlags = []string{"env", "build-arg", "preview-env", "pre-deploy", "post-deploy", "start"}

// wholeFlags, değeri "=" içerse de tümü gizlenen bayraklar: kabuk komutunda sır
// "="ten önce de olabilir. Boş değer (komutu kaldırır) görünür kalır.
var wholeFlags = []string{"pre-deploy", "post-deploy", "start"}

// Redact, argümanları insanın göreceği tek satıra çevirir (geçmiş ve onay
// kutusu): maskedFlags değerleri, Go'nun flag paketinin kabul ettiği her
// yazımda (-ad ya da --ad; ayrı ya da "=" ile; tekrarlı) KEY=*** olur, "="sız
// değer *** olur. Boşluk ya da tırnak içeren sözcük çift tırnağa alınır;
// içindeki " ve \ ters bölüyle kaçırılır (yalnız gösterim içindir).
func Redact(args []string) string {
	out := maskWords(args)
	// Normalize -s bayrağını satırın her yerinden söker: komut ve `-env`in değeri
	// onsuz da okunur, iki okumadan birinin gizlediği gizli kalır.
	rest, at := withoutServerFlags(args)
	for i, w := range maskWords(rest) {
		if w != rest[i] {
			out[at[i]] = w
		}
	}
	maskUnbanAddress(rest, at, out)
	for i, w := range out {
		out[i] = quote(w)
	}
	return strings.Join(out, " ")
}

// maskUnbanAddress: yazılan adres kişisel veridir (K-180) ve satır geçmişe
// doğrulanmadan önce düşer. `security unban`dan sonra yalnız -sudo ile
// kullanıcı@sunucu görünür kalır; yanlış yazılmış satırda da öyle.
func maskUnbanAddress(args []string, at []int, out []string) {
	i := commandStart(args)
	if i+1 >= len(args) || args[i] != "security" || args[i+1] != "unban" {
		return
	}
	flags := true
	for i += 2; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		isSudo := (name == "-sudo" || name == "--sudo") && (!joined || value == "true" || value == "false")
		switch {
		case flags && args[i] == "--":
			flags = false
		case flags && isSudo, sshTarget.MatchString(args[i]):
		default:
			out[at[i]] = redacted
		}
	}
}

// sshTarget: adı harfle başlayan kullanıcı@sunucu. Adres ya da bayrakla
// başlayan bir sözcük, içinde @ geçse de hedef sayılmaz.
var sshTarget = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]*@[^@=\s]+$`)

// commandStart, baştaki "kadran" sözcüklerini atlar. Çalıştırma yolu ikisine
// kadar atar (gate.go ve Normalize); arıtma daha azını tanırsa sır açık kalır.
func commandStart(args []string) int {
	i := 0
	for i < len(args) && args[i] == "kadran" {
		i++
	}
	return i
}

// maskWords, sır taşıyan sözcükleri gizlenmiş yeni bir dilim döner.
func maskWords(args []string) []string {
	args = maskSecretPositionals(args)
	out := slices.Clone(args)
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, joined := strings.Cut(a, "=")
		switch {
		case isMaskedFlag(a) && i+1 < len(args):
			i++
			out[i] = maskFlagValue(a, args[i])
		case joined && isMaskedFlag(name):
			out[i] = name + "=" + maskFlagValue(name, value)
		}
	}
	return out
}

// withoutServerFlags, stripServerFlags'ın atacağı sözcükler çıkarılmış satırı
// ve kalan her sözcüğün asıl yerini döner. Değersiz son -s yerinde kalır.
func withoutServerFlags(args []string) (rest []string, at []int) {
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case (w == "-s" || w == "--s") && i+1 < len(args):
			i++
		case strings.HasPrefix(w, "-s=") || strings.HasPrefix(w, "--s="):
		default:
			rest = append(rest, w)
			at = append(at, i)
		}
	}
	return rest, at
}

// sessionChoices, `session policy`nin düz gösterilen değerleri.
var sessionChoices = []string{"ssh", "7d", "8h"}

// codeCommands: sunucunun taze kod isteyebildiği komutlar (K-177) ve düz
// gösterilen konum değeri sayısı. Fazladan yazılan ve koda benzeyen sözcük
// *** olur; hedef gibi ötekiler görünür kalır.
var codeCommands = map[string]int{
	"app auto-deploy": 2, "app update": 1, "app backup": 1, "app restore": 2, "app upgrade": 1,
	"app delete": 1, "backup create": 0, "github connect": 0, "github disconnect": 0,
	"db backup": 1, "db delete": 1, "db restore": 2, "db upgrade": 1,
	"redis backup": 1, "redis delete": 1, "redis restore": 2, "redis upgrade": 1,
}

// codeShape: rakamlar (6 haneli kod, boşluklu da) ya da kurtarma kodu. Sunucu
// kurtarma kodunu tiresiz de kabul eder (internal/totp/recovery.go).
var codeShape = regexp.MustCompile(`^([0-9 ]+|[A-Za-z0-9]{5}-?[A-Za-z0-9]{5})$`)

// appName, sunucunun kabul ettiği uygulama adı (internal/api/appvalidate.go).
// Kod biçiminde olup buna uymayan ilk sözcük uygulama olamaz: o da gizlenir.
var appName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// codeFlag: CLI'da olmayan ama kod taşıyacağı adından belli bayrak
// (-code, -recovery); ardındaki sözcük uygulama adı sayılmaz.
var codeFlag = regexp.MustCompile(`(?i)^--?[a-z-]*(code|recovery|totp|otp)[a-z-]*$`)

// commonValue: bütün komutlarda değer alan bayraklar (sunucu adı, süre).
var commonValue = regexp.MustCompile(`^--?(s|timeout)$`)

// updateValue: `app update`in değer alan bayrakları. Değerleri (dal adı, sayı)
// koda benzeyebilir ama kod değildir; konum değeri de sayılmaz.
var updateValue = regexp.MustCompile(`^--?(branch|build-type|domain|env|env-rm|error-text|error-title|health-path|image|maintenance-text|maintenance-title|post-deploy|pre-deploy|preview-domain|preview-env|preview-env-rm|previews|rate-limit|redirect|redirect-rm|replicas|sleep-after|start|start-seconds|user|volume|volume-rm)$`)

// maskTypedCodes, codeCommands'tan birinin satırındaki kodları gizler.
func maskTypedCodes(args []string, start int) []string {
	if start+1 >= len(args) {
		return args
	}
	command := args[start] + " " + args[start+1]
	plain, ok := codeCommands[command]
	if !ok {
		return args
	}
	out := slices.Clone(args)
	first := plain > 0
	for i := start + 2; i < len(out); i++ {
		name, value, joined := strings.Cut(out[i], "=")
		if commonValue.MatchString(name) || (command == "app update" && updateValue.MatchString(name)) {
			if !joined {
				i++
			}
			continue
		}
		isCode := codeShape.MatchString(out[i])
		switch {
		case isCode && codeFlag.MatchString(args[i-1]):
			out[i] = redacted
		case strings.HasPrefix(out[i], "-"):
			// Tek karakter kod olamaz: `-www=1` geçmişten yeniden çalışabilsin.
			if joined && len(value) > 1 && codeShape.MatchString(value) {
				out[i] = name + "=" + redacted
			}
		case command == "app auto-deploy" && plain == 2:
			// İlk konum on/off, uygulama adı ikinci konumda.
			if isCode {
				out[i] = redacted
			}
			plain--
		case plain > 0:
			if first && isCode && !appName.MatchString(out[i]) {
				out[i] = redacted
			}
			first = false
			plain--
		case isCode:
			out[i] = redacted
		}
	}
	return out
}

var cloudflareCommands = []string{"connect", "status", "disconnect"}

// maskSecretPositionals: login, session, totp ve cloudflare alt komutlarına yazılan değerler (kod,
// kurtarma kodu) -env değeri gibi sırdır ve CLI reddetse bile satır geçmişe
// düşerdi. Komuttan sonraki tireli olmayan her sözcük *** olur, tireli
// "ad=değer" değeri *** olur. Çalışan komut değişmez; yalnız gösterim.
func maskSecretPositionals(args []string) []string {
	start := commandStart(args)
	if start >= len(args) {
		return args
	}
	rest := start + 1
	switch args[start] {
	case "login":
	case "totp":
		rest++
	case "session":
		rest++
		if rest < len(args) && slices.Contains(sessionChoices, args[rest]) {
			rest++
		}
	case "cloudflare":
		return maskAfterSubcommand(args, start+1, cloudflareCommands...)
	default:
		return maskTypedCodes(args, start)
	}
	out := slices.Clone(args)
	for i := rest; i < len(out); i++ {
		name, _, joined := strings.Cut(out[i], "=")
		switch {
		case strings.HasPrefix(out[i], "-") && joined:
			out[i] = name + "=" + redacted
		case !strings.HasPrefix(out[i], "-"):
			out[i] = redacted
		}
	}
	return out
}

// maskAfterSubcommand: hiç argüman almayan komutta alt komuttan başka her sözcük
// *** olur. Cloudflare anahtarı istemde sorulur ama yanlışlıkla satıra
// yapıştırılabilir; "-" ile de başlayabildiği için bayrak ayrımı yapılmaz.
func maskAfterSubcommand(args []string, at int, subcommands ...string) []string {
	if at < len(args) && slices.Contains(subcommands, args[at]) {
		at++
	}
	out := slices.Clone(args)
	for i := at; i < len(out); i++ {
		out[i] = redacted
	}
	return out
}

// isMaskedFlag: a, maskedFlags'tan birinin tek ya da çift tireli adı.
func isMaskedFlag(a string) bool {
	for _, f := range maskedFlags {
		if a == "-"+f || a == "--"+f {
			return true
		}
	}
	return false
}

func maskFlagValue(flag, value string) string {
	if !slices.Contains(wholeFlags, strings.TrimLeft(flag, "-")) {
		return maskEnv(value)
	}
	if value == "" {
		return ""
	}
	return redacted
}

// maskEnv, "KEY=değer" için KEY=***, "="sız değer için *** döner.
func maskEnv(v string) string {
	if k, _, ok := strings.Cut(v, "="); ok {
		return k + "=" + redacted
	}
	return redacted
}

func quote(w string) string {
	if w != "" && !strings.ContainsAny(w, " \t\"'") {
		return w
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(w) + `"`
}
