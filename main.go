package main

import (
	// Embedded Mozilla root CAs, used only when the host has no system
	// root store (the scratch container image ships none), so the cloud
	// client can verify TLS. A host with its own roots keeps using them.
	_ "golang.org/x/crypto/x509roots/fallback"

	"github.com/gizmo-platform/gameday/internal/cmd"
)

func main() {
	cmd.Entrypoint()
}
