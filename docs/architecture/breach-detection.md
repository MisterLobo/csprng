# Breach detection — platform design (spec only; not an ADR, not a ticket, binding nowhere)

> **This is a spec, not a decision.** Nothing in this document binds the corpus. No ADR acceptance stands behind it; no ticket dispatches it; tracing an audit-class or handler from the pages below does not imply a build has landed. Every "at HEAD" note is a measurement obligation, not a teased assertion. If any paragraph here ever becomes binding, it moves through a lettered ADR or a ticket, both of which earn themselves through the review loops. Until then it is the shape of an idea; at HEAD the detection surface is unbuilt.

---

## 0. What this document is not

- Not an ADR. It does not pin a production gate, a class vocabulary, a tuple discipline, or a migration — those are ADR-shaped and would be accepted by the cycle they belong to.
- Not a ticket. Nothing here is an AC list; profiles/cases are illustrative at HEAD.
- Not a runbook. Runbooks list owned actions; this document names lanes they would live in.
- Not a market-facing claim. Nothing in this document ever contradicts the accepted custody pins, billing invariants, or the standing 2026-11-14 legal waiver (`docs/architecture/waivers/2026-11-14.md`). The corpus's global legal posture stands; breach detection does not relax it.
- Not a compliance claim. The readiness register (`docs/architecture/readiness.md`) remains the named gap surface; this doc's existence proves nothing about controls being met at HEAD.
- Not a mandate to build anything. Construction is a dispatch decision made by the user and the lanes, never by the doc.

---

## 1. What HEAD actually carries (measured, 2026-11-14)

- `apps/core/internal/audit/relay/` — the signed audit relay (TKT-126, `in-progress`): per-tenant-audit outbox poll → NATS JetStream publish with dedup; mask-only, never key-bytes, never PII values on the wire. Federation-class signed by OpenBao Transit (per-audit), Ed25519 class.
- `apps/core/internal/audit/audit_bun.go` — the tenant-side audit table carrier.
- `apps/core/migrations/000019_platform_audit_log.up.sql` — the platform-side composite; `action TEXT NOT NULL`, no CHECK; no class registry at HEAD; mask-only tuple is emitter-side discipline only.
- The breaker stack — `TKT-321*` lanes (gateway/gRPC/Temporal/payments). Breakers exist; breaker firings are not yet telemetry.
- RLS at HEAD lives in `apps/core/migrations/000011_rls_enforcement.up.sql` and `000012_rls_force_rls.up.sql`. Isolation test FAIL outstanding at `docs/tickets/TKT-129-rls-enforcement.md` (TKT-194 hand-off).
- `apps/core/internal/audit/retention.go` — hard-coded 365/1095/365/2555 constants; **unwired** at HEAD (zero `NewPurger`/`PurgeExpiredRecords` call sites outside the file itself). If it never runs, detection capacity attached to retention-alerts is also zero.
- No SRE function exists. No PagerDuty, no on-call rotation, no incident-comms chain, no incident record. Every alert class below has no recipient at HEAD today.
- No detection outside of application-layer events. No WAF, no cloud Security Hub, no SIEM, no itinerant probes, no canary credentials at HEAD.
- ADR-047's Stripe defence stack (breaker + retry; ADR-014's layer totalities) is production-grade for latency and availability, and will happily swallow a probe storm in plain sight unless detection reads it.
- `docs/architecture/readiness.md` — the register stands; at HEAD, gaps G20 / S3 / S4 / S11 are the relevant categories; any detection anything would partly feed.

**Consequence:** any breach-detection build at HEAD sits on top of `TKT-126` (relay) and `TKT-194` (RLS). Both are pre-requisites for one defensible detection lane — one without the other produces a detector blind to either network I/O or data-layer violations.

---

## 2. Goal

Detect -with a fidelity justified by the corpus's own disciplines -who moved where when it matters, inside tenant boundaries and across the platform's control surfaces, and to fail closed in a way an operator can act on. Detect, not merely alert: every rule here carries its own owner, clock, and closure lane.

## 3. Threat classes the platform actually faces

