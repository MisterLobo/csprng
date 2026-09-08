package main

import (
	"context"
	"os"

	"github.com/csprng/core/internal/server"
)

func main() {
	autoMigrate := false
	for _, arg := range os.Args[1:] {
		if arg == "--auto-migrate" || arg == "-auto-migrate" {
			autoMigrate = true
			break
		}
	}
	if autoMigrate {
		os.Setenv("CSPRNG_AUTO_MIGRATE", "1")
	}
	server.Run(context.Background())
}
