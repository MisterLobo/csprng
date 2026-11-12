# Bucket-B Minor Safeguarding — Buildability memo (backend-lead lane, 2026-11-12)

HEAD at time of writing. Read-only slice; no files edited; nothing verified by execution beyond reads. Binding pins respec'd, not contradicted. Security memo taken as binding pin where referenced.

## 1. Guardian-link consent record — carrier choice (RECOMMEND)

**Carrier: `tenant_{slug}.guardian_links` — a new tenant-template Bun model.** Not `public.users` (the B1/ops anchor must never accrete tenant-domain columns); not `tenant_template.consumers` (party row, display_name + status only; no PII and no per-scope grants fit there).

Cost: one new model + `TenantModels()` registration + ERD refresh + migration pair in one commit. No data backfill possible (no age data exists at HEAD).

## 2. Seam bound on atomic against the guardian-grant write

**The blocking dependency is the enrollment ceremony** — the guardian standing grant must commit atomically with the enrollment triple. At HEAD it cannot; the grant table does not exist, so no serialization point with the triple exists yet.

Recording-arm seam (not built at HEAD): this is where the compromise blocks. If grant-at-enrollment is not atomic, arm-time lookup is absent or ambiguous → must deny. Playback is safe at HEAD independent of the grant (default-deny + CAS terminal moves).

Audit tail / write ordering: the refuse row rides the same transaction or the same outbox as the enforcing write — never before it, never async-best-effort.

## 3. Toggle semantics (RECOMMEND)

**Effective-immediately at the gate, both directions.** Disable ⇒ new B-class admissions refuse from the flip instant (+ audit row). Enable ⇒ inert at the flip; the flag never grants past a red seam (off-by-default, fail-closed).

**Alternative rejected — next-cycle/first-session:** creates a licensed fail-open window for new underage admissions after opt-out; contradicts refuse-then-notice and off-by-default; requires a cycle-boundary carrier that is itself an unbuilt entitlement artefact.

## 4. Disable mid-flight (ENDORSE with one sharpening)

"Refuse NEW B-class admissions only; live sessions complete; no retroactive un-booking" is sound. **Sharpening:** "live sessions complete" must NOT extend to *arming* recording in a session not previously armed. Arm is a new B-class action; after disable, it refuses.

Guardian revocation mid-flight: `withdrawn` blocks playback immediately; the disable ruling must never add latency to revocation.

## 5. Q1/Q10 — `marketplace_consumers` metering (RECOMMEND: occupancy at admission)

Pick occupancy at admission — slot predicate `active_consumers < ceiling` evaluated at the enrollment admission instant. Rejects: distinct accounts/period — bounds commercial volume, not custody exposure; it charges churn, double-counts re-enrollment, and a lost flush window silently resets the count to zero → over-admission of minors.

## 6. Audit-carrier citation (both legs exist at HEAD)

Platform leg: `apps/core/internal/audit/platform_logger.go:48`/`:54` → `public.platform_audit_log` + outbox in one tx; wired as `deps.PlatformAudit` (`server.go:265`, built `:1124-1145`).

Tenant leg: `apps/core/internal/audit/logger.go` `AuditLogger` → `tenant_{slug}.audit_log` + outbox (same file, lines 1-40); model `internal/models/audit_bun.go:12-19`; template DDL `migrations/000017_audit_template.up.sql:24`; injected as `deps.Audit` (`server.go:247-255`).

What does not exist at HEAD: any bucket-B/guardian action vocabulary and any emission point in `recordingconsent` (zero audit references). Owner: backend-dev at the bucket-B/entitlement-enforcement dispatch (ADR-012 D-22); trigger: that dispatch.

## 7. Refuse-paths CI coverage (must-green slice)

Owner backend-qa; green required before any bucket-B commit lands.

- `apps/core/internal/recordingconsent/consent_test.go`, `consent_db_test.go`, `consent_live_test.go` — extend: minor-without-standing-grant deny, granted-but-withdrawn deny, guardian-revocation-during-pending deny, arm-after-toggle-off deny, 24h expiry under arm contention.
- Admission slice: `internal/authz/enrollment_test.go`, `enrollment_bun_test.go`, `invite_accept_test.go` — atomic-triple-plus-grant commit/rollback, missing-grant deny, occupancy CAS.

## 8. Existing tenant conversion cost (per R3/P3)

"Grandfather the relationship, never the meter; no retroactive refuses" — coherent, with one mandatory explicit ruling.

- Pre-flip learners keep relationships; nothing un-enrolled, nothing un-booked.
- Impossible backfill: no age data at HEAD. Guardian grants can never be back-created.
- Coherent reading: bucket B attaches only to (a) new admissions post-flip (deny-until-grant) and (b) existing learners who re-attest and complete the guardian link — until the guardian link completes, the minor's new B-class actions refuse. Unknown-age learners are not B-class, so no refusal is retroactive.
- Meter never grandfathered: already-admitted consumers occupy slots; refuse next admission at quota.
- Cost per tenant: one flag write + plan-registry row + guardian-link ceremony campaign + D6 audit rows at refused arm/booking/consent.
- Blocked at HEAD overall: bucket B has no code, no table, no verifier, no arm seam, no meter, no gate (ADR-012 D7 all not-built). Cheapest correct path: tenant-template `guardian_links` + enrollment-atomic grant + recording-arm default-deny riding `recordingconsent` — everything else refuses until those exist. Failure-closed posture is the build.

**Positions:** §1, §3, §5, §6, §7 RECOMMEND; §4 ENDORSE-with-sharpening; §8 PUSHBACK-explicit (occupancy counts grandfathered learners).
