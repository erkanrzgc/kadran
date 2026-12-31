//go:build windows && !smoke

package main

import "github.com/erkanrzgc/kadran/desktop/internal/bridge"

// agentCommand nil: komut bu bilgisayarda aranır.
var agentCommand func() bridge.AgentCommand
