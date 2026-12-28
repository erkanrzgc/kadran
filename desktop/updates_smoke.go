//go:build windows && smoke

package main

import (
	"context"

	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
)

// Duman testi github.com'a sormaz.
func newReleaseReader() bridge.ReleaseReader {
	return func(context.Context) (string, error) { return "v99.0.0", nil }
}
