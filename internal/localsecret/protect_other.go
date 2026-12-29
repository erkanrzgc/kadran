//go:build !windows

package localsecret

// Protected, değerin diskte mühürlü durduğunu söyler.
const Protected = false

// Protect ve Unprotect burada değeri değiştirmez: koruma dosyanın izinleridir.
func Protect(b []byte) ([]byte, error) { return b, nil }

// Unprotect, Protect'in tersidir.
func Unprotect(b []byte) ([]byte, error) { return b, nil }
