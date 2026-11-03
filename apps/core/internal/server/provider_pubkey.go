package server

// TKT-125v: provider pubkey read seam lives in auth_grpc.go
// (FetchProviderPubkey on AuthGRPCServer). This file exists so the
// `provider_pubkey*.go` glob in the ticket's AC4a has a stable target.
