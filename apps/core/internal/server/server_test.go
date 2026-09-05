package server

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"
)

func TestRunStartsAndStops(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping server start test in short mode")
	}

	// Check if ports are available
	if !arePortsAvailable(":8080", ":50051") {
		t.Skip("ports 8080 or 50051 already in use")
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		Run(ctx)
	}()

	// Wait for server to start
	time.Sleep(2 * time.Second)

	// Server should be up
	conn, err := net.Dial("tcp", "localhost:8080")
	if err != nil {
		cancel()
		t.Fatalf("server not responding: %v", err)
	}
	conn.Close()

	// Shutdown
	cancel()
	wg.Wait()
}

func TestRunGracefulShutdown(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping server shutdown test in short mode")
	}

	// Check if ports are available
	if !arePortsAvailable(":8080", ":50051") {
		t.Skip("ports 8080 or 50051 already in use")
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		Run(ctx)
	}()

	// Wait for server to start
	time.Sleep(2 * time.Second)

	// Shutdown via context cancellation
	cancel()
	wg.Wait()

	// Server should be down now - give it a moment to clean up
	time.Sleep(500 * time.Millisecond)

	// Server should not be responding
	conn, err := net.Dial("tcp", "localhost:8080")
	if err == nil {
		conn.Close()
		t.Fatal("server should not be responding after shutdown")
	}
}

func arePortsAvailable(addresses ...string) bool {
	for _, addr := range addresses {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return false
		}
		ln.Close()
	}
	return true
}