| # | Class | HEAD seam it attacks | Detection must notice |
|---|-------|----------------------|----------------------|
| T1 | Credential stuffing / session hijack onto tenant-admin | ops adminion login + `MintAdminAssertion` | anomalies in session-mint rate; cookie shown at wrong origin; device-fingerprint flip on same cookie; admin logins from unusual ASN |
| T2 | Mass booking / spam / slotting abuse | `booking/*` create / confirm path; slug reservation | burst velocity per tenant; action-mix drift (create-confirm loops); burst-versus-30-day baseline |
| T3 | Slug enumeration / content scraping | admit + rate limits acting as blind probe | non-existent-slug hit-rate over threshold; verb-set-out-of-vocabulary; 404+401 streaks |
| T4 | Insider abuse — ops/CLI-tier rules | `cmd/admin` lanes; ops console | break-glass events not preceded by a matching enrollment action; cli change accumulation outside review |
| T5 | Data destruction from an insider or compromised lineage | OpenBao Transit mounts; object deletes | unexpected mount destruction/raw-key export; delete-class flashes at the purge/purge-adjacent surface |
| T6 | Audit-trail tampering | `audit` relay/Bun | signature check failures; gaps in dedup identifiers; replayed envelopes; relay divergence (publish vs ledger) |
| T7 | RLS/isolation violation | DB layer (`000011`/`000012`) | cross-tenant row leakage meausred via canary rows scanned per-query; fail-closed unconditionally |
| T8 | Exfil via mass API pulls | any masked-read seam | mask-only count threshold per tenant-hour; bulk exports attempted; odd filter shapes on list endpoints |
| T9 | Supply-chain rotation at the gate | gateway / gateway-adjacent services | image-hash mismatch vs build attestation (when attestation exists at HEAD — currently not; see CI lanes) |

T5 and T7 are the two that "we would never have known" at HEAD. Both are detectable today with only relay + RLS.

---

## 4. Detection planes (lanes from the platform outward)

**D0 — Perimeter & admission.** ops admissions carry the corpus's contract surface (verb vocab, rate limits, tenant resolution, JWT-check flow, the `RequireMatchingTenant` family). Anything else happening there is protocol nonsense and gets `-no-accept`; anything inside the vocabulary that looks statistical is interesting. Sensors: burst velocity per slug + ASN + verb combination; non-existent-slug hit-rate; 401-per-tenant threshold; the `x-tenant-assertion` header presence mismatch (header sent by non-mint pipeline). Output shape: terminal-log line only — a raw event to the relay, tagged by boolean class, no freetext.

**D1 — Auth/enrollment.** Mint rate per tenant; session-cookie arity mismatch across subdomains; device-fingerprint flips on the same cookie; session-extension bursts; plus the break-glass carry (`sudo:*`-class; TKT-227) for any `admin tenant ...` motion. The credential-class fingerprint at HEAD is the `opaque_registration` stream; mutations to its cadence would be a direct attack in T1.

**D2 — Tenant business plane.** Per-tenant action-mix baseline: per-tenant action hash today vs trailing-30-day equivalent (create-vs-cancel-confirm ratio, delete-class spikes, admin actions/h). A single-action hour with a 10x trailing median is enough to page-tails. Special case: a first-ever `DELETE`-class action per tenant fires class info immediately.

