# Ticket: End-to-end integration + live proof (search pipeline)

- **Type:** feature
- **Tags:** backend, frontend, security, docs, e2e
- **Status:** draft
- **Responsible agent:** all (architect, backend-lead, frontend-lead, backend-dev, backend-testing, backend-qa)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **Depends on:** TKT-106a, TKT-106b, TKT-106c, TKT-106d, TKT-106e

## Goal

Full pipeline integration test and live user-run proof. Register a consumer → search NL → ranked results → book provider. Verify the complete flow from client-side intent parsing through server-side ranking, with tenant scoping verified at every stage.

## Scope

- In scope:
  - Full pipeline NL → ranked results → booking flow works end-to-end
  - Tenant scoping verified at every stage (no cross-tenant bleed)
  - Zero free-form text reaches the server (verified by packet inspection or logging)
  - Register → search → rank → book flow complete
  - Live user-run proof recorded
  - All ACs from TKT-106a through TKT-106e checked
  - `go test`, `npx jest`, `npx playwright`, `go vet`, prettier all green
- Out of scope / non-goals:
  - New features (this is integration + proof, not implementation)
  - Vendor/model pins (deferred to ADR)
  - Voice/STT input surface (TKT-011 deferred; tokenizer string-input keeps it pluggable)
  - Ranking-side privacy mechanisms (deferred to dedicated privacy ADR)

## Pipeline flow

```
CLIENT (@csprng/web):
  raw NL → PII/safety filter → intent parser → taxonomy tokens → embedder → int8_vector
  → ship {envelope, int8_vector, model_version}

SERVER (N → P → G → N — enrichment as in-process Go module inside G per ADR-018a, R out of v1 request path):
  ANN retrieval → availability filter → graph enrichment (Go module) → rubric ranking → audit → encrypt → client
```

## Acceptance criteria

- [ ] Full pipeline NL → ranked results → booking works end-to-end
- [ ] Tenant scoping verified at every stage (no cross-tenant bleed — verified via tests + packet inspection)
- [ ] Zero free-form text reaches the server (verified by packet inspection or logging — grep confirms)
- [ ] Register → search → rank → book flow complete
- [ ] Live user-run proof recorded (consumer types NL → sees ranked providers → books)
- [ ] All ACs from TKT-106a through TKT-106e checked
- [ ] `go test` + `npx jest` + `npx playwright` green
- [ ] `go vet` + `cargo clippy` clean
- [ ] Prettier clean on all touched `.md` files
- [ ] Ticket status updated to `done`; index updated

## Verification

- End-to-end test suite: `npx playwright` — register → search NL → verify ranked results → book provider → verify booking
- Tenant bleed test: second tenant searches same query → sees different results → verified via test
- Packet inspection: server-side packet capture confirms zero free-form text input
- `grep` for raw text server-side — zero occurrences
- `go test ./...` + `go vet ./...` — green
- `cargo test` + `cargo clippy` — green
- `npx jest` + `npx playwright` — green
- Prettier clean

## Risks / open questions

- **Dependencies on TKT-106a-g** — this ticket cannot start until all sub-tickets pass their gates
- **Live user-run proof** requires the full pipeline to be deployed and functional; staging environment needed
- **Workspace is dirty with other slices' work; stage only owned files**
- **Pre-existing failures** in the umbrella suite (server×6, models×1, journey panic×1) — recorded, not waived; this ticket's gates are scoped to the search pipeline packages only
