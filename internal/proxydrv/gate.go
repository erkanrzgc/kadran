package proxydrv

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// gateHandler, kadran-caddy'nin parola soran modülü (build/caddy/gate).
const gateHandler = "kadran_gate"

// gatePrefix, rota karşılaştırmasında parolanın özetini hedeflerden ayırır.
const gatePrefix = "gate "

// GateHash, uygulamanın önündeki parolanın saklanan özeti (K-193). Düz SHA-256
// yeterli: parolayı insan seçmez, istemci rastgele üretir (NewGatePassword).
func GateHash(password string) string {
	sum := sha256.Sum256([]byte(password))
	return hex.EncodeToString(sum[:])
}

// hideGate, hata metnine parolanın özetini yazmaz; olup olmadığı görünür.
func hideGate(dials []string) []string {
	out := make([]string, len(dials))
	for i, dial := range dials {
		if strings.HasPrefix(dial, gatePrefix) {
			dial = gatePrefix + "(hidden)"
		}
		out[i] = dial
	}
	return out
}

// ValidGate, metnin GateHash biçiminde olduğunu söyler.
func ValidGate(hash string) bool {
	raw, err := hex.DecodeString(hash)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == hash
}
