package execclient

import "regexp"

// networkGone, ağ KİMLİĞİYLE eşleşir: konteyner ağa adıyla değil kimliğiyle bağlı.
var networkGone = regexp.MustCompile(`network [0-9a-f]{64} not found`)

// NetworkGone, konteynerin bağlı olduğu ağın silinmiş olduğunu söyler. Böyle
// bir konteyner, aynı adla yeni ağ açılsa da bir daha başlamaz; silinip
// yeniden kurulmalıdır. Yürütücü bu durumu ayrıca bildirmiyor, Docker'ın
// iletisi okunuyor: ileti değişirse onarım çalışmaz, yanlış bir şey silinmez.
func NetworkGone(err error) bool {
	return err != nil && networkGone.MatchString(err.Error())
}
