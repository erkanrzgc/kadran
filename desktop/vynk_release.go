//go:build windows && !smoke

package main

import "github.com/erkanrzgc/kadran/desktop/internal/bridge"

func newVynk() bridge.VynkClient { return bridge.NewVynk() }
