<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277f — host routing / edge wiring

- **Type:** feature
- **Priority:** P3
- **Tags:** devops
- **Status:** open
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** project-manager (author/cutter); devops-deploy (implementer, pending); devops-qa (QA, pending); devops-qa (doc-integrity, pending); devops-deploy (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** [TKT-277a](TKT-277a-ops-edge-foundation.md) (ops edge foundation); [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (C# reimplementation); [TKT-277e](TKT-277e-admin-nextjs-ui.md) (admin UI)
- **Wave:** 3
- **Blocks:** TKT-277g (end-to-end verification), TKT-277c (the trim)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D3/D6(b) is the authority — host-based routing `admin.host → ops` with no service coupling)

## Goal

Host-based routing (`admin.host → ops`, tenant-founder host → ops) is wired with no service coupling behind it; TLS termination is at the admin path; both origins serve the one `apps/admin` deployment (D3/D6(b)). The wiring proceeds against the recommendation values behind a config switch — production cutover waits for the host-name pin + security review.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277f — the wave-3 edge wiring.

Per amendment D3, the admin HTTP edge is `apps/ops`, host-routed `admin.host → ops`. Per D6(b), the admin path replicates TLS termination, operator auth, and allowlisting. Per D8, the admin surface has two origins (operator + tenant-founder) served from one `apps/admin` deployment.

What exists at cut (verified): `infrastructure/kustomize/base/ops.yaml` exists (the ops kustomize manifest). The `ops.yaml` / ops-config listener drift noted in the parent's Risks (manifest declares container port `:8080` and a ConfigMap that does not exist, vs the declared `:8082`/`:50054` listeners) is owned by this slice — the routing work may surface it.

The host-name / port / path-prefix values are recommendation notes, NOT pinned. The wiring may proceed against the recommendation values behind a config switch, but production cutover waits for the pin.

## Scope

- In scope:
  - Host-based routing: `admin.host → ops` and the tenant-founder host → ops, with no service coupling behind it (D3).
  - TLS termination at the admin path (D6(b)).
  - Both origins serving the one `apps/admin` deployment (D8).
  - The config switch separating recommendation values from pinned values.
  - Surfacing the `ops.yaml` / ops-config listener drift if the routing work hits it (owned by this slice per the parent's Risks).
- Out of scope / non-goals:
  - The host-name pin + security review + user sign-off — the recommendation notes are NOT pinned; this slice proceeds against them behind a config switch.
  - The ops edge foundation (owned by [TKT-277a](TKT-277a-ops-edge-foundation.md)).
  - The C# reimplementation (owned by [TKT-277d](TKT-277d-journey-rest-reimplementation.md)).
  - The admin UI (owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)).
  - Any change to the ops runtime's health/metrics/Signal-proxy baseline (owned by TKT-061).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `infrastructure/kustomize/base/ops.yaml` | the ops kustomize manifest — the routing target | this slice owns the routing wiring |
| `apps/ops` runtime (TKT-061) | the routing target — no runtime change | TKT-061 owns the runtime |
| `apps/admin` Next.js deployment (277e) | served from both origins | TKT-277e owns the UI |
| ADR-027 amendment D3 host-based routing | consumes the `admin.host → ops` routing pattern | ADR-027 owns the amendment text |
| ADR-027 amendment D6(b) bounded replication | consumes the TLS/auth/allowlisting replication requirement | ADR-027 owns the amendment text |

## Implementation details

- **The config switch is the boundary between recommendation and pin.** The recommendation values (hosts, ports, path prefix) are wired behind a config switch. Production cutover flips the switch; the pin + security review settles the values. No AC may present a recommendation note as a pinned value.
- **The routing is host-based, not path-based.** `admin.host → ops` and the tenant-founder host → ops. No service coupling behind the routing — the router forwards to ops, ops serves the admin edge, and the `apps/admin` deployment is served from both origins.
- **TLS termination is at the admin path.** The admin path terminates TLS; the ops runtime does not (mesh-internal, mTLS delegated to the service mesh per D6(d)).
- **The `ops.yaml` listener drift.** The parent's Risks note that the manifest declares container port `:8080` and a ConfigMap that does not exist, vs the declared `:8082`/`:50054` listeners. If the routing work hits this drift, this slice surfaces and fixes it.

## Plan

1. devops-deploy: inspect the current `infrastructure/kustomize/base/ops.yaml` and identify the routing target.
2. devops-deploy: wire host-based routing (`admin.host → ops`, tenant-founder host → ops) behind the config switch.
3. devops-deploy: wire TLS termination at the admin path.
4. devops-deploy: wire both origins to serve the one `apps/admin` deployment.
5. devops-deploy: surface and fix the `ops.yaml` listener drift if the routing work hits it.
6. QA gate (owner: devops-qa): verify the routing configuration — `kubectl apply --dry-run=client` or equivalent → exit 0; record results in `## Audit`.
7. Lead close-out (owner: devops-deploy): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277f, wave 3, deps 277a + 277d + 277e | The routing wires the ops edge (277a), the C# reimplementation (277d), and the admin UI (277e) to the host-based routing. All three must exist before the routing is meaningful. Wave 3 because it is gated on wave-2 completion. | Wave 2 (rejected: the routing targets 277a/277d/277e — they must exist first); wave 1 (rejected: no targets to wire) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The wiring proceeds against recommendation values behind a config switch — the work is dispatchable even though the values are not pinned. | `draft` (rejected: the open bar is met — the wiring is dispatchable behind the config switch) |
| 2026-10-19 | The config switch is the boundary between recommendation and pin | The amendment's recommendation notes carry an explicit flag: "a formal pin + security review + user sign-off is required before these values are in force." The config switch lets the wiring proceed without pinning the values. Production cutover flips the switch after the pin. | Pinning the values in the wiring (rejected: preempts the security review + user sign-off the amendment requires); ignoring the values and inventing new ones (rejected: the recommendation notes give the implementing lane something to build against) |
| 2026-10-19 | 3 ACs — routing config exists, TLS termination wired, both origins serve the admin deployment | The routing has three concrete outcomes: the host-based routing config exists (AC1), TLS termination is at the admin path (AC2), both origins serve the one `apps/admin` deployment (AC3). The `ops.yaml` listener drift is surfaced in Plan step 5 but is not an AC — it is a conditional fix, not a guaranteed outcome. | A single "routing wired" AC (rejected: vacuous — a partial config would pass it); an AC for the listener drift (rejected: the drift may not exist by the time this slice lands — a conditional fix is not a guaranteed AC) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (routing config does not exist). Observed results in ## Verification. -->

- [ ] AC1 — Host-based routing is wired: `admin.host → ops` and the tenant-founder host → ops. Pass bar: `grep -r "admin.host\|admin\.csprng\.io\|tenant\.csprng\.io" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | wc -l` → prints ≥ 1; exit 0. (At least one routing config references the admin host(s).)
- [ ] AC2 — TLS termination is wired at the admin path. Pass bar: `grep -r "tls\|TLS\|terminat" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | grep -v "bin/" | wc -l` → prints ≥ 1; exit 0. (At least one TLS termination config exists in the infrastructure manifests.)
- [ ] AC3 — Both origins serve the one `apps/admin` deployment. Pass bar: `grep -r "apps/admin\|csprng-admin\|csprng.admin" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | wc -l` → prints ≥ 1; exit 0. (At least one manifest references the admin deployment as a routing target.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — the routing config does not exist yet):

```
grep -r "admin.host\|admin\.csprng\.io\|tenant\.csprng\.io" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 1) [AC1]

grep -r "tls\|TLS\|terminat" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | grep -v "bin/" | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 1) [AC2]

grep -r "apps/admin\|csprng-admin\|csprng.admin" infrastructure/ --include="*.yaml" --include="*.yml" | grep -v node_modules | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 1) [AC3]
```

Note: `grep -r` exits 1 when no matches are found, but the pipe to `wc -l` makes the pipeline exit 0. The `wc -l` count is the load-bearing assertion — the AC text states the threshold (≥ 1).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The host-name / port / path-prefix values are recommendation notes, not pins.** The wiring proceeds behind a config switch; production cutover waits for the pin + security review + user sign-off. No AC may present a recommendation note as a pinned value.
- **The `ops.yaml` listener drift.** The parent's Risks note that the manifest declares container port `:8080` and a ConfigMap that does not exist, vs the declared `:8082`/`:50054` listeners. If the routing work hits this drift, this slice surfaces and fixes it. If the drift is fixed by another lane first, this slice records the handoff.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The devops-deploy stages only `infrastructure/` paths by explicit pathspec.

## Files touched (TKT-277f)

- `docs/tickets/TKT-277f-host-routing-edge-wiring.md` — new ticket (this file); landing SHA appended at close.
