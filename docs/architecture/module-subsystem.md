# Module Subsystem — Cross-Runtime Capabilities

> **Ownership**: architect — owns interface contracts; each runtime team owns their implementation.
> **Crossrefs**: `tech-stacks.md` (per-runtime stacks), `crypto-layers.md` (L1-L4 key hierarchy), `rbac-rls.md` (tenant scoping), `temporal-workflows.md` (saga patterns).
> **Status**: design-only; implementation deferred to per-capability tickets.

---

## 1. Overview

Five runtimes share concerns that must be implemented once and behave consistently everywhere. This doc defines the **capability interface** for each shared concern, its **distribution mechanism**, and the **implementation constraints** per runtime.

### Distribution mechanisms

| Mechanism   | When to use                                                            |
| ----------- | ---------------------------------------------------------------------- |
| **Library** | Pure computation, stateless, versioned via package manager             |
| **Sidecar** | Stateful (secrets, key management), requires local agent, adds latency |
| **Hybrid**  | Library for read path, sidecar for write path (e.g., crypto envelope)  |

### Runtimes and their language constraints

| Runtime | Language            | Constraints                         |
| ------- | ------------------- | ----------------------------------- |
| gateway | TypeScript (NestJS) | Node.js 22 LTS, pure JS/TS libs     |
| core    | Go                  | stdlib + Fiber, static binary       |
| signal  | Rust                | stable, no nightly, async via Tokio |
| ai      | Python              | 3.12, uv-pinned                     |
| ops     | C# / .NET 10        | SDK-style project                   |

---

## 2. Capability Inventory

### 2.1 Tenant Context

**What**: Propagates `tenant_id` through every operation — from API entry through all service calls.

**Interface contract**:

```text
type TenantContext struct {
    TenantID  string
    OrgID     string
    UserID    string
    SessionID string
}

func WithTenant(ctx context.Context, tc TenantContext) context.Context
func GetTenant(ctx context.Context) (TenantContext, bool)
```

**Distribution**: Library — every runtime imports a tenant-context library.

**Implementation per runtime**:

- **gateway**: NestJS `RequestContext` + DI-scoped provider
- **core**: `context.Context` with `WithValue`; `TenantContext` struct in shared Go lib
- **signal**: `TenantContext` struct on `Arc<RwLock<>>` request-scoped
- **ai**: thread-local or `contextvars.ContextVar` in Python
- **ops**: .NET `AsyncLocal<string>` for TenantID flow

**Key invariant**: `tenant_id` is **never** in request paths, query params, or localStorage. It flows via:

