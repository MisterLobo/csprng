# Platform overview

CSPRNG is a white-labeled, multi-tenant, privacy-first B2B2C platform for live 1-1 sessions. This doc sets system context, runtime roles, end-to-end journeys, tenancy posture, and constraints, then maps each concern to its owning doc. It links instead of restating detail owned elsewhere.

## Audience

- **backend**: runtime roles, journey boundaries, and where data rules live.
- **frontend**: journey UX scope, endpoint E2EE duties, and scaffold reality.
- **architect**: context boundaries and cross-doc consistency.
- **research**: which constructions stay open for ADR-001.

## 1. System context

Actors (role taxonomy per ADR-025 §1; supersedes `read.txt:9-11` actor lines):

```text
B1 = Platform owner/vendor (staff operate cross-tenant; shared identity)
B2 = Tenant (customer business owning the marketplace instance)
C = Providers + Consumers, both per-tenant isolated identity
```

B1 operates the white-labeled platform. Each B2 tenant owns a marketplace instance; C-side providers offer services across verticals such as tutoring, recruiting, professional coaching, and regulated counselling. C-side consumers book and attend live 1-1 sessions with those providers.

Each B2 tenant presents its own brand on shared privacy-first substrate. Per-vertical duties differ; per-vertical policy lives outside this doc.

## 2. Runtime responsibilities

Runtimes (source `read.txt:3-7`):

```text
CS = C Sharp: Platform Ops
P = Python: Own AI authority, inference, intelligence, assistance
R = Rust: RT Control Plane
N = NestJS: API Gateway
G = Go: Owns data, authority, business logic, payments
```

CS runs platform operations. P owns AI authority, inference, intelligence, and assistance. R owns the real-time control plane. N serves as API gateway. G owns data, authority, business logic, and payments.

Crypto runs across four layers; mechanisms live in [crypto-layers.md](./crypto-layers.md) §§1-3: `L1 client-side E2EE` (live media, doc bodies; endpoints hold), `L2 tenant/org keys` (stored PII, booking, envelopes; Vault Transit), `L3 platform keys` (secrets, tokens, infra; SOPS/age), `L4 TDE` (db/fs at rest; compliance only, NOT privacy).

**Deferred to ADR-001:** gateway placement at the edge versus the current NestJS gateway.

## 3. Booking and live-session journeys

Booking is the path from discovery to a confirmed session: a consumer finds a provider, picks a slot, and receives a booking scoped to one tenancy tuple. The live session is the real-time 1-1 meeting over that booking, with media and confidential doc bodies held under `L1 client-side E2EE` by the endpoints.

Scaffold reality today is one page plus one API handler: the `/` page under `apps/web` and `GET /api/hello` in `apps/web/src/app/api/hello/route.ts` inside project `@csprng/web` (targets `build/dev/start/serve-static/lint/test`) with e2e coverage in `@csprng/web-e2e` (targets `e2e/lint/typecheck`) under `apps/web-e2e`. Journeys above are narrative intent, not implemented routes.

Disclosure of session content only by the explicit consent of the authorized client as a per-artifact client-endpoint action; no platform, provider, or operations party holds a standing decryption right; no break-glass.

**Deferred to ADR-001:** AEAD, ratchet, and blind-index constructions for journeys.

## 4. White-label multi-tenancy

Isolation key (authority in [tenancy-data.md](./tenancy-data.md)):

```text
(b1_tenant, org_id, provider_id, consumer_id, session_id)
```

Independent providers use `org_id = provider:{provider_id}`. IDs are opaque random values, never slugs. This doc states the shape only; key forms, envelopes, and scoping rules live in [tenancy-data.md](./tenancy-data.md).

**Deferred to ADR-001:** per-doc key scope and owner-set retention enforcement.

## 5. Constraints

Privacy-first: endpoints hold L1 keys; stored PII is blinded under tenant/org layers; the platform operates on opaque fields plus blind indexes only; server holding of session artifacts is opt-in. Threats and guarantees live in [security.md](./security.md).

Self-hosted OSS with local prod mirrors: topology, per-runtime OSS mapping, contracts, observability, and supply-chain posture live in [operations.md](./operations.md). No hosted dependencies are assumed here.

## 6. System diagram

