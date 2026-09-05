# Platform overview

CSPRNG is a white-labeled, multi-tenant, privacy-first B2B2C platform for live 1-1 sessions. This doc sets system context, runtime roles, end-to-end journeys, tenancy posture, and constraints, then maps each concern to its owning doc. It links instead of restating detail owned elsewhere.

## Audience

- **backend**: runtime roles, journey boundaries, and where data rules live.
- **frontend**: journey UX scope, endpoint E2EE duties, and scaffold reality.
- **architect**: context boundaries and cross-doc consistency.
- **research**: which constructions stay open for ADR-001.

## 1. System context

Actors (source `read.txt:9-11`):

```text
B1 = Platform owner/vendor
B2 = Service Providers eg Tutors, Recruiters, Professional Coaches, Regulated Counselling
C = Service Consumers eg Learners, Contractors, Clients
```

B1 operates the white-labeled platform. B2 offers services across verticals such as tutoring, recruiting, professional coaching, and regulated counselling. C books and attends live 1-1 sessions with B2 providers.

Each B1 tenant presents its own brand on shared privacy-first substrate. Per-vertical duties differ; per-vertical policy lives outside this doc.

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

## 6. Doc map

| Doc                                    | Owns                                                     | Read when                           |
| -------------------------------------- | -------------------------------------------------------- | ----------------------------------- |
| [overview.md](./overview.md)           | context, runtimes, journeys, constraints, map            | you need the big picture first      |
| [tenancy-data.md](./tenancy-data.md)   | tenancy key, org vs independent, classification, indexes | you model or store tenant data      |
| [security.md](./security.md)           | boundaries, guarantees, threats, disclosure, carve-outs  | you assess risk or consent flows    |
| [operations.md](./operations.md)       | topology, OSS, mirrors, contracts, supply chain          | you build, run, or mirror the stack |
| [crypto-layers.md](./crypto-layers.md) | L1–L4 mechanisms, §§1-3                                  | you implement envelopes or keys     |
| [diagram](./overview-diagram.mmd)      | system diagram: actors, runtimes, planes, crypto homes   | you need the visual topology first  |
| [stacks](./tech-stacks.md)             | recommended stacks: runtimes + shared infra              | you pick a runtime or infra stack   |
