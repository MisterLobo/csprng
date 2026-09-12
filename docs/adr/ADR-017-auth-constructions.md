# ADR-017: Auth constructions — OPAQUE, JWT profile, passkeys, migration gates

- **Status:** accepted
- **Tags:** security, crypto, backend
- **Date:** 2026-09-10
- **Reviewers:** architect, security
- **Accepted:** 2026-09-12 by security review against the must-fix list (alg binding, OPAQUE properties, passkey ceremony, KDF floor, JWT day-one set, secret floor, lifecycle + process); verifier-store + values still OPEN with 2026-10-12 expiry
- **Review expiry:** 2026-10-12
- **Linked tickets:** TKT-009 (auth design; secreview advisories A1–A7), TKT-070 (OPAQUE full layer; Repair R1–R5 authoritative; Day-one ACs)

## Context

`auth.md` §6 deferred seven constructions to "auth ADR (suggested ADR-003)" (TKT-009:9), but ADR-003 is already consumed by the Percona data layer (`ADR-003-data-layer.md` title), so the pointer was unresolvable and every TKT-070 "deferred to ADR-003" reference dangled; this ADR takes the next free number (ADR-017) and owns those seven constructions design-only, ratifying only properties evidenced in `auth.md`, `privacy-ux`, and `rbac-rls` while leaving values TBD with decision rules.

TKT-070 Repair R1–R5 (2026-09-10, authoritative) is taken as decided input: Signal performs PAKE + assertion issuance, Core validates assertions and owns JWT mint/validate/revoke with server-side tenant/role derivation, Gateway is proxy-only, Web talks to Gateway only (R1–R2); `tenant_id`/`roles` are never copied from assertions and never defaulted (R3); citations point at ADR-017, not ADR-003 (R4); single-secret HS256 is a mechanism, not §1 compliance, and status edits are not ACs (R5). TKT-070 Day-one ACs pin behavior now and mark values/shapes NEEDS-ADR — this ADR is the ADR they need: it ratifies the properties those tests enforce and leaves the marked values OPEN with named removal artefacts.

## Decision

### 0. Ratified interface — who verifies, who mints, who proxies

RATIFIED (explicit interface decision, not an assumption): Signal is the OPAQUE PAKE server — verifies enrollment/login proofs and issues short-lived assertions, mints no JWTs, exposes no public surface. Core is the sole JWT authority — validates Signal assertions against the issuer allowlist, derives `tenant_id`/`roles` server-side from the validated `sub` via membership lookup (never copied, never defaulted, per Repair R3), and owns mint/validate/revoke plus the TTL-bound denylist. Gateway is proxy-only — no minting, no PAKE, no JWT state — and is the sole public-facing runtime. Web talks to Gateway only. AI and Ops trust Core's JWT authority and mint nothing.

Reasoning: `auth.md` §2 names only the Go authority for minting and a generic "server" for PAKE-side work, which left the ticket's dual assignment unresolvable at implementation level; Repair R1 resolved it by blast-radius separation — long-lived credential-verification work lives in the Rust runtime while minting keys live in exactly one authority, so every validator (Gateway, AI, Ops, future Keycloak federation in §4) has a single trust root and a compromise of one side does not hand over the other. The proxy-only Gateway keeps the public surface to one runtime (`auth.md` §0).

Rejected alternative: Core-does-PAKE (Core runs PAKE verification and holds verifier material alongside minting keys). Rejected because it unions the two highest-value secrets (credential store + minting keys) in one blast radius, contradicts the Repair R2 transport (Gateway→Signal gRPC `OpaqueService/VerifyProof`, Gateway→Core RPC `AuthService.ExchangeAssertion`), and forces the data authority to also become the PAKE hot path. Reopen evidence: measured PAKE RPC-latency report showing the proxied path cannot meet the login budget, or removal of the Signal runtime — either reopens this section, not silently.

### Verifier-store placement — OPEN with decision frame

