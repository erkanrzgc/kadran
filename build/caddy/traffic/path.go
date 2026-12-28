package traffic

import (
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Other, olduğu gibi yazılamayan yolların ortak satırı.
	Other  = "other"
	hidden = "{id}"

	// longRun, bir adreste kelime sayılamayacak kadar uzun kesintisiz dizi.
	longRun = 20
	// mixedTurns, harfle rakam ya da küçükle büyük harf arasında bu kadar
	// geçen dizi koddur: "x7k2p9" ve "eyJhbGciOiJI" öyledir; "nextjs15", "e2e"
	// ve "JavaScript" değildir.
	mixedTurns = 3
	// longNumber basamaklı bir sayı ya da parçada toplam manyDigits rakam
	// sipariş, telefon ya da adrestir; yıl, tarih ve sürüm değildir.
	longNumber = 6
	manyDigits = 9
)

var (
	uuid = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	ipv4 = regexp.MustCompile(`[0-9]{1,3}(?:[.-][0-9]{1,3}){3}`)
)

// pageOf, sayfa listesine yazılacak yol; sayfa açılışı olmayan istekte boş.
// Yalnız tarayıcının sayfa isteği sayılır: betik, resim ve API çağrısı girmez.
func pageOf(r *http.Request, path string, status int, contentType string) string {
	if r.Method != http.MethodGet {
		return ""
	}
	switch status {
	case http.StatusOK:
		if !strings.HasPrefix(contentType, "text/html") {
			return ""
		}
	case http.StatusNotModified:
		// 304 içerik türü taşımaz; istenen türe bakılır.
		if !strings.Contains(r.Header.Get("Accept"), "text/html") {
			return ""
		}
	default:
		return ""
	}
	return cleanPath(path)
}

// cleanPath, yoldaki kimlik ve belirteçleri {id} yapar. Sorgu metni buraya hiç
// gelmez.
func cleanPath(path string) string {
	if !strings.HasPrefix(path, "/") || !utf8.ValidString(path) || strings.ContainsFunc(path, func(c rune) bool { return !unicode.IsPrint(c) }) {
		return Other
	}
	list := strings.Split(path, "/")
	for i, segment := range list {
		if private(segment) {
			list[i] = hidden
		}
	}
	if clean := strings.Join(list, "/"); len(clean) <= maxPath {
		return clean
	}
	return Other
}

// private, parçanın bir kişiye ya da kayda özel olabileceğini söyler: e-posta,
// IP adresi, UUID, sayı, uzun ya da harf-rakam karışık belirteç.
func private(segment string) bool {
	if strings.Contains(segment, "@") || strings.Count(segment, ":") > 1 || uuid.MatchString(segment) || ipv4.MatchString(segment) {
		return true
	}
	letters, digits, number, run, turns := 0, 0, 0, 0, 0
	var last rune
	for _, c := range segment {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			number, run, turns, last = 0, 0, 0, 0
			continue
		}
		run++
		if unicode.IsDigit(c) {
			digits++
			number++
		} else {
			letters++
			number = 0
		}
		if last != 0 && (unicode.IsDigit(c) != unicode.IsDigit(last) || unicode.IsUpper(c) && unicode.IsLower(last)) {
			turns++
		}
		last = c
		if number >= longNumber || run >= longRun || turns >= mixedTurns {
			return true
		}
	}
	return digits >= manyDigits || digits > 0 && letters == 0
}
