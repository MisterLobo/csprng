<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365c — Deploy-time Stripe provisioner — one-shot, lookup-before-create, verify-after-create, canonical-projection digest (ADR-012d D-3/D-13) + read-only reconciler (D-5)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** backend-dev (implementer); backend-lead (design/review of the deploy carrier and the operator-tool question); database-lead (manifest carrier, if DB-backed) — dispatch pointer moves at dispatch
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) backend-dev (implementation); (pending) database-lead (manifest carrier, if DB-backed); (pending) backend-testing (testing); (pending) security (custody/fail-closed review); (pending) QA (static gate); (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-15
- **Parent:** [TKT-365 — platform Stripe catalogue family](TKT-365-platform-stripe-catalog-family.md) — family framing, DAG, NOT-cut list live there
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012d — platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (**accepted** 2026-11-15, `a609c7a56`) — D2 (artefact set), D3 (provisioner; the central decision), D5 (reconciler), D9 (custody pins), D10 (mask-only audit), Deferred D-13/D-14, Enforcement surfaces (provisioner + reconciler rows). [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) — D5/D6. [ADR-047](../adr/ADR-047-stripe-port-family.md) (accepted) — construction-time Transit, D9, `AccountRef` discipline. [ADR-012](../adr/ADR-012-premium-feature-gating.md) (accepted). [TKT-316g](TKT-316g-first-admin-payment-credentialing.md) — the custody rulings this ticket consumes (2026-11-15 in its decision log).
- **Depends on:** TKT-365b (registry rows + seed; the provisioner reads `public.plans`); [TKT-365d](TKT-365d-boot-readonly-catalog-gate.md) (manifest carrier at deploy time — this ticket builds against the `ManifestStore` seam; the concrete carrier lands with 365d; the two may land in either order but **neither may reach a deploy rehearsal without the other**). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on an accepted decision; the provisioner is the only writer of Stripe artefacts in the catalogue lane and the only lawful path out of the zero-state fail-closed world; no money moves and nothing is broken until a tenant actually pays, hence not P1/P2; the money gate (TKT-316g) waits on it, hence P3, not lower.

## Goal

A **single-process, one-shot, deploy-time provisioner** exists and is the only thing that ever creates or verifies platform SaaS Stripe artefacts: it runs **before any app instance serves the catalogue**, once per deploy (never per replica, never at boot, never on a request path), against the **platform ordinary Stripe account only**, with product-custody pins (`AccountRef=platform-saas`; prod always OpenBao Transit at `secret/data/stripe/platform/api-key`; dev-only env names elsewhere; zero-state fail-closed). It does lookup-before-create by the pinned stable handle, creates/verifies **Pro + Scale Products and their monthly Prices** and ensures the **Enterprise Product row only** (never an Enterprise Price), asserts a versioned **canonical-projection digest** after every create/lookup, persists the verified manifest, and flips `public.plans.price_present` **true only after live verification**. A **read-only reconciler** rides the same ticket: cadence read against the live account, digest recompute, verdict-only writes with a TTL, fail-closed on absence/mismatch/indeterminacy, never auto-repair, existing subscriptions unaffected. Unit tests run against a **fake Stripe client**; no live Stripe call is made anywhere in this ticket.

## Background / context

**Why this exists.** ADR-012d D3 rejects every alternative: lazy first-customer mint (money-gate coupling), boot-time mint (N-replica race), migration-time Stripe calls (unreplayable DDL), raw-JSON digests (provider-shape coupling), presence-as-proof. The user's 2026-11-15 discussion (session log, `2026-11-15T08:53:18+08:00`) recorded the provisioner-first direction as discussion; the ADR turns it into the binding shape, and the user accepted the ADR. **Custody (ADR-012d D9, consuming TKT-316g's rulings verbatim):** dev — env names only (`STRIPE_SECRET_KEY`, `STRIPE_PUBLISHABLE_KEY`, `STRIPE_WH_SECRET`; names, never values; gitignored `apps/core/.env` may carry them; never committed/logged/audited); prod — **always** OpenBao Transit at `secret/data/stripe/platform/api-key` (platform-ordinary only; no tenant material; no platform custody of tenant-MoR material); `AccountRef=platform-saas`; `Run()`-class composition unwraps once at boot (`apps/core/internal/server/platform_stripe_wiring.go` is the standing pattern — this ticket consumes the same pins from `apps/core/internal/config`, never invents new paths); **`CSPRNG_STRIPE_DEV_WIRE=1`** only in dev, inert in prod; prod refuses before any dev flag is consulted; lapsed/absent custody ⇒ fail-closed refusal by class, never a partial port.

