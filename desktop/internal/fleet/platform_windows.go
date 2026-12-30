package fleet

import "github.com/erkanrzgc/kadran/internal/localsecret"

func platform() (cipherFunc, cipherFunc) { return localsecret.Protect, localsecret.Unprotect }
