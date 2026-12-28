//go:build !windows

package fleet

func platform() (cipherFunc, cipherFunc) { return nil, nil }
