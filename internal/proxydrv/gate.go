package proxydrv

import (
	"crypto/sha256"
	"encoding/hex"
)

// gateHandler, kadran-caddy'nin parola soran modülü (build/caddy/gate).
const gateHandler = "kadran_gate"

// GateHash, uygulamanın önündeki parolanın saklanan özeti (K-193). Düz SHA-256
// yeterli: parolayı insan seçmez, istemci rastgele üretir (NewGatePassword).
func GateHash(password string) string {
	sum := sha256.Sum256([]byte(password))
	return hex.EncodeToString(sum[:])
}

// ValidGate, metnin GateHash biçiminde olduğunu söyler.
func ValidGate(hash string) bool {
	raw, err := hex.DecodeString(hash)
	return err == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == hash
}
