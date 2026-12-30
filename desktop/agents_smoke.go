//go:build windows && smoke

package main

import "github.com/erkanrzgc/kadran/desktop/internal/bridge"

// agentCommand, duman testi bu bilgisayardaki komutu çalıştırmasın diye sabit yanıt verir.
func agentCommand() bridge.AgentCommand {
	return bridge.AgentCommand{Installed: true, Version: "v0.32.0"}
}