OPEN (no pick without evidence): Option A — Core-owned envelope store with Signal verifying via RPC — vs Option B — Signal-owned tenant-scoped verifier store. Either way the store is tenant-scoped per `rbac-rls.md` §3 (schema-per-tenant; no `tenant_id` column, §1 below).

- DRI: architect. Acceptor: security.
- Interim preference (NOT ratified): Option B, Signal-owned tenant-scoped store — adopted from the backend-lead draft as a working preference per TKT-070 Repair R5, carrying zero ratification weight; Phase-2 spikes may assume it behind non-production stores only (see Interim-build rule).
- Evidence checklist (all three required to pick): (1) Rust `search_path`/pooler spike — Signal sets per-request schema via the pooler correctly under transaction-mode pooling per `rbac-rls.md` §3.6, with the SET-before-first-query transcript; (2) PAKE RPC-latency report — Gateway→Signal→Core exchange timings against the login budget; (3) audit story — cross-tenant audit-log design for verifier access (dual-control, self-audit, signed records) consistent with `rbac-rls.md` §7 item 4.
- Expiry: 2026-10-12 — undecided by then, the DRI either extends with recorded reasoning or narrows to one option with the completed checklist attached.

### 1. OPAQUE envelope format

- RATIFIED (enforceable properties): zero password strings anywhere server-side — no `password` field in any request struct, log, span, or error; only OPAQUE proof/record bytes cross the wire (`auth.md` §2, `privacy-ux.md` §3). Per-record salt, served publicly (`privacy-ux.md` §3: "Salt fetched from server (public)"). Authenticated envelope with transcript and server-identity binding (responses bind the session transcript and the verifying server's identity, so a proof cannot be replayed against another server or session). Tenant-bound lookup with timing discipline — the verifier is resolved from the server-derived tenant schema (§0/R3), and failures return the generic "Authentication failed" with timing discipline that reveals nothing about account existence (`privacy-ux.md` §§3/9; TKT-070 `TestErrorTimingDiscipline`). PAKE verification is rate-limited with a generic lockout message (thresholds OPEN). Gateway→Signal and Gateway→Core RPC hops are mutually authenticated and propagate tenant server-side — never from client-presented values.
- OPEN (TBD): exact record shape and wire messages. DRI: backend-lead. Acceptor: security. Evidence: OPAQUE client-library evaluation matrix (WASM + mobile surfaces) filed under TKT-070 Phase 2, plus the Signal↔Core interop transcript (salt-serve → proof-verify → assertion-issue). Rule: smallest shape preserving zero-knowledge plus tenant scoping. Review: 2026-10-12.

### 2. KDF/AEAD params

- RATIFIED (properties only): memory-hard verifier derivation and wrapped material under tenant keys are TKT-070/ADR-001 properties — Argon2id-derived verifiers with no plaintext storage (TKT-070 decision log), wrapped under the ADR-001 L2 KEK/DEK hierarchy via OpenBao Transit (non-exportable KEK, per-envelope DEKs) — not `auth.md` §§0–2 claims (`auth.md` states no crypto construction, §5). Safe-floor rule: the class is fixed (memory-hard password hashing for verifiers; authenticated encryption for envelopes) at a named library/OWASP minimum floor or better; parameters tune UP from benchmarks only, never copied without measurement on the target runtimes. AAD binds `sub` plus the tenant identifier, so a wrapped record is not detachable across accounts or tenants.
- OPEN (TBD): algorithm choices and numeric params; no pins here. DRI: security. Acceptor: architect. Evidence: Argon2id benchmark report on target runtimes plus a second review pass. Rule: lowest-cost params meeting the properties, never copied values without measurement. Review: 2026-10-12.

### 3. JWT profile ratification

- RATIFIED (day-one set): stable opaque `sub`, never reassigned/recycled. Issuer allowlist plus `kid` config-only rotation (new issuers and rotated material need configuration only). Algorithm allowlist with per-`kid` binding; `none` and absent-`kid` tokens rejected. Joint `iss`+`aud` validation on every call with distinct Signal vs Core `iss` values (Signal assertions and Core JWTs are never confusable). Short access lifetime with `aud` scoping, enforced every call; bounded clock-skew (validators enforce a configured maximum, value TBD). `jti` single-use on assertions and refresh tokens — replay rejected. Refresh rotation with reuse detection revoking the chain. `kid`-compromise removal with a propagation bound (retired material stops validating within a bound, TBD). Dual-issuance window bound for P2 migration (both issuers allowlisted only inside the window, then the retired issuer is removed). Sender-binding (DPoP proof or mTLS client binding) fail-closed — binding absent or invalid means reject — plus step-up elevation for consent/payment actions. Exchange-time enablement/membership with a TTL-bound denylist whose entries live at most one access lifetime. (Fixed `rpId` lives in §6; this section cross-refs it and does not restate it.)
- OPEN (TBD): exact claim names/values, lifetimes, audience values, rotation/skew/denylist/propagation/window values. DRI: backend-lead. Acceptor: security. Evidence: Phase-1 operating evidence plus the validator-rotation rehearsal log. Rule: lifetimes and bounds from measured session risk, never invented. Review: 2026-10-12.

### 4. Migration trigger thresholds

- RATIFIED: three dimensions fixed per `auth.md` §4 — B2 org-SSO demand, admin-console need, operating capacity.
- OPEN (TBD): numeric gates for all three. DRI: architect. Acceptor: backend-lead. Evidence: sustained counts over an agreed window plus the runbook-rehearsal record. Rule: gates set from operating counts; migration lands only when all three are met. Review: 2026-10-12.

### 5. HSM custody for minting keys

- RATIFIED: minting material supports `kid` rotation by configuration; no break-glass or impersonation right; disclosure rule unchanged. Interim secret floor (applies to every non-production secret until custody is ratified): scoped access (least-privilege holders only); never logged or cached; zeroized after use; distributed only over an authenticated channel; rotation/compromise cadence bound (cadences TBD in the OPEN item).
- OPEN (TBD): custodians, ceremonies, rotation cadence values. DRI: security. Acceptor: devops-lead. Evidence: custody-rehearsal log (dual-control ceremony) plus accepted audit-trail design. Rule: dual-control ceremonies; material never leaves the boundary in recoverable form. Review: 2026-10-12. ADR-001 cross-ref: day-one floor is ADR-001 L2/L3 practice (Transit non-exportable KEK, SOPS/age-sealed platform keys, ~90-day rotation); ADR-001 defers hardware-HSM-vs-SoftHSM, and so does this section.

### 6. Passkey policy details

- RATIFIED: dual-credential under the same `sub`; `rpId` fixed day one — the brand's canonical authentication apex recorded at tenant onboarding, one value per brand, immutable, so P1 needs no re-enrollment (moved here from §3; §3 cross-refs). Prefer-passkey with OPAQUE fallback. Generic errors per `privacy-ux.md` §9 (no enumeration, verbatim copy on Web). Recovery-kit gate from `privacy-ux.md` §3: "forgot" leads to recovery-kit restoration and credential re-enrollment, NOT a password reset — email-link reset is rejected as account-takeover-by-email. Linking ceremony: adding a passkey to a live account is authenticated (proves control of the existing credential) with step-up. User-verification floor: UV is required for sensitive-action elevation (posture values OPEN). Attestation rule: an attestation expectation exists (values OPEN) so enterprise attestation can be required without re-enrollment later.
- OPEN (TBD): attestation expectations, user-verification posture values, fallback and linking-rule detail. DRI: frontend-lead. Acceptor: security. Evidence: device-matrix test report plus the recovery-kit flow review record. Rule: phishing resistance grows without locking out endpoints lacking passkeys. Review: 2026-10-12.

### 7. Enrollment-revocation mechanics

- RATIFIED: `sub` lifecycle (never reassigned/recycled). Enrollment authorization — who may create and enable an account is decided server-side before any credential material exists. Offboard sequence — disable enablement, denylist live tokens, then terminal disposition, in that order. Terminal disposition (A6): verifier and credential material destroyed, never exported — the `auth.md` §4 ceremony rule (issuance moves, recoverable secrets never move) applies to offboard too. Overload fail-closed — saturation rejects new sessions rather than skipping checks. Fresh-`sub` on re-enroll — re-enrollment after offboard mints a new stable `sub`; the old value is never recycled.
- OPEN (TBD): lifecycle state names, offboard sequencing timers, denylist sizing values. DRI: backend-lead. Acceptor: security. Evidence: load-tested sizing report plus the offboard-rehearsal record. Rule: denylist entries live at most one access lifetime; sizing from measured peak revocations. Review: 2026-10-12.

## Alternatives Rejected

| Alternative                                                     | Why rejected                                                                                                                                                                                                                                                                            | Reopen evidence                                                    |
| --------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| Pinning the verifier store (Option A or B) now                  | `auth.md` never assigns PAKE-side storage to a runtime; asserting without interop and tenancy evidence risks a credential-store rewrite (TKT-070 Repair R5).                                                                                                                            | Completed store evidence checklist (§0 Decision frame)             |
| Core-does-PAKE (Core verifies + holds verifiers)                | Unions credential secrets with minting keys in one blast radius; contradicts Repair R2 transport; makes the data authority the PAKE hot path (see §0).                                                                                                                                  | PAKE RPC-latency report against budget, or Signal runtime removal  |
| Single-secret HS256 as §1-compliant, or RS256 from day one      | Single-secret HS256 with a static `kid` satisfies neither half of the §1 MUST (allowlist + multi-`kid` dispatch); RS256 day one adds migration crypto before the Keycloak need exists. Middle holds: HS256 mechanism with allowlist + multi-`kid` dispatch day one (TKT-070 Repair R5). | Keycloak migration triggers met (§4), or measured rotation failure |
| Single strangler option for P2                                  | Assertion-exchange federation and dual-issuance cutover suit different B2-SSO realities; one path force-fits (TKT-009:48).                                                                                                                                                              | Operating evidence that one path covers all B2-SSO cases           |
| Physical-HSM-only custody day one                               | ADR-001 defers hardware-HSM-vs-SoftHSM and sets the Transit/SOPS floor; demanding HSM hardware before the custody rehearsal blocks Phase 1 on procurement (see §5).                                                                                                                     | Production custody rehearsal + accepted audit-trail design         |
| `tenant_id`-column scoping for verifier/auth tables             | `rbac-rls.md` §3.1: the schema IS the boundary, not a column — column scoping reintroduces the missing-WHERE-clause class this design eliminates.                                                                                                                                       | A new ADR superseding `rbac-rls.md` §3 (not this ADR)              |
| Attestation/UV poles: require-everywhere, or require-nothing    | Require-everywhere locks out endpoints without authenticators, violating the §6 rule; require-nothing sets no phishing-resistance floor for elevation. Middle holds: UV floor + attestation rule ratified, postures OPEN.                                                               | Device-matrix test report                                          |
| Reusing the ADR-003 number for auth                             | Slot consumed by the data layer; reuse would collide titles and break the ADR index.                                                                                                                                                                                                    | None (structural)                                                  |
| Pinning KDF/JWT/threshold values now without operating evidence | Repeats the exact risk TKT-009 called out: invented gates and pins decided without measurement.                                                                                                                                                                                         | Operating evidence per each section's named artefact               |
| Hold acceptance until values are pinned                         | Rejected at acceptance 2026-09-12 (security review vs must-fix list): all seven properties/bounds present, so values stay OPEN with named artefacts to 2026-10-12; pinning now repeats the TKT-009 invented-values risk.                                                                | Values-ratification evidence per §§0–7 OPEN items                  |

## Deferred

Interim-build rule: until sections above are ratified, Phases 1/3/4 may build ONLY with ephemeral or test-vector values behind non-production stores, and ONLY with fail-closed defaults enforced: algorithm binding (allowlist + per-`kid`, `none`/absent-`kid` reject); unknown-issuer and unknown-`kid` reject; `jti` single-use (assertion/refresh replay rejected); generic errors with timing discipline (no enumeration); zero password strings anywhere server-side. Anything that would persist an interim value into a production store or claim §1 compliance for single-secret HS256 is forbidden (see Consequences). The circularity (no values without evidence, no operation without values) is broken by the Phase-2 spike outputs: the PAKE RPC-latency report, the Rust pooler `search_path` spike, the Signal↔Core interop transcript, and the Argon2id benchmark report on target runtimes — these are the evidence the OPEN items above are waiting for.

TKT-009 secreview advisories A1–A7 carry-forward (TKT-009:51; TKT-070 Day-one ACs §5):

| Advisory                                                      | Owning section        | Owner         | Removal artefact                                                                         |
| ------------------------------------------------------------- | --------------------- | ------------- | ---------------------------------------------------------------------------------------- |
| A1 fallback-linking ceremony                                  | §6                    | frontend-lead | Linking-ceremony review record + device-matrix test report                               |
| A2 `iss`/`aud` pairing + dual-issuance window bound + removal | §3                    | backend-lead  | Validator-rotation rehearsal log + dual-issuance window/removal runbook                  |
| A3 assertion `iss`/`aud`/`exp`/`jti` + replay                 | §3                    | backend-lead  | Assertion-shape spec + `jti` single-use test evidence                                    |
| A4 allowlist change-control                                   | §3                    | backend-lead  | Allowlist change-control runbook + config-only rotation test                             |
| A5 `rpId`/domain rule                                         | §6                    | frontend-lead | `rpId`/domain rule note (apex-canonical; white-label custom-domain disposition) reviewed |
| A6 terminal verifier disposition                              | §7                    | backend-lead  | Terminal-disposition ceremony record                                                     |
| A7 binding fail-closed + skew/denylist sizing                 | §3 (+ §7 sizing half) | security      | Sender-binding fail-closed tests + skew/denylist sizing note                             |

Exact wire schemas and primitive pins stay deferred until the named operating evidence exists.

## Consequences

What Phases 1/3/4 may build now (under the interim-build rule only): Core mint/validate/revoke with ephemeral secrets and fail-closed defaults; Gateway proxy contracts (`/login`, `/validate`, `/logout`, `/refresh` forwarding unchanged); Web Gateway-only client with `httpOnly`-or-memory JWT storage and `sub`-only display; Day-one AC behavior tests with NEEDS-ADR values held as properties. Phase 2 is the instrumented spike: it must produce the four spike outputs named above, and nothing in Phase 2 touches a production store.

What is forbidden: production verifier stores or production key material before §§1/2/5 ratify; production value pins (lifetimes, KDF params, thresholds, cadences); any public Signal surface; Core PAKE or verifier storage unless Option A is ratified; password strings server-side; `tenant_id`-column auth tables; any ceremony exporting recoverable credential secrets (migration backdoor); claiming §1 compliance for single-secret HS256; treating status edits as acceptance gates.

Gate note: this ADR is `draft` — per the index lifecycle, implementation tickets may start only when it is `accepted`. TKT-070 is already `in-progress`, so its interim builds proceed SOLELY under the interim-build rule (non-production stores, ephemeral values, fail-closed defaults); production wiring waits for `accepted`. If this ADR is still `draft` at the 2026-10-12 review expiry, the reviewers either extend with recorded reasoning or narrow the OPEN items — values do not leak into production by silence.

## References

- `docs/architecture/auth.md` §§0–6
- `docs/design/privacy-ux.md` §3, §9
- `docs/architecture/rbac-rls.md` §§3–4, §7
- `docs/tickets/TKT-009-auth-design.md` (secreview advisories A1–A7)
- `docs/tickets/TKT-070-OPAUTH-full-layer.md` (Repair R1–R5, Day-one ACs)
- ADR-001 (L2 KEK/DEK, Transit, HSM-vs-SoftHSM deferral)
