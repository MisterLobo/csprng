# Tenancy and data

Purpose: define the tenancy key, org vs independent scoping, booking and live
lifecycles, data classification, blind-index usage, provisional retention, and
how disclosure consent applies. Runtime scope starts at `@csprng/web` and
`@csprng/web-e2e`. Mechanisms live in `crypto-layers.md`; this doc links there.

> **Table schema reference**: `table-schemas.md` — complete table definitions for all shared and tenant-scoped tables.

## Audience

- **architect**: owns tenancy boundaries and per-vertical policy exceptions.
- **backend-lead**: enforces tuple scoping, envelopes, and state transitions.
- **frontend-lead**: owns booking UX, consent receipts, and opt-in storage UX.
- **security**: reviews isolation, classification, and disclosure application.

## 1. Tenancy key

The tenancy key is the logical tuple `(b1_tenant, org_id, provider_id, consumer_id, session_id)`, in exactly this order. It is a logical scope tuple, distinct from `kid`.

| Field         | Semantics                                              |
| ------------- | ------------------------------------------------------ |
| `b1_tenant`   | Platform-owner white-label tenant, e.g. `t_9f3k`       |
| `org_id`      | Org scope under the tenant, e.g. `o_7q2m`              |
| `provider_id` | Service provider in scope, e.g. `p_4h8s`               |
| `consumer_id` | Service consumer in scope, e.g. `c_2m6p`               |
| `session_id`  | Single booking or live session in scope, e.g. `s_8d1e` |

Example scope plus key reference (opaque IDs only, never slugs):

```text
(t_9f3k, o_7q2m, p_4h8s, c_2m6p, s_8d1e)
kid = tenant/{tid}/org/{oid}/{purpose}/v{n}
kid = tenant/t_9f3k/org/o_7q2m/booking/v3
```

Actors (role taxonomy per ADR-025 §1):
B1 = platform owner/vendor (staff operate cross-tenant; shared identity).
B2 = the tenant (customer business); tenant admins enroll per tenant — first via B1 provisioning/sales invite, subsequent via tenant-admin invite (email-only until accept).
C = providers + consumers, both per-tenant isolated identity.
Providers split: org-member (tutoring schools, institutions — tenant/org-issued invites) vs independent/solo (self-serve like consumers; org*id = provider:{id}; own ind* schema).
Invitations: L2/L3 + org-member providers (tenant/org-issued; first-B2-admin B1-issued); never consumers.
Runtimes per `read.txt`: CS = C Sharp: Platform Ops;
P = Python: Own AI authority, inference, intelligence, assistance;
R = Rust: RT Control Plane; N = NestJS: API Gateway;
G = Go: Owns data, authority, business logic, payments.

## 2. Org vs independent