**Rollout constraint (pinned, not implied).** Migration green + provisioner red ⇒ the catalogue is **not served**; readiness refuses (365d); the deploy does not drift green because the migration passed. The deploy-time composition (migration → provisioner → serve) is the deploy lane's to wire; this ticket delivers the provisioner binary/step and its seams, never a deploy system.

**`metadata.plan_key`.** Every platform Price carries `metadata.plan_key=<frozen key>` binding it 1:1 to a `public.plans` row (ADR-012d D2/D7). Names/cadence live in Stripe Price metadata where Stripe carries them — never in catalog cells.

## Scope

- In scope:
  - **One-shot provisioner** — single process, pre-serve, sequential (plan-key order), idempotent, lookup-before-create by the pinned stable handle; env-guarded (dev may use the dev venue where construction is authorized; prod refuses before any dev flag, always Transit).
  - **Artefact set exactly (ADR-012d D2):** Pro Product + one monthly Price; Scale Product + one monthly Price; **Enterprise Product row only** — never an Enterprise Price, never from migration, boot, or this lane's generic path; no add-ons; no `$0`; no trials; no annual Pro/Scale Price (2026-11-13 cadence ruling, `TKT-316h:204`).
  - **Verify-after-create (every artefact, after every create and every lookup):** re-read and assert kind · `livemode` · `active` · product binding · interval (and `interval_count`) · currency · `unit_amount` · `metadata.plan_key` equality · the stable handle. Any artefact that does not verify is a **failed provision**, never "best effort".
  - **Canonical-projection digest** — `stripe-catalog-digest-vN`: computed **only** over controlled invariants (object kind, object id, `livemode`, `active`, product ref, recurring interval (+`_count`), currency, `unit_amount`, `metadata.plan_key`, the stable handle if pinned). Versioned; the same computation by provisioner (create/verify), boot gate (over manifest), and reconciler (live) — or they do not agree at all. **Never** raw Stripe JSON; **never** `LastResponse`.
  - **Manifest persistence (D-14)** — the provisioner persists the digest manifest; carrier type (table vs artifact) and version token are **NOT decided here** — explicit not-decided rows below; if DB-backed, database-lead co-owns the schema shape (`UNIQUE(plan_key)` + TTL index per database-lead's advisory; migration-provisioned rows ship sentinel/unverified; never `tenant_template`).
  - **`price_present` flip** — `public.plans.price_present` flips `true` **only** after live verify persisted by the provisioner; in the same transaction-class ordering (verify → manifest persist → flip); never by migration/boot/reconciler/human; a failed provision leaves rows `false` and the plan unsellable.
  - **Read-only reconciler (folded; ADR-012d D5)** — cadence read against the platform ordinary account (lookup by stable handle → re-read → recompute digest → compare vs manifest); writes **only** a verdict carrier row (+ mask-only audit on fail-closed outcomes); **no code path that writes Stripe objects**; mismatch/absence/indeterminacy ⇒ plan not sellable for new confirms; alert/audit row written; existing subscriptions unaffected; repair only by explicit operator act + provisioner rerun.
  - **ManifestReader/Writer seams** — interfaces the boot gate (365d) and this ticket share; the boot gate is 365d's; the seam shape is proposed here at the build and pinned by review.
  - **Test seam (local-named, never auto-run)** — unit tests against a **fake Stripe client**; match the repo's fake/stub patterns (`payments/devfake.go` build-tagged fake; `stripe_port_family_test.go`-class stub transport; `stripe_wiring_test.go` construction fakes) — exact vehicle named at dispatch. **No live Stripe calls anywhere, ever, in this ticket**; the dev-venue attempt ("venue") is explicitly excluded — venue rulings are the user's.
  - **Audit (D10)** — mask-only rows only: tuples `(tenant_id=n/a=platform, plan_key-or-unresolved, verdict, drift-class)` + request/trace identity; never amounts/Price ids/product ids/keys/whsec/card material; **no new audit action class is minted** — a verdict-persisted class, if needed, rides this build's own review plus a named ruling, never a drive-by constant.
  - **Custody config audit** — verify (never modify) `apps/core/internal/config` pins (`PlatformStripeAPIKeyPathPinned`/`PlatformStripeWebhookSecretPathPinned`-class names) and the `platform_stripe_wiring.go` construction pattern; name any drift found, never improvise around it.
- Out of scope / non-goals:
  - **At boot, in the app, per replica, or on any request path** — the provisioner is never any of these; the boot gate is 365d.
  - **Creating, updating, archiving, re-pointing, or deleting any Stripe object outside the pinned artefact set; any Enterprise Price; any add-on; any `$0`/trial artefact.**
  - **The human change path** (365e); the boot gate (365d); registry build (365b).
  - **Any venue attempt** — no testmode/live account is contacted; venue rulings are the user's; this ticket's suite is hermetic.
  - **Deploy-system wiring** (k8s Job vs CI step vs helm hook — not-decided #4, below; owner backend-lead+devops-lead, ruled at dispatch/ruling).
  - **ADR-047 family re-binding decision** — see not-decided #7; **this ticket must not decide it** (see STOP below).
  - **Migration calling Stripe; seed carrying ids; price_present in the seed.**
  - **The `tenant_template` chain; any tenant-MoR material; any `Stripe-Account` header; any non-platform account contact.**

<!-- SCOPE BOUNDARY RULE satisfied: consumed interfaces — ADR-047 construction discipline (owner ADR-047; read-only consumption of its pins), TKT-365b's registry rows (owner TKT-365b), 365d's manifest carrier (owner 365d; built against the seam in parallel), TKT-316g's custody venue (owner TKT-316g's rulings; consumed verbatim, never re-ruled). Produced — the artefacts + manifest + verdicts; **nobody else's lane is widened**. -->

## Implementation details

- **Process shape.** A standalone entry (e.g. `apps/core/cmd/provision-catalog/main.go` — final name at dispatch; the `cmd/` family pattern holds) run by the deploy lane pre-serve; env-guarded: refuses to run unless invoked as the deploy provisioner (an explicit mode flag/env pin — named at dispatch; default-off) AND custody construction succeeds from the ruled pins. **Never importable by the app server; never wired into `Run()`.**
- **Config surface (consumed, never re-ruled):** prod ⇒ Transit at `secret/data/stripe/platform/api-key` via the same unwrap-seam construction pattern as `platform_stripe_wiring.go` (one custody pass; plaintext only inside the construction frame; errors name the class only); dev ⇒ the three dev env names, read once, only alongside the dev opt-in pin where authorized; all-or-nothing — no partial port ever.
- **Artefact expectation structs (pinned at the build):**
  ```text
  ArtefactExpectation{ PlanKey, Kind(Product|Price), Interval, IntervalCount,
                       Currency, UnitAmount int64, MetadataPlanKey, StableHandle, Livemode }
  ```
  and `CanonicalProjection{ StrVersion /* stripe-catalog-digest-vN */, Kind, ObjectID, Livemode, Active,
                            ProductRef, Interval, IntervalCount, Currency, UnitAmount, MetadataPlanKey, StableHandle }`
  with `Digest()` = hash over the **length-prefixed canonical encoding** of exactly those fields (vN token and byte format: **not-decided #1**).
- **Control flow (binding):** read `public.plans` (frozen keys; skip `retired`; Enterprise ⇒ Product-only) → for each key: lookup by stable handle → present? re-read+verify : create-then-verify → mismatch/duplicate/undecidable anywhere ⇒ **STOP, exit non-zero, deploy fails, nothing served** → persist manifest rows → flip `price_present` per key (only keys that verified) → emit mask-only rows. **No best-effort path exists.**
- **Re-run convergence.** On re-run, every artefact must verify byte-stably (digest equality); any drift ⇒ the same fail path; **never** silent repair, re-create to "fix", or archive-and-recreate.
- **Reconciler (same ticket):** `Reconcile(ctx) (Verdict, error)` — read-only client interface (no write methods reachable/constructible); per plan: lookup → re-read → digest → compare vs manifest → write verdict row (`plan_key, verdict, checked_at, expires_at/TTL class`) + mask-only audit on fail-closed outcomes; cadence/TTL values **not-decided #5**; writes nothing else, ever.
- **Verdict carrier.** Table vs artifact — **not-decided #3** (shared row with 365d's manifest carrier decision; if DB-backed: `UNIQUE(plan_key)` + TTL index, migration-provisioned sentinel/unverified, never `tenant_template`; database-lead owns the shape).
- **Audit tuple:** `(tenant_id=n/a=platform, plan_key-or-unresolved, verdict, drift-class)`; emitted at provision, at reconcile, and on every fail-closed refusal; **zero** amounts/ids/keys/whsec; `AccountRef=platform-saas` may appear as the class tag (it is the ruled attribution token, not a secret).
- **Interfaces produced:** `ManifestReader` (365d + confirm lane consume), `ManifestWriter` (provisioner only), `ReconcilerVerdictReader` (365d/365e consume). Shapes committed in `packages`-class Go interfaces at the build; signature drift is a review finding, not a freedom.
- **`metadata.plan_key` equality is asserted, never assumed** — a Price read back whose `metadata.plan_key` differs is a **mismatch ⇒ fail deploy**, however correct its other cells look.

## Explicit not-decided rows carried to dispatch (owners + triggers named; nothing here is decided)

1. **Digest schema version token literal** (`stripe-catalog-digest-v1` vs `v2` …) and the **digest byte format** (length-prefixed concatenation vs structured hash input) — owner **backend-lead**; trigger: this ticket's design pass at dispatch. (ADR-012d not-decided #4.)
2. **The stable lookup handle's Stripe surface** — `lookup_key` vs metadata-marker vs another handle class — owner **backend-dev**; trigger: this ticket's design pass at dispatch. (ADR-012d not-decided #9.)
3. **Manifest carrier type** (table vs artifact) and, if DB-backed: the `UNIQUE(plan_key)` + TTL-index shape, sentinel/unverified migration-provisioned rule — owner **backend-dev + database-lead**; trigger: this ticket's design pass at dispatch. (ADR-012d D-14; database-lead advisory; digest version token interlocks with #1.)
4. **Once-per-deploy mechanism class** — k8s Job vs CI deploy step vs helm pre-upgrade hook (+ backoff) — owner **backend-lead + devops-lead**; trigger: dispatch ruling at the catalogue build; **not decided here** (backend-lead review residual, LOW, accepted as carried).
5. **Reconciler cadence/TTL values** — interval between reads; verdict TTL — owner **backend-lead + devops-lead**; trigger: dispatch ruling at the catalogue build. (ADR-012d not-decided #10.)
6. **Pro/Scale `unit_amount`/currency source** — product's R-number lane must pin the amount cells (the 2026-11-14 packet's amount cells did not survive recording intact; `TKT-316h:204` carries only the monthly guardrail anchors $99/$399) — owner **product + backend-dev**; trigger: product's R-number ruling. **This ticket must not assert, default, or infer the amounts.**
7. **ADR-047 family binding vs deploy-time operator tool** — whether the provisioner is a member of the ADR-047 port family (which carries no Product/Price member at HEAD) or an operator tool outside it — owner **backend-lead**; **STOP — this ticket must not decide this; surface to the user at dispatch.** (backend-lead review finding, owed row; owed to the ruling, never to silence.)
8. **License checks** — no new operator-UI/dependency class is pulled by this ticket; if the design pass pulls any library not already in-repo (e.g. for a CLI artifact class), license-policy research is owed **before** it lands — owner **frontend-lead/backend-lead** per surface; trigger: before any such dependency lands. (ADR-012d not-decided #8, recorded here to keep the thread.)
9. **Audit action class for the verdict-persisted event** — if the build needs one, it enters only by this build's own review + a named ruling — owner **security**; trigger: QA on this ticket. (ADR-012d D10.)

## Plan

1. Dispatch ruling intake: record the dispatch ruling, the not-decided dispositions (or their explicit deferral to the design pass), and the manifest carrier ownership split — dated decision-log rows. If the dispatch intends row 7 (ADR-047 binding) to move inside this ticket, STOP and return to the user.
2. Scaffold the entry point + custody config audit (read-only) + `ManifestStore` seam; `go build ./...`.
3. Implement lookup-before-create + verify-after-create + canonical digest; fake-client unit tests per AC; red/green.
4. Implement the reconciler (read-only) + verdict persistence seam; TTL fixture tests.
5. Implement the `price_present` flip orchestration (verify → manifest → flip); negative tests (failure leaves rows false).
6. Mask-only audit emission + tests asserting tuple shape and zero forbidden fields.
7. Integration (hermetic): full provision run against the fake — fresh venue (creates all), re-run (creates nothing, digests stable), mismatch fixture (exit non-zero), Enterprise (Product created, **zero** Price create calls asserted).
8. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage (≥60% on new packages), `go vet ./...`, staticcheck SA1019; **team lead performs the code review** — seven criteria, `A` floor, grade + per-criterion findings in `## Audit`; **security performs the custody/fail-closed pass** (D9/D10) before close.
9. Lead close-out (owner: team lead): ACs ticked with evidence, commit SHAs in `## Audit`, `Status` flip in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as TKT-365c under the TKT-365 family; draft only; no dispatch; no Stripe call, live or otherwise, is made at cut** | User's 2026-11-15 regroup + acceptance rulings: acceptance opens no lane; the provisioner is D-13's row, dispatched only by the user; venue rulings (any live/testmode account) are the user's and are explicitly out of this ticket. | Cutting as open; a "dry-run against dev account" at cut (rejected: not authorised; venue is the user's); skipping the reconciler fold (rejected: D5 is this lane's integrity half; folding it keeps one reviewer's picture whole). |
| 2026-11-15 | **Reconciler folded into this ticket (read-only; verdict-only; TTL'd; never auto-repair), per the cut brief** | ADR-012d D5 names the catalogue build as reconciler owner; the provisioner and reconciler share the digest, the stable handle, and the manifest carrier — separate tickets would fork the shared seams and double the fake-client surface. | A separate reconciler ticket (rejected by the brief; foldable without scope creep); dropping the reconciler (rejected: D5 is binding; report-only monitoring is a rejected alternative). |
| 2026-11-15 | **Provisioner is one-shot, deploy-time, pre-serve, sequential, plan-key ordered; never at boot, never per replica, never on a request path** | ADR-012d D3 is the ADR's central decision, adopted from the recorded 2026-11-11/15 discussion; N-replica mint is the failure class; boot-time mint is explicitly rejected corpus-wide. | Boot mint (rejected); lazy first-customer (rejected); migration Stripe calls (rejected); parallel artefact creation (rejected: order determinism; re-runs converge). |
| 2026-11-15 | **Canonical-projection digest only; raw-JSON and `LastResponse` hashing rejected** | Provider-added fields would make the digest unstable and couple integrity to Stripe's response shape; the digest binds exactly the ruled invariants — substance over echo. | SHA-256 of raw response (rejected); hashing "whatever Stripe returns" (rejected); nickname matching at confirm (rejected corpus-wide). |
| 2026-11-15 | **Enterprise: Product row ensured, never a Price — from this lane, from migration, from boot, ever** | ADR-012d D2/D3/D8 + the 2026-11-14 product packet (Enterprise negotiated-only, floor-constrained, no public artefact); the per-contract path is its own lane (Deferred D-4/D-15). | A public Enterprise Price "for completeness" (rejected: contradicts the packet and the ADR); skipping the Enterprise Product row (rejected: ADR-012d D2 requires it ensured). |
| 2026-11-15 | **`price_present` flips only post-verification, persisted by this lane; `retired` rows refuse new confirms; neither is ever backed by a static seed truth** | ADR-012d D2/D3 binding pins; presence-as-proof is the rejected class; retirement is chargeability-only and never re-prices existing subs. | Seed-true rows (rejected); reconciler-flips-presence (rejected: conflates verified-now with provisioned-by-deploy); boot-flips (rejected: writes at boot are forbidden). |
| 2026-11-15 | **Not-decided rows 1–9 are carried to dispatch with owners and triggers — none is decided at cut; row 7 is a STOP-and-surface row for the user** | ADR-012d is explicit: "No agent may decide these by silence"; the digest token interlocks with the manifest carrier; ADR-047 carries no Product/Price member at HEAD, so the binding question is genuinely open. | Picking `stripe-catalog-digest-v1` (rejected: inventing the token); defaulting `lookup_key` (rejected); treating ADR-047 as if it already ruled the provisioner in/out (rejected: it cannot rule by absence). |
| 2026-11-15 | **No venue attempt anywhere in this ticket; the fake Stripe client is the only Stripe in the suite; dev/live venues are the user's rulings** | The brief and ADR-012d both fence implementation from venue improvisation; 15432-style venues are for the registry DDL proof (365b), not for artefact creation; any live call without a user ruling is an unauthorised charge path. | "Just checking testmode once" (rejected: it mints real test artefacts and normalises unruled venue use); a `--dry-run` flag that still dials Stripe (rejected: network is the line). |

## Acceptance criteria

- [ ] **AC1 — Hermetic suite green; zero live calls.** Pass bar: `grep -rnE 'api\.stripe\.com|stripe\.com|sk_(live|test)_[A-Za-z0-9]' --include='*.go' apps/core | (filter to this ticket's files)` ⇒ zero hits; `go test ./... -count=1` for touched packages exits 0 with the fake client; the suite fails fast if any test constructs a real Stripe transport (assert via construction guard).
- [ ] **AC2 — Fresh-venue convergence.** Pass bar (fake): first provision run issues exactly the D2 set — Pro Product+monthly Price, Scale Product+monthly Price, Enterprise **Product only** — sequential, in plan-key order; `grep` of the fake's call log shows zero Enterprise **Price** create calls; zero add-on artefacts; zero `$0`.
- [ ] **AC3 — Verify-after-create refusal classes.** Pass bar: fixtures per assertion class (wrong kind; `livemode` flip; `active=false`; product binding mismatch; interval/`interval_count` mismatch; currency mismatch; `unit_amount` mismatch; `metadata.plan_key` mismatch; wrong/absent stable handle) each force a failed provision: non-zero exit; **no** manifest persist for the failing key; **no** `price_present` flip; mask-only audit row emitted.
- [ ] **AC4 — Re-run convergence.** Pass bar: second run issues **zero** create calls (fake call log) and every artefact verifies byte-stably (digest equality across runs).
- [ ] **AC5 — Digest not raw JSON.** Pass bar: a fixture injecting provider-added noise (`request-id`/`lastResponse`-class fields) yields the **identical** digest; the canonical projection struct is exposed by the package and asserted field-by-field in the suite.
- [ ] **AC6 — `price_present` flip discipline.** Pass bar: failure fixtures (any AC3 class) leave the affected key's row `false`; success fixture flips exactly the verified keys and none other; the flip happens only after manifest persistence in the same run ordering (fake call-order assertion).
- [ ] **AC7 — Mismatch/duplicate/undecidable ⇒ fail closed.** Pass bar: duplicate-artefact fixture (two Prices matching the handle) ⇒ non-zero exit; no silent repair; deploy-stop semantics documented in the entry-point help text; the report names the class only.
- [ ] **AC8 — Reconciler is read-only.** Pass bar: the reconciler's client interface exposes **no** write method (compile-time); suite asserts zero write calls in every reconciler fixture; verdict rows written with TTL; a lapsed-TTL fixture yields unsellable; mismatch fixture yields unsellable + mask-only audit row; existing-subscription resolution unaffected (seam test).
- [ ] **AC9 — Custody fail-closed.** Pass bar: prod-class env + unreachable Transit ⇒ refusal by class, zero Stripe calls, zero partial construction; prod + `CSPRNG_STRIPE_DEV_WIRE=1` ⇒ still prod path (flag inert); dev + both env names + dev pin ⇒ dev construction; missing env ⇒ refusal by class; errors never carry values (suite scans error strings).
- [ ] **AC10 — Mask-only rows.** Pass bar: emitted rows match `(tenant_id=n/a=platform, plan_key-or-unresolved, verdict, drift-class)`; suite asserts zero occurrences of `unit_amount`, `price_`, `price_id`, `sk_`, `whsec_`, raw amounts.
- [ ] **AC11 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity staged; `go vet`; staticcheck SA1019 on touched paths; coverage ≥60% on new packages). Pasted.
- [ ] **AC12 — Honesty bars held.** Status stays `draft` until user dispatch + pre-flight; no venue touched; no ADR byte widened (365b owns the fold); no audit class minted; `apps/web` untouched.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged — never asserted)

1. HEAD drift — every anchor above (`platform_stripe_wiring.go`, `internal/config` pins, migration head, registry model from 365b) re-measured.
2. Not-decided rows 1–9 — disposition recorded at dispatch (or explicitly deferred to the design pass with the trigger named); row 7 is returned to the user **before** any implementation choice it touches.
3. Entry-point name/flag contract (`cmd/provision-catalog` vs alternative) — house pattern measured, never guessed.
4. Fake-client vehicle — which existing fake pattern the suite matches; named in the first commit message.
5. `ManifestStore` seam shape — co-owned with 365d; if 365d lands first, consume its carrier verbatim (no second schema); if this lands first, the seam lands here and 365d adopts it by reference.
6. Whether the reconciler runs from the same entry with a mode flag or a sibling entry — design-pass decision; never two code paths doing the same verify.
7. Whether `price_present` flip needs the 365b registry model's store helpers reused (yes, by reference) vs a narrow write-only seam here — reuse by reference; no duplicated store code.
8. pgtest availability for the manifest carrier proof (if DB-backed) — disposable 15432 only; 5432 never.
9. Whether the deploy lane commits to calling the provisioner pre-serve (CI/Job wiring) in this ticket or leaves the wiring to the deploy ruling — wiring is the deploy ruling's act (not-decided #4); this ticket ships the step, not the pipeline.
10. The exact `metadata.plan_key` value strings — the frozen keys from product's ruling (TKT-365a) — recorded, never re-derived.

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order: hermetic package suite with coverage; `go vet ./...`; staticcheck SA1019; doc-integrity; uniqueness; scope-clarity (staged). Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: hermetic suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only |
| (pending) | (pending) | **Security pass: custody/fail-closed (D9/D10) — verdict pending** | owed; no verdict issued from this draft |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-365c)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/cmd/<provisioner-entry>/main.go` | one-shot entry | pending |
| `apps/core/internal/<catalog-provision pkg>/*.go` | provisioner + reconciler + digest + seams | pending |
| `apps/core/internal/<catalog-provision pkg>/*_test.go` | fake-client suite | pending |
| manifest carrier consumer code (if 365d not yet landed) | `ManifestStore` seam implementation | pending (conditional) |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — Row 7 slips into implementation.** The ADR-047 family/operator-tool question must surface to the user before the entry's artifact class is fixed; carrying silently is a contract breach.
- **R2 — 365d and 365c race the manifest carrier.** Two schemas for one carrier is the failure mode; the first to land defines it, the second adopts by reference — recorded in both tickets; never duplicated.
- **R3 — Fake drifts from Stripe's real shape.** The suite proves logic, not Stripe fidelity; the digest's first real-world re-pin is a D-12-class act (ADR-012d), never a silent adjust at a red CI.
- **R4 — Deploy pipeline lands provisioner after serve.** Ordering is the deploy lane's to wire (not-decided #4); if it lands serve-first, the catalogue is honestly red — records a deploy-defect, never this ticket's silent allowance.
- **R5 — Shared custody pins drift in `internal/config`.** Another lane's edit to the pinned paths would silently re-point custody; the config audit in step 2 records any drift found and escalates to security — never absorbs it.
- **R6 — Reconciler alert with no owner.** The alert path ships with a named owner at close (this ticket names it — the catalogue build owner chain, devops-lead for routing), or it is noise.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-012d accepted (`a609c7a56`) ≠ build authorised. This ticket stays `draft` until the user dispatches it.
- No AC is ticked at cut; ticks happen only in the dispatched QA/close sequence.
- No dispatch is implied by this ticket's numbering, lettering, or the parent DAG's order.
- Not-decided rows 1–9 are unproven until their owners/triggers discharge them; row 7 returns to the user before any artefact-class decision it touches.
- **No live or testmode Stripe call is ever made under this ticket.** Artefacts are minted only by a dispatched provisioner run at deploy, under the user's ruling.
- Enterprise has no public Price; Pro/Scale are monthly-only; `price_present` flips only post-verification; nothing here sells anything by itself.

## Refs

- [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-047](../adr/ADR-047-stripe-port-family.md) · [TKT-316g](TKT-316g-first-admin-payment-credentialing.md) (custody rulings) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) · [TKT-365b](TKT-365b-plan-registry-public-plans.md) · [TKT-365d](TKT-365d-boot-readonly-catalog-gate.md) · `docs/sessions/2026-11-15.md` · `docs/tickets/README.md`
