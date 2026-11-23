package main

// TKT-391 (user ruling, verbatim twice): "the sync must call the embedding
// rpc not http". The CLI's embedding leg now calls the embedding gRPC seam
// (searchv1.EmbeddingService.EmbedQuery via providersync.GRPCEmbeddingGenerator),
// exactly as the provider.activated consumer does
// (internal/server/provider_activated.go:151). The HTTP client in main.go
// is kept for other callers but is no longer wired into this command.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	searchv1 "github.com/csprng/core/internal/grpc/pb/csprng/search/v1"
	"github.com/csprng/core/internal/providersync"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// embeddingServiceSubject mirrors the provider.activated consumer's
// service-identity subject (server.embeddingServiceSubject): it names the
// caller in P's log, and P only requires a non-empty subject.
const embeddingServiceSubject = "provider-sync-embedding"

// newEmbeddingServiceGRPCClient builds the CLI's gRPC embedding client.
//
// The dial is LAZY (grpc.NewClient, no grpc.WithBlock()), matching
// internal/server/embedding_client.go: construction never fails on an
// unreachable P. An unreachable service must surface as a Generate-time
// error, not as a startup panic. The credentials are the mesh-internal
// insecure ones, as for every other in-repo gRPC client (the gRPC port is
// not exposed outside the mesh).
//
// target is a host:port (CSPRNG_EMBEDDING_SERVICE_ADDR / AI_GRPC_URL) —
// a gRPC target needs no URL scheme. That is the whole point: the legacy
// HTTP client rejected a scheme-less addr with "unsupported protocol
// scheme", which is the live defect this replaces.
func newEmbeddingServiceGRPCClient(target string) (searchv1.EmbeddingServiceClient, *grpc.ClientConn, error) {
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

// cliMintConfig builds the Core mint config from the same env names
// server.newAuthService uses, so the CLI mints a service-identity bearer
// P accepts (TKT-340: P denies bearer-less calls).
//
// The CLI carries no OpenBao Transit client — that wiring belongs to
// server boot (bootMintTransitClient) and needs OpenBao + Valkey state
// this command does not own. A Transit-only deployment is therefore
// refused loudly here instead of minting an invalid HS256 token that P
// would silently deny (and that would strand the embedding leg again).
// No token or secret is ever logged.
func cliMintConfig() (authz.MintConfig, error) {
	if config.GetEnv("CSPRNG_MINT_TRANSIT", "") == "1" {
		return authz.MintConfig{}, errors.New(
			"CSPRNG_MINT_TRANSIT=1: the sync CLI cannot mint an embedding-service token " +
				"(Transit signing is server-only); set CSPRNG_JWT_SECRET and unset CSPRNG_MINT_TRANSIT for the CLI")
	}
	return authz.MintConfig{
		Issuer:   config.GetEnv("CSPRNG_JWT_ISSUER", authz.DefaultCoreIssuer),
		Audience: config.GetEnv("CSPRNG_JWT_AUDIENCE", authz.DefaultCoreAudience),
		Kid:      config.GetEnv("CSPRNG_JWT_KID", authz.DefaultCoreKid),
		// Canonical dev fallback shared with server.newAuthService and
		// cmd/admin.buildMintBootstrapConfig — a documented placeholder,
		// not a real credential. Production overrides via env.
		Secret: []byte(config.GetEnv("CSPRNG_JWT_SECRET", "csprng-dev-secret-do-not-use-in-prod")),
		TTL:    authz.InterimAccessTTL,
	}, nil
}

// newGRPCEmbeddingGenerator builds the CLI's embedding generator over the
// gRPC seam. The returned close func must be called at shutdown.
//
// The token mint is probed once at startup: a config that cannot mint a
// token fails loudly with a clear message rather than degrading into a
// bearer-less call (which P would deny) or a silent skip. The probe
// result is discarded, never logged.
func newGRPCEmbeddingGenerator(ctx context.Context, addr string) (EmbeddingGenerator, func(), error) {
	client, conn, err := newEmbeddingServiceGRPCClient(addr)
	if err != nil {
		return nil, nil, err
	}
	closeConn := func() { _ = conn.Close() }

	mintCfg, err := cliMintConfig()
	if err != nil {
		closeConn()
		return nil, nil, err
	}
	tokenFn := func(ctx context.Context) (string, error) {
		return authz.MintCoreJWT(embeddingServiceSubject, "", []string{string(authz.RoleB1PlatformAdmin)}, mintCfg)
	}
	if _, err := tokenFn(ctx); err != nil {
		closeConn()
		return nil, nil, fmt.Errorf("embedding service token: %w", err)
	}

	return &providersync.GRPCEmbeddingGenerator{
		Client:        client,
		Timeout:       defaultEmbeddingTimeout,
		TokenProvider: tokenFn,
	}, closeConn, nil
}
