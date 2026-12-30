package proxydrv

// limitHandler, kadran-caddy'nin istek sınırı modülü (build/caddy/limit).
const limitHandler = "kadran_limit"

// Bir ziyaretçinin dakikada gönderebileceği istek sayısı için kabul edilen
// aralık (K-210). Alt sınır, uyanma sayfasının 3 saniyede bir yenilenmesine de yeter.
const (
	MinRequestLimit = 30
	MaxRequestLimit = 100_000
)

// ValidRequestLimit: 0 sınır yok demektir.
func ValidRequestLimit(n uint32) bool {
	return n == 0 || n >= MinRequestLimit && n <= MaxRequestLimit
}