```mermaid
%%{init: {'theme': 'base', 'themeVariables': { 'primaryColor': '#e6f3ff', 'primaryBorderColor': '#004466', 'primaryTextColor': '#333333', 'lineColor': '#666666', 'secondaryColor': '#f0f8ff', 'tertiaryColor': '#ffffff'}}}%%
flowchart TB
    subgraph SG_CLIENTS["Clients"]
        B1(["B1 = Platform owner/vendor (shared identity)"])
        B2(["B2 = Tenant (customer business)"])
        C(["C = Providers + Consumers (per-tenant isolated)"])
        DISC["Disclosure of session content only by the explicit consent of the authorized client; no platform, provider, or operations party holds a standing decryption right."]
        C ---|E2EE media + doc bodies, L1 (consumer<->provider, both C-side)| C
    end
    subgraph SG_GW["Gateway tier"]
        GW_OPEN{"Gateway placement OPEN: edge vs NestJS (Deferred to ADR-001)"}
        EDGE_CAND["Possible edge gateway (candidate, not decided)"]
        GW_OPEN -.->|undecided option| EDGE_CAND
    end
    subgraph SG_RUN["Runtimes"]
        CS["CS = C Sharp: Platform Ops"]
        P["P = Python: Own AI authority, inference, intelligence, assistance"]
        R["R = Rust: RT Control Plane"]
        N["N = NestJS: API Gateway"]
        G["G = Go: Owns data, authority, business logic, payments"]
    end
    subgraph SG_RTC["RTC media plane"]
        LK["MediaSoup + coturn"]
        L1N["L1 client-side E2EE: live media, confidential doc bodies; endpoints hold"]
        L1N -.-> LK
    end
    subgraph SG_DATA["Data plane"]
        PG[("Postgres (TDE volumes)")]
        VOL[("LUKS/ZFS volumes (L4)")]
        L2N["L2 tenant/org keys: stored PII, booking, envelopes; via OpenBao Transit"]
        L4N["L4 TDE: db files, volumes at rest; compliance only, NOT privacy"]
        TENN["tenancy (b1_tenant, org_id, provider_id, consumer_id, session_id); independent org_id = provider:{provider_id}"]
        PG ---|at-rest cover only, L4| VOL
        L2N -.-> PG
        L4N -.-> VOL
        TENN -.-> PG
    end
    subgraph SG_CTL["Control plane"]
        NATS["NATS with mTLS"]
    end
    subgraph SG_IDC["Identity + Crypto"]
        KC["Keycloak (identity)"]
        VAULT["OpenBao Transit: wrap/unwrap by kid; dual-control ceremonies"]
        SOPS["SOPS/age secrets (L3)"]
        L3N["L3 platform keys: secrets, tokens, infra creds; via SOPS/age"]
        KIDN["kid = tenant/{tid}/org/{oid}/{purpose}/v{n}; IDs opaque random, never slugs"]
        L3N -.-> SOPS
        KIDN -.-> VAULT
    end
    subgraph SG_OBS["Observability"]
        OTEL["OTel collector (kid + scope labels only)"]
    end
    C -->|booking API over TLS (consumers + providers, both C-side)| GW_OPEN
    %% B2 is the tenant scope, not an API caller (per ADR-025 sec 1)
    GW_OPEN -->|routed API over TLS| N
    N -->|envelopes + blind indexes, L2| G
    G -->|envelopes by kid, L2| PG
    C -->|signaling over TLS (consumers + providers, both C-side)| R
    R -->|E2EE media relay, L1, never stored| LK
    G ---|service traffic only, no session keys, mTLS| NATS
    N ---|service traffic only, no session keys, mTLS| NATS
    R ---|service traffic only, no session keys, mTLS| NATS
    G -->|wrap/unwrap by kid, envelopes L2| VAULT
    N -->|identity| KC
    G -->|identity| KC
    KC -->|kid + scope labels only| OTEL
    P -.->|consented artifacts only, envelopes L2| G
    P -->|kid-only spans| OTEL
    CS -->|kid-only spans| OTEL
    CS -->|roles| KC
    SOPS -.->|platform secrets, L3| N
    SOPS -.->|platform secrets, L3| G
```

## 7. Doc map

| Doc                                         | Owns                                                     | Read when                                                          |
| ------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------------ | ------------------------------------- | --- |
| [overview.md](./overview.md)                | context, runtimes, journeys, constraints, map            | you need the big picture first                                     |
| [tenancy-data.md](./tenancy-data.md)        | tenancy key, org vs independent, classification, indexes | you model or store tenant data                                     |
| [security.md](./security.md)                | boundaries, guarantees, threats, disclosure, carve-outs  | you assess risk or consent flows                                   |
|                                             | [webrtc-sfu.md](./webrtc-sfu.md)                         | WebRTC SFU + signaling: mediasoup-rust, coturn, WS plane           | you build the live-session media path |     |
|                                             | [webrtc-group.md](./webrtc-group.md)                     | Group / multi-party: pipe-to-router, ASD, group E2EE, webinar mode | you build conferences / classrooms    |     |
| [crypto-layers.md](./crypto-layers.md)      | L1–L4 mechanisms, §§1-3                                  | you implement envelopes or keys                                    |
| [diagram (inline above)](#6-system-diagram) | system diagram: actors, runtimes, planes, crypto homes   | you need the visual topology first                                 |
|                                             | [roadmap-mvp-v1.md](./roadmap-mvp-v1.md)                 | MVP → v1 scope, critical path, open decisions                      | you plan the next build slice         |     |