**D3 — Data plane.** Blind-index mismatch rows (values that leaked back through wrong KDF bind); RLS isolation failure (TKT-129's failure mode, enforced via canary-membership vs RLS/forced-RLS): a single row visible under a non-RLS-aware path at today = instant page. Transit unwrap failures on deletes on mount lanes outside a ceremony.

**D4 — Audit-trail.** Signature fail = halt-and-page unconditional (i.e. we shut the edge itself). Relay dedup non-collision: two different events land same identifier — text fingerprint fail event. Per-tenant last-audit-seen watermark drag: a tenant that went silent two consecutive minutes at P1 boundary fires.

**D5 — Breaker stack (as signal source).** ConsecutiveFailures >= 5 over all endpoints ⇒ page "something half the control surface has tripped" directly from the breaker corpus. `TKT-321*`'s breaker emissions are exactly this detector; nobody is reading them yet.

**D6 — Insider lane.** Any non-ceremony operation that touches host-level artefacts: direct mount writes, direct bun table edits outside migration, `DROP SCHEMA` lines outside the pending purge leg, file-class access outside the standard wrap flow. OpenBao piece: emergency-key read at a time of no declared emergency fires immediately.

**D7 — External intel.** ASN intel tied to scanner families (Shodan/GreyNoise style) in the ingress ASN filter; not queried in-itself but checked on abnormal P0 — too expensive to run by default, per-hit refinement only.

Per lane, one owner — the blocker at D3 is the unfixed isolation FAIL at HEAD; every lane above it defers to D3 as foundation.

---

## 5. Aggregation & decision tree

**Stage A — Classify (of course).** Every plane emits a boolean token {alarm, normal} with an evidence tuple `(plane, metric_name, current_value, threshold, window)`. Zero freetext reaches aggregation; freetext lives at the log layer.

**Stage B — De-noise.** For P2-class (tenant-plane) events, require a P1 amplifier before paging (D4-relay signed by anything at D3: RLS drift; D3: signature fail; D5: ambient breaker cluster-wide; D6: insider stroke). For P0-class, page at minimum P2, never auto-suppress.

**Stage C — Worst-plane-fires.** If any of {D3, D4, D5, D6} fire → P1; else if D1 + D2 fire together for the same tenant within the same window → P2; else P3 (telemetry). Stage C is an AND, not an OR of correlated alerts on noise.

**Stage D — Quest.** P1: PagerDuty fire the rev-2 oncall lane (nonexistent at HEAD — the lane would be created by this build if instantiated; RBAC requires a witness for the response). P2: email + 15-minute SLA + weekly review. P3: dashboard histogram only. Stage D needs one more artefact not at HEAD — corda/TEE storage for case files. Runbook lane (runbook P3 assertions belongs) — piggyback of notifications lane, but not assembled today.

**Windows:** fast-PD fires fire-then-warn: 30s aggregation window default. Two P3 alarms merge into P2. No averaging masks any P1.

---

## 6. Response lanes

- **P1 (data leak, RLS violation, audit signature fail, insider attack)** — gates closed: tenant-scoped issuer revokes all issued sessions for the tenant (pin: TKT-1xx specialist lane builds this); any legitimate activity from that tenant 404s until the secondary operator re-issues. Operator sign-off mandatory at each severity re-evaluation; log the closure as one `security_incident` row into the platform audit log by caller-minted signed envelope.
- **P2 (credential stuffing, massive abuse, breaker cluster)** — rate limit further toggle → log context ≥ 24h hold at the assertion-store → re-review by SRE/ops 30-minute carve unless tenant reaches incident-report threshold (≥5 different source ASNs producing the same abuse shape). If a toxin signature exists, pin auto-ban at ingress.
- **P3 (telemetry)** — histogram fills tomorrow's review; no authored response without the review.

**Forgery-of-detection**: if the detector itself fails to produce a signal when it should have (test-case sweep weekly), the failure is P1-reported. A silent detector is worse than a loud false positive.

**Test harness (never omitted)**: a pinned test fixture `cmd/probe/` (named here only — not cut): scripted sweep of D0-D6 attack paths, every lane must respond-and-not-false-positive otherwise re-tune. Without the harness, the detector goes blind season 2.

---

## 7. What's explicitly deferred at HEAD

- An SRE org and PagerDuty — the corpus has no producer arrangement; detector alerts would literally have no recipient.
- A SIEM — between at HEAD breaking surfaces never clear PII redaction constraints; any SIEM ingest thereof would carry PII out of the redaction lane; this is a blocker for any 3rd-party SIEM sale at this posture.
- Per-tenant anomaly baselines — the trailing-30-day baseline vector needs a month of live tenant production to be credible; cold-start start-domain would false-positive growth-decay.
- A ruling on whether the first closed detection lane becomes a mandatory page for all tenant ACs (would ride via the TKT-xxx ticket; user's act).
- Ratification of a dedicated breach runbooks (TENANT-notification duty lanes tied to GDPR Art. 33/34 dryuns — the readiness register names this pending; this doc endorses building it, never autopins it).
- Feature-flag-level killswitch per tenant tier — zero transversal tests verify it exists at HEAD.

## 8. Blind spots at HEAD today

Honest enumeration of where this design can lie to us if built without more groundwork:

1. TKT-129 is not yet fixed at HEAD. D3's canary-row proof cannot be made until TKT-194 lands green somewhere; any P1 framework crossing D3 today is theatre.
2. D4 requires the TKT-126 relay to be in-service before signature checks are meaningful. A signature-check alert against a silent relay fires on nothing.
3. The P3 histogram channel requires a destination (internal dashboard etc) — not at HEAD.
4. P0's hit-rate instrument has no baseline until 2026-11-14+7d of production ingestion informs T2-class; expect a false-positive flood first 14 days.
5. Insider lane D6 assumes CI/CD attestation land — at HEAD, no host-multi-tenant attestation mechanism exists for build deploys; `T9` is mostly prose.

## 9. What would land later — in order (illustrative, not dispatched)

1. Close the relay at HEAD (TKT-126), then prove isolation once and for all (TKT-194 green).
2. Add `/metrics-internal/relay_canary` to every tenant-scoped merge path — get D3 measurable.
3. Wire D5 into one PagerDuty lane — detector gets its first recipient, cold.
4. Nothing gets cut anew at the window you read this page: re-read against the corpus at that moment before wiring any class vocabulary or AC pins; invite nothing new until the above run.
5. Only once detector 1-cycle exists: incident-runbook lane cuts; GDPR Art. 33/34 applicable notifications lane; run-total with shadow-scripts.

## 10. Two takeaways for the immediate road

- The corpus already has signatures, audit provenance, and DQ generation; none of it is routed to anyone who could react. Detection without delivery IS a detection of absence.
- The correct sequencing order is TKT-126 → TKT-194 → this lane's build — detector prerequisites in that order. Any other order hands you a screen full of red noise or nothing at all — neither is safe.

---

*This document is a spec. Making any of it binding rides through ADRs and tickets at their own pace — never edit this page expecting the corpus to inherit anything from touching it.*
