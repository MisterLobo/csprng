# Shared protobuf contracts

Single source of truth for service schemas consumed by every app service
**except the frontend** (`apps/web`, `apps/web-e2e` consume the gateway
REST/OpenAPI surface only — never protos; see frontend exclusion below).

## Ownership

- Owner: **backend-lead** (contracts + version policy).
- Authority: `buf.yaml` (v2) + `buf.lock` committed here; `buf build` /
  `buf lint` clean; breaking gate `buf breaking --against main` in CI on
  self-hosted runners (house posture: `docs/architecture/tech-stacks.md`
  §Contracts).

## Layout (directory mirrors package — Buf convention)

```text
proto/
  buf.yaml                      # module root, lint + breaking rules
  buf.lock                      # zero remote deps today (hand-written minimal)
  csprng/signal/v1/signal.proto # package csprng.signal.v1 (moved verbatim, TKT-058)
  grpc/health/v1/health.proto   # package grpc.health.v1 (vendored gRPC standard, pinned)
```

## Versioning / major rule

- Package-suffixed majors: `csprng.signal.v1` → `.v2` in a **new directory**;
  the old dir stays until an announced removal date.
- Additive-only within a major: never reuse or change field numbers/types.
- `health.proto` is a pinned vendored copy of the gRPC health standard —
  never evolved locally; track upstream verbatim.
- Breaking rule = Buf default (`FILE`) ruleset in CI; any breaking change
  requires a new major package + deprecation note.

## Per-runtime codegen map (stubs are per-runtime-local, gitignored)

| Runtime       | Toolchain (native plugin)                            | Config / entrypoint                                    | Local output (gitignored)     |
| ------------- | ---------------------------------------------------- | ------------------------------------------------------ | ----------------------------- |
| signal (Rust) | `tonic-prost-build` in `build.rs`                    | `apps/signal/build.rs`                                 | Cargo `OUT_DIR` + `target/`   |
| core (Go)     | `protoc-gen-go` + `protoc-gen-go-grpc`               | `apps/core/buf.gen.yaml` (`make proto`)                | `apps/core/internal/grpc/pb/` |
| gateway (TS)  | `ts-proto` static codegen (`outputServices=grpc-js`) | `apps/gateway/buf.gen.yaml` (`npm run proto:generate`) | `apps/gateway/src/proto/`     |
| ai (Python)   | `grpcio-tools`                                       | `apps/ai/buf.gen.yaml` (or `grpc_tools.protoc` cmd)    | `apps/ai/src/gen/`            |
| ops (C#)      | `Grpc.Tools`                                         | `apps/ops/CsPrng.Ops.csproj` (`<Protobuf>` items)      | `obj/` (never checked in)     |

- Generated stubs are **never committed, never shared back** into `proto/`.
- `descriptor.bin` is a per-build artifact (signal `OUT_DIR`), not a source.
- New services = sibling versioned dirs; no renames of existing paths.

## Frontend exclusion

`apps/web` + `apps/web-e2e` must never gain a `.proto` import, a `buf.*`
reference, or a proto codegen target/dependency. Web consumes gateway
REST/OpenAPI only (protocol translation happens at the gateway). Interim
enforcement: CI `rg` guard on `\.proto|buf\.|csprng\.signal` under `apps/web*`;
structural: no codegen target or proto-loader dep in web.
