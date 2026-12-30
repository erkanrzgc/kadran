package domaincheck

import (
	"context"
	"strings"
)

// freeSuffixes, içindeki IP adresini cevap olarak veren iki açık DNS hizmeti
// (K-199). Aynı ekip işletiyor ama Let's Encrypt sınırları ayrı sayılıyor.
var freeSuffixes = []string{"sslip.io", "nip.io"}

// FreeNames, alan adı olmayan sunucu için hazır adresler: etiket "blog", sunucu
// 192.0.2.10 ise blog.192-0-2-10.sslip.io. Sunucunun genel bir IPv4 adresi
// bilinmiyorsa boş döner: özel adrese Let's Encrypt ulaşamaz.
func (c Checker) FreeNames(ctx context.Context, label, serverHost string) []string {
	v4 := family(serverAddrs(ctx, c.Resolver, serverHost), true)
	label = strings.Trim(label, "-")
	if len(v4) == 0 || label == "" {
		return nil
	}
	host := label + "." + strings.ReplaceAll(v4[0].String(), ".", "-") + "."
	names := make([]string, len(freeSuffixes))
	for i, suffix := range freeSuffixes {
		names[i] = host + suffix
	}
	return names
}
