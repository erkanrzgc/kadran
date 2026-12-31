package notify

import (
	"slices"
	"time"
)

// critical, sunucunun ciddiyet adı; sessiz saatte de gösterilen tek ciddiyet.
const critical = "ALARM_SEVERITY_CRITICAL"

// Rules, bu bilgisayarın bildirim seçimleri (K-223). Sunucunun Telegram ve
// e-posta uyarılarını değiştirmez.
type Rules struct {
	Enabled bool
	// Muted, bildirimi istenmeyen alarm türleri.
	Muted []string
	// Quiet açıkken QuietFrom ile QuietTo arasında (gece yarısından dakika)
	// yalnız kritik alarm gösterilir. Aralık gece yarısını aşabilir.
	Quiet              bool
	QuietFrom, QuietTo int
}

func (r Rules) muted(a Alarm) bool { return slices.Contains(r.Muted, a.Kind) }

// waits: alarm sessiz saatin bitmesini bekler.
func (r Rules) waits(a Alarm, now time.Time) bool {
	if !r.Quiet || a.Severity == critical {
		return false
	}
	at := now.Hour()*60 + now.Minute()
	if r.QuietFrom <= r.QuietTo {
		return at >= r.QuietFrom && at < r.QuietTo
	}
	return at >= r.QuietFrom || at < r.QuietTo
}
