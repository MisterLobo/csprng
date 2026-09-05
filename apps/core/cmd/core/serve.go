// Package main is the entry point for the csprng/core HTTP+gRPC server.
package main

import (
	"context"

	"github.com/csprng/core/internal/server"
)

func runServer() {
	server.Run(context.Background())
}