Independent providers use `org_id = provider:{provider_id}`: a disjoint
type-tagged namespace with no second hierarchy, so IDs can never collide. A solo provider gets the same envelope scoping as an org. Example: provider `p_4h8s`
scopes as `org_id = provider:p_4h8s` under tenant `t_9f3k`. Offboard follows the same re-wrap-vs-destroy ceremony as org offboard. Envelope and `kid` discipline
is defined in [crypto-layers §§3–4](crypto-layers.md#3-per-layer-details).

## 3. Booking state machine

States: `slot` → `hold` → `confirm` → (`cancel` | `no-show`) with `reschedule`
as a cancel-plus-rebook note, never an in-place mutation.

- Idempotency: one idempotency key per hold and per confirm; retries return the same hold under `t_9f3k` / `o_7q2m` without creating a second hold.
- Timezones: store UTC plus the org display zone; render in the org zone.
- Double-book prevention: unique constraint on (provider, slot-start) per org scope, e.g. `p_4h8s` at one slot-start under `o_7q2m`; hold expiry releases it.
- Per-org policies: cancel window, no-show fee flag, and reschedule limit come from org config, e.g. `o_7q2m` allows reschedule up to 12h before start.

**Deferred to ADR-001:** booking-search index scope and retention enforcement.

## 4. Live state machine

States: `lobby` → `live` → `ended`, with presence plus consent receipts.

- Presence: join/leave events keyed by `s_8d1e` under `t_9f3k` / `o_7q2m`.
- Consent receipts: per-artifact receipts recorded at the client endpoint before
  any consented upload; receipt references `s_8d1e` and the artifact hash.
- Layers: L1 client-side E2EE covers live session media and confidential doc bodies; L2 tenant/org keys cover stored PII, booking fields, doc envelopes;
  L3 platform keys cover system-wide secrets, service tokens, infra creds; L4 TDE covers database files and filesystem volumes at rest.

**Deferred to ADR-001:** group-ratchet construction for multi-party live media.

## 5. Data classification

| Class            | Layer | Examples                                              |
| ---------------- | ----- | ----------------------------------------------------- |
| E2EE payload     | L1    | live media, session chat, confidential doc bodies     |
| Blinded PII      | L2    | booking identity fields under `o_7q2m` envelopes      |
| Operational      | L2    | slot inventory, hold state for `s_8d1e`, directories  |
| Platform secrets | L3    | service tokens, inter-service auth, infra credentials |
| At-rest blocks   | L4    | database files and volume blocks (compliance only)    |

Opt-in storage applies to L1 artifacts (recordings, transcripts, AI prompts, confidential docs) with owner-set scope and retention under L2 envelope once consented; L2 operational PII (bookings, directories) is stored by necessity under tenant keys, NOT by opt-in.

## 6. Blind-index usage

The platform operates on ciphertext plus blind indexes only, with
per-field-plus-purpose scoped tokens. Usage: exact-match lookup on one field
plus one purpose; every envelope records its `kid` and blind-index scope in a
cleartext header:

```json
{ "kid": "tenant/t_9f3k/org/o_7q2m/booking/v3", "blind": ["booking.slot.day"] }
```

Warnings: tokens leak frequency and access patterns; keep scope to one field plus one purpose, prefer high-cardinality fields, and never design token constructions here. Log-safe:
`kid` plus scope labels only; key bytes, wrapped DEKs, blind-index keys and
values, and plaintext PII never appear in logs, metrics, traces, or spans.
Construction lives in [crypto-layers §4](crypto-layers.md#4-blind-index--key-id-convention).

**Deferred to ADR-001:** blind-index construction for booking search.

## 7. Retention (PROVISIONAL)

PROVISIONAL — per-vertical defaults below; enforcement deferred to ADR-001.

| Vertical              | Booking records | Consented L1 artifacts | Notes                          |
| --------------------- | --------------- | ---------------------- | ------------------------------ |
| Tutors                | 12 months       | owner-set, max 6 mo    | scope `t_9f3k` / `o_7q2m`      |
| Recruiters            | 12 months       | owner-set, max 6 mo    | hiring-policy window applies   |
| Professional Coaches  | 24 months       | owner-set, max 12 mo   | extended engagement history    |
| Regulated Counselling | per regulation  | owner-set, min-need    | jurisdiction overrides default |

**Deferred to ADR-001:** retention enforcement and per-doc key scope.

## 8. Disclosure and consent across the lifecycle

Disclosure of session content only by the explicit consent of the authorized client as a per-artifact client-endpoint action; no platform, provider, or operations party holds a standing decryption right; no break-glass. Booking holds
no session content, so it discloses nothing. Live join records presence only.
After `ended`, upload of any recording, transcript, prompt, or doc under
`s_8d1e` requires its own receipt; retention follows §7. Guarantees and threats
live in [security](security.md); envelope discipline in
[crypto-layers §§3–4](crypto-layers.md#3-per-layer-details).

**Deferred to ADR-001:** multi-party consent, dispute, and revocation handling.
