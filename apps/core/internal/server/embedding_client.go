package server

// TKT-106y: the G→P embedding client.
//
// ADR-018b moves the embedding hop from the client to the server side:
// G asks P for the query embedding over gRPC, then runs the ANN
// itself. This file is the CLIENT half of that hop — the dial and the
// construction, nothing else. The call itself lives in
// pipeline_wiring.go, because the call's deadline, its bearer
// forwarding and its degraded path are the composed handler's
// contract.

import (
	"errors"
	"fmt"
	"strings"

	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// newEmbeddingServiceClient builds the G→P embedding client for the
// configured target, and returns the connection so the caller can close
// it at shutdown.
//
// THE DIAL IS LAZY, and that is a REQUIREMENT rather than a style
// choice:
//
//   - grpc.NewClient does not connect, and no grpc.WithBlock() is
//     passed, so construction NEVER fails on an unreachable P. The
//     repo's own harness runs `go test ./...` under `env -i` with an
//     allowlist that carries no application configuration
//     (apps/core/scripts/test.sh), so the default target answers
//     nothing — construction must still succeed.
//   - An unreachable P must surface as the composed handler's DEGRADED
//     path (an empty ranked set, degraded=true, a notice that names the
//     degradation), never as a construction error and never as a
//     startup panic.
//
// The credentials are the mesh-internal insecure ones, matching the
// gateway's own gRPC clients: the gRPC port is not exposed outside the
// cluster (ADR-005), and this repository carries no transport
// credentials to configure.
func newEmbeddingServiceClient(target string) (searchv1.EmbeddingServiceClient, *grpc.ClientConn, error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return nil, nil, errors.New("embedding service target is empty")
	}
	conn, err := grpc.NewClient(trimmed, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, fmt.Errorf("build embedding service client for %q: %w", trimmed, err)
	}
	return searchv1.NewEmbeddingServiceClient(conn), conn, nil
}
