package totp

import "time"

// Policy, bir girişin ne kadar geçerli kaldığıdır (K-177). Sunucuda durur:
// istemci kendi süresini seçemez.
type Policy string

const (
	PolicyEightHours Policy = "eight-hours"
	// PolicySevenDays'te geri alınamaz işlemler ayrıca taze kod ister
	// (internal/api/freshcode.go).
	PolicySevenDays Policy = "seven-days"

	sevenDays = 7 * 24 * time.Hour
)

// Valid, politikanın bilinen bir değer olduğunu söyler.
func (p Policy) Valid() bool { return p == PolicyEightHours || p == PolicySevenDays }

// Lifetime, jetonun süresidir. Bilinmeyen değer en dar süreyi alır.
func (p Policy) Lifetime() time.Duration {
	if p == PolicySevenDays {
		return sevenDays
	}
	return TokenLifetime
}
