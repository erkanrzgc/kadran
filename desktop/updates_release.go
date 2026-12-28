//go:build windows && !smoke

package main

import (
	"github.com/erkanrzgc/kadran/desktop/internal/bridge"
	"github.com/erkanrzgc/kadran/desktop/internal/updates"
)

func newReleaseReader() bridge.ReleaseReader { return updates.Latest }