1. JWT/OPAQUE assertion (from G's authority)
2. Internal context propagation (never serialized across service boundary)
3. Database RLS (`current_setting('app.current_tenant')`) for queries

**Cross-runtime note**: When gateway calls core, it passes `tenant_id` in a gRPC/NATS header — core extracts it into TenantContext. Signal/ai receive it the same way. No runtime trusts a tenant_id it didn't derive from its own auth validation.

---

### 2.2 Observability

**What**: Structured logging, metrics (OTel), and distributed tracing across all runtimes.

**Interface contract**:

```text
Logger:
  Debug(msg, fields)
  Info(msg, fields)
  Warn(msg, fields)
  Error(msg, fields)
  With(fields) Logger

Meter:
  Counter(name, unit).Add(delta, attributes)
  Histogram(name, unit, boundaries).Record(value, attributes)
  Gauge(name, unit).Set(value, attributes)

Tracer:
  StartSpan(name, options) Span
  Span: End(), SetAttributes(), RecordError(), AddEvent()
```

**Fields that always appear**: `tenant_id` (or `kid` if tenant_id is sensitive), `service`, `span_id`, `trace_id`, `runtime`

**Fields that never appear**: raw key bytes, unwrapped DEKs, plaintext PII, blind-index values

**Distribution**: Library (OTel SDK) + OTel Collector (sidecar for export)

**Implementation per runtime**:

- **gateway**: NestJS + OTel JS SDK; `otlp-http` exporter → OTel Collector sidecar
- **core**: Go `log/slog` (stdlib, Option A) or `zap` (Option B); OTel Go SDK; same collector path
- **signal**: Rust `tracing` crate + OTel Rust SDK; same collector path
- **ai**: Python `logging` + OTel Python SDK; same collector path
- **ops**: Serilog + OTel .NET SDK; same collector path

**OTel Collector**: One per deployment (per tenant in multi-tenant). All runtimes export to `localhost:4317` (gRPC) or `localhost:4318` (HTTP). Collector batches and forwards to Prometheus + Loki + Jaeger/Tempo.

---

### 2.3 Configuration

**What**: Loads and watches configuration from environment, config files, and secrets.

**Interface contract**:

```text
ConfigLoader:
  Load(path string) (Config, error)
  Watch(callback func(Config)) CancelFunc
  Get(key string) string  // dot-notation: "database.primary.url"
```

**Schema**: Per-runtime. Go uses `Viper` or `standard JSON decoding`; TS uses ` convict` or `@nestjs/config`; Python uses `pydantic-settings` or raw TOML; Rust uses `serde` + `config-rs`; .NET uses `Microsoft.Extensions.Configuration`.

**Distribution**: Library — each runtime implements its own config loading using its idiomatic tools, following the **same loading order**:

```text
1. Environment variables (prefixed by runtime: CSP_ for all, then CSP_GATEWAY_, CSP_CORE_, etc.)
2. Config file (runtime-specific location)
3. Secrets store (OpenBao agent for sensitive values)
4. Defaults (compiled-in)
```

**Cross-runtime concern**: All runtimes share the same secret path convention (`secret/csprng/{runtime}/{key}`) and talk to the local OpenBao agent.

---

### 2.4 Crypto Operations

**What**: Low-level cryptographic primitives used across all runtimes.

**Interface contract**:

```text
Crypto:
  HMAC_SHA256(key, msg) []byte
  SHA256(data) []byte
  AEADSeal(key, nonce, plaintext, aad) []byte  // AES-GCM
  AEADOpen(key, nonce, ciphertext, aad) ([]byte, error)
  RandomBytes(n int) []byte
  Pad256(b []byte) []byte  // for XChaCha20-Poly1305
```

**Distribution**: Library (runtime-native crypto libraries)

**Implementation per runtime**:

- **gateway**: Node.js `crypto` module (built-in)
- **core**: Go `crypto` stdlib (chacha20poly1305, hmac, sha256)
- **signal**: Rust `ring` or `crypto` crate (BSD-2/Apache-2)
- **ai**: Python `cryptography` library (Apache-2)
- **ops**: .NET `System.Security.Cryptography` (built-in)

**Note on higher-level crypto (L2/L3 key management)**: Handled by OpenBao sidecar, not this module. This module provides only **stateless primitives** used within runtimes.

**License check**: All chosen libs are permissive (MIT/BSD/Apache-2). `ring` is BSD-2-Clause (cleared).

---

### 2.5 Auth Token Validation

**What**: Validates JWT/OPAQUE assertions produced by G's authority. All other runtimes trust G's authority.

**Interface contract**:

```text
TokenValidator:
  Validate(rawAssertion string) (Claims, error)
  Kid() string  // key ID for cache lookups

Claims struct {
  Sub        string   // opaque user ID
  TenantID   string   // tenant_id
  OrgID      string
  Roles      []string
  ExpiresAt  time.Time
  Kid        string   // key ID used for signing
  Issuer     string   // must match allowlist
}
```

**Distribution**: Library — each runtime imports G's validation library (not G itself)

**Implementation per runtime**:

- **gateway**: TypeScript JWT validation (jose or built-in)
- **core**: Go validation (already the authority; validates itself)
- **signal**: Rust JWT validation (jsonwebtoken or jsonschema crates)
- **ai**: Python JWT validation (PyJWT or python-jose)
- **ops**: .NET JWT validation (Microsoft.IdentityModel.Tokens)

**Key management**: Public keys are fetched from G's JWKS endpoint (`/.well-known/jwks.json`) and cached with TTL. Keys are rotated by G and picked up by all runtimes automatically.

**Phase 2 (Keycloak)**: After Keycloak lands, G's authority delegates to Keycloak. JWKS endpoint points to Keycloak. Validation libraries remain the same — only the issuer and keys change.

---

### 2.6 Resilience

**What**: Retry with backoff, circuit breaker, and rate limiting.

**Interface contract**:

```text
DoWithRetry(ctx context.Context, fn func() error, opts RetryOptions) error

CircuitBreaker:
  Execute(func() error) error
  State() (Open | Closed | HalfOpen)

RateLimiter:
  Allow(tenantID string) bool
  Wait(ctx context.Context, tenantID string) error
```

**Distribution**: Library — each runtime uses its idiomatic library

**Implementation per runtime**:

- **gateway**: `async-retry` (npm), custom circuit breaker or `opossum`
- **core**: `sony/gobreaker`, `cenk/backoff`, `golang.org/x/time/rate`
- **signal**: `governor` (rate limiting), custom circuit breaker via `tower` or `Arc<Mutex<>>`
- **ai**: `tenacity` or `backoff` (Python), `httpx` retry
- **ops**: `Polly` (.NET)

**Shared pattern**: All retry policies use **exponential backoff with jitter**. Idempotency keys are required for all retried operations (especially payment flows).

---

### 2.7 Serialization

**What**: Structured data serialization for cross-runtime communication.

**Interface contract**:

```text
Marshal(v any) ([]byte, error)
Unmarshal(data []byte, v any) error
MustMarshal(v any) []byte
MustUnmarshal(data []byte, v any)
```

**Format choices**:
| Format | Pros | Cons | Use for |
|--------|------|------|---------|
| JSON | Human-readable, universal | Larger size | External APIs, debugging |
| Protocol Buffers | Compact, schema-evolved | Requires .proto, not human-readable | Internal gRPC between runtimes |
| MessagePack | Compact, schemaless | Less tooling | NATS payloads |

**Distribution**: Library — each runtime uses its protobuf/msgpack library

**Decision**: Use **JSON for external** (gateway ↔ client) and **Protocol Buffers for internal** (gateway → core, core → signal, core → ai). MessagePack for NATS JetStream message payloads.

---

### 2.8 Audit Logging

**What**: Tenant-scoped, immutable audit records for compliance.

**Interface contract**:

```text
AuditLogger:
  Log(action string, actor Actor, resource Resource, tenantID string, metadata map[string]any)

Actor { UserID, SessionID, IP }
Resource { Type, ID, TenantID }
```

**What gets logged**: every state-changing operation (booking create/cancel, payout initiate, KYC submit, etc.)

**What never gets logged**: key bytes, plaintext PII, session content, token contents

**Distribution**: Library (each runtime emits) + centralized sink (Loki + Elasticsearch for search)

**Schema**: Owned by G. All runtimes emit to the same audit index pattern: `audit-{YYYY}.{tenant_id}`.

**Immutability**: Audit logs are append-only. No update/delete API. Retention per tenant config.

---

### 2.9 OpenBao Sidecar (L2/L3 Key Management)

**What**: Wraps DEKs for L2 tenant storage and manages L3 platform keys. Not a general-purpose secret store.

**Ownership (post-decision reality, TKT-124):** **Core owns the TRK lifecycle** — Core provisions
tenants, mounts the per-slug Transit engine, generates the TRK (`GenerateTRK`), derives
per-purpose KEKs (`EnsurePerPurposeKeys`), and runs rotation/offboard ceremonies
(`apps/core/internal/server/journey_grpc.go`: TRK wired into the tenant provision journey).
Signal is a compute runtime: it requests wrap/unwrap from Core via gRPC and never mounts Transit
or manages keys directly. The "sidecar" below is the local OpenBao agent IPC path each runtime
uses to reach Core-managed keys — not a per-runtime key authority.

**Interface contract** (IPC via Unix socket or localhost HTTP; scoped calls thread org/purpose/kid):

```text
VaultAgent:
  WrapDEK(plaintextDEK []byte, tenantID string) (wrappedDEK []byte, err error)   // tenant-only, unscoped
  UnwrapDEK(wrappedDEK []byte, tenantID string) (plaintextDEK []byte, err error) // tenant-only, unscoped
  WrapDEKForPurpose(slug string, kid Kid, plaintextDEK []byte) (wrappedDEK []byte, err error)
  UnwrapDEKForPurpose(slug string, kid Kid, ciphertextDEK []byte) (plaintextDEK []byte, err error)
  GetSecret(path string) (map[string]string, error)

Kid:
  TenantID string   // opaque tid (≤64 chars), never a slug
  OrgID    string   // opaque oid; empty = KEK form
  Purpose  Purpose  // identity | storage | audit | booking
  Version  uint32
```

Scoped envelopes MUST use the `ForPurpose` calls: the full `kid` string
(`tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`) travels as the Transit `context` (AAD), binding the
wrap to one (org, purpose) scope — a mismatched scope fails unwrap. The tenant-only
`WrapDEK`/`UnwrapDEK` adapter passes empty context and is unscoped; it MUST NOT be used for
envelopes. Per-purpose KEKs live at `<slug>-<purpose>` under the TRK (`<slug>/keys/<slug>`);
`kid` carries `tid`, routing carries `slug` (see `key-hierarchy-lifecycle.md` §2.2 slug-vs-`tid`).

**Distribution**: Sidecar — one OpenBao agent per pod/deployment. Each runtime communicates with its local agent via IPC (not over the network). Core is the only runtime that mounts/generates; Signal reaches keys via Core gRPC, never directly.

**Per crypto-layers.md**: OpenBao handles L2 (TRK → per-purpose KEKs → per-(org, purpose) DEKs) and L3 (platform keys). L1 (session keys) are client-side only and never touch OpenBao.

**Note**: OpenBao (MPL-2.0) chosen over Vault (BSL 1.1, rejected). See `license-policy.md`.

---

## 3. Module Dependency Graph

```
gateway ─┬─> tenant-context-lib (TS)
          ├─> otel-lib (TS)
          ├─> crypto-lib (Node crypto)
          ├─> token-validator-lib (TS)
          ├─> resilience-lib (TS)
          ├─> serializer-lib (TS/protobuf)
          ├─> audit-lib (TS) ──────> OpenBao sidecar
          └─> config-lib (TS)

core ─────┼─> tenant-context-lib (Go)
          ├─> otel-lib (Go)
          ├─> crypto-lib (Go stdlib)
          ├─> token-validator-lib (Go, self)
          ├─> resilience-lib (Go: gobreaker, backoff, rate)
          ├─> serializer-lib (Go/protobuf)
          ├─> audit-lib (Go) ──────> OpenBao sidecar
          └─> config-lib (Go) ─────> OpenBao sidecar

signal ───┼─> tenant-context-lib (Rust)
          ├─> otel-lib (Rust)
          ├─> crypto-lib (Rust: ring)
          ├─> token-validator-lib (Rust)
          ├─> resilience-lib (Rust: governor, tower)
          ├─> serializer-lib (Rust/protobuf)
          ├─> audit-lib (Rust) ─────> OpenBao sidecar
          └─> config-lib (Rust)

ai ───────┼─> tenant-context-lib (Python)
          ├─> otel-lib (Python)
          ├─> crypto-lib (Python: cryptography)
          ├─> token-validator-lib (Python)
          ├─> resilience-lib (Python: tenacity)
          ├─> serializer-lib (Python/protobuf)
          ├─> audit-lib (Python) ─────> OpenBao sidecar
          └─> config-lib (Python) ─────> OpenBao sidecar

ops ──────┼─> otel-lib (.NET)
          ├─> crypto-lib (.NET stdlib)
          ├─> token-validator-lib (.NET)
          ├─> serializer-lib (.NET/JSON)
          └─> config-lib (.NET) ─────> OpenBao sidecar
```

---

## 4. Distribution Summary

| Capability           | gateway | core | signal | ai  | ops | Distribution                  |
| -------------------- | ------- | ---- | ------ | --- | --- | ----------------------------- |
| Tenant Context       | ✅      | ✅   | ✅     | ✅  | —   | Library (per-lang)            |
| Observability (OTel) | ✅      | ✅   | ✅     | ✅  | ✅  | Library + Collector sidecar   |
| Configuration        | ✅      | ✅   | ✅     | ✅  | ✅  | Library + OpenBao for secrets |
| Crypto Primitives    | ✅      | ✅   | ✅     | ✅  | ✅  | Library (runtime-native)      |
| Token Validation     | ✅      | ✅   | ✅     | ✅  | ✅  | Library (per-lang JWT)        |
| Resilience           | ✅      | ✅   | ✅     | ✅  | ✅  | Library (per-lang)            |
| Serialization        | ✅      | ✅   | ✅     | ✅  | ✅  | Library (protobufs + JSON)    |
| Audit Logging        | ✅      | ✅   | ✅     | ✅  | —   | Library → Loki/Elasticsearch  |
| OpenBao (keys)       | ✅      | ✅   | ✅     | ✅  | —   | Sidecar (per pod)             |

---

## 5. Version Skew Strategy

When a capability library is updated:

1. **Patch versions** (e.g., 1.2.3 → 1.2.4): Auto-update across all runtimes. Bug fixes only.
2. **Minor versions** (e.g., 1.2.3 → 1.3.0): Coordinated update within same sprint. Additive changes only.
3. **Major versions** (e.g., 1.2.3 → 2.0.0): Requires ADR. Breaking changes.

**Rule**: All runtimes must support **N-1 minor version** of each shared library simultaneously during transitions.

**Tooling**: Renovate configured per workspace:

- Go: `go.mod` + `go.work` Renovate config
- Rust: `Cargo.lock` Renovate
- Python: `uv.lock` Renovate
- TypeScript: `package-lock.json` Renovate
- .NET: `dotnet-tools.json` + NuGet lock file

---

## 6. Open Items

| #   | Item                                     | Owner        | Blocking | Notes                                 |
| --- | ---------------------------------------- | ------------ | -------- | ------------------------------------- |
| 1   | Shared proto schema repo                 | architect    | Yes      | All runtimes need same `.proto` files |
| 2   | OpenBao agent deployment pattern         | devops       | No       | Sidecar vs init container             |
| 3   | Token validator library (TS/Rust/Python) | backend-lead | No       | G provides validation lib or spec     |
| 4   | Tenant context library per runtime       | each runtime | No       | Can be simple struct first            |
| 5   | OTel collector deployment config         | devops       | No       | Per-tenant collector or shared        |

---

## 7. Summary

1. **11 capabilities** identified across 5 runtimes
2. **Library** is the dominant distribution mechanism (8/11)
3. **Sidecar** only for OpenBao key management (L2/L3)
4. **Hybrid** for audit (library emits, sidecar collects)
5. **Protobufs** for internal cross-runtime, **JSON** for external
6. **Version skew** handled via coordinated Renovate updates with N-1 minor tolerance
7. Each runtime **owns** its library implementation; the **interface contract** is shared

---

_Last updated: 2026-09-21_
