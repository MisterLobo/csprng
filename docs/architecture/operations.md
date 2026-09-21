# Operations

Purpose: state where each runtime runs in a self-hosted topology, what the local prod
mirror contains, and how polyglot services stay consistent on contracts, observability,
errors, supply chain, and CI. This doc is the deployment view only.

Crypto-component homes (Vault Transit, SOPS/age, LUKS/ZFS plus Postgres TDE,
libsodium-style boxes, MediaSoup SFU with coturn, Keycloak, NATS with mTLS) are authoritative
in [crypto-layers §5](./crypto-layers.md#5-self-hosted-oss-mapping) and are linked, not
restated, here. Crypto layers L1–L4 are authoritative in
[crypto-layers §1](./crypto-layers.md#1-layer-table).

## Audience

- **backend-lead**: owns service placement, contract versions, and mirror parity.
- **backend-dev**: builds services against Buf/OpenAPI contracts and the error envelope.
- **frontend-dev** (`@csprng/web`): runs the local mirror and emits qualified OTel baggage.
- **research-qa**: checks topology and supply-chain claims against cited sources.

## 1. Runtime deployment view

Runtime letters are verbatim from `read.txt:3-7`:

```text
CS = C Sharp: Platform Ops
P = Python: Own AI authority, inference, intelligence, assistance
R = Rust: RT Control Plane
N = NestJS: API Gateway
G = Go: Owns data, authority, business logic, payments
```

| Runtime | Deploys as               | Depends on                                    |
| ------- | ------------------------ | --------------------------------------------- |
| CS      | ops tooling and runbooks | Keycloak roles, OTel collector                |
| P       | inference worker pool    | consented artifacts only, OTel collector      |
| R       | realtime control plane   | mediasoup-rust (SFU) + coturn, NATS with mTLS |
| N       | API gateway service      | Keycloak, G services, NATS with mTLS          |
| G       | data and domain services | Postgres TDE volumes, Vault Transit, Keycloak |

Gateway placement is undecided: `N = NestJS: API Gateway` is the `read.txt` letter, and
whether an edge gateway terminates traffic in front of the NestJS gateway or the NestJS
gateway alone serves that role stays an open input. **Deferred to ADR-001:** gateway
placement (edge vs NestJS) and inter-service auth token shape.

## 2. Self-hosted topology

```text
clients -> gateway tier -> G domain services -> Postgres (TDE volumes)
clients -> R signaling -> MediaSoup SFU + coturn (media never stored server-side)
services <-> NATS with mTLS (service traffic only, no session keys)
services -> Vault Transit (wrap/unwrap by kid, dual-control ceremonies)
services -> Keycloak (identity) -> OTel collector (kid plus scope labels only)
secrets via SOPS/age (L3); volumes via LUKS/ZFS (L4)
```

Media and session keys stay on endpoints per L1; backends see opaque envelopes plus
blind indexes only, under tenant/org keys per L2.

## 3. Local prod mirror profile

One compose/k3s shape mirrors prod behavior locally: gateway plus Go services plus Rust
signaling plus coturn plus Postgres plus Vault dev plus Keycloak plus a seed tenant.
The seed tenant exercises booking plus a live session plus opt-in doc hold, with
tenant/session OTel baggage carrying opaque IDs and `kid` only.

```bash
npx nx run @csprng/web:build
npx nx run @csprng/web:dev
npx nx run @csprng/web:start
npx nx run @csprng/web:serve-static
npx nx run @csprng/web:lint
npx nx run @csprng/web:test
npx nx run @csprng/web-e2e:e2e
npx nx run @csprng/web-e2e:lint
npx nx run @csprng/web-e2e:typecheck
```

Repo reality: single `/` page plus `GET /api/hello` scaffold, no `project.json`
(inferred targets via `nx.json`), so the mirror profile above is the target shape, not
a claim about running services today.

## 4. Polyglot consistency

Contracts are single-sourced: Buf/protobuf for service schemas plus OpenAPI for the
gateway surface, with breaking-change CI gating merges on schema diff. OTel baggage is
qualified kid-only: spans carry kid plus scope labels ONLY — never key bytes, wrapped
DEKs, blind-index keys/values, plaintext PII, or human-readable slugs. Errors share one
locale-free envelope with stable machine codes:

```json
{ "code": "booking.slot_taken", "message": "Slot taken.", "traceId": "t_9f3k", "tenantId": "t_9f3k" }
```

`code` values are locale-free and versioned with the contract; `message` is human text
only and never parsed by clients.

## 5. Supply-chain watch

Each ecosystem ships SBOMs in CycloneDX format, signed with Sigstore, with pinned
lockfiles renewed by Renovate and per-ecosystem mirrors for restore without upstream.
Scanning is per ecosystem: osv-scanner plus `npm audit` for Node, `cargo audit` for
Rust, with equivalent feeds for Go and Python. **Deferred to ADR-001:** SBOM attach
point and signature-verification gate for consented artifact pulls.

## 6. Local-only CI posture

CI is local-only by explicit posture: self-hosted runners execute lint, typecheck,
contract-diff, SBOM, and scan steps; no remote cache, no hosted builders, and no
off-prem artifact stores. The mirror profile in §3 is the CI substrate, so a green run
means the self-hosted shape passed, not a vendor-hosted one.

## 7. Open inputs

- **Deferred to ADR-001:** gateway placement and edge-vs-NestJS traffic split.
- **Deferred to ADR-001:** per-vertical retention enforcement in the mirror seed data.
