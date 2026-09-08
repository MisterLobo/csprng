package main

import (
	"context"
	"os"

	"github.com/csprng/core/internal/server"
	"github.com/joho/godotenv"
)

func main() {
	// Load .env file if present (dev-only; prod relies on injected env vars)
	_ = godotenv.Load()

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


