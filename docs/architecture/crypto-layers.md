# Crypto layers

The platform stacks four independent crypto layers — client-side E2EE, tenant/org keys, platform keys, and TDE — so that a
compromise or a privileged insider at any one layer cannot peel the layers above it. This doc is the single authoritative
reference for that layering: what each layer protects, who holds its keys, the hard non-unwrap rule between layers, key
types with envelope discipline and rotation cadences, blind-index and key-ID conventions, and the self-hosted OSS mapping.

## Audience

- **security**: reviews layer separation, the non-unwrap rule, and cadences for audit and sign-off.
- **architect**: owns layer boundaries and approves exceptions or ADR-level changes.
- **research-lead**: triages crypto open questions and routes them to the E2EE/key-hierarchy ADR.
- **research-analyst**: gathers primitive and construction options as properties input for the ADR.
- **research-qa**: checks doc claims against sources and flags inconsistencies for review.
- **research-doc**: keeps this doc consistent with `read.txt`, tickets, and session logs.
- **backend-lead**: enforces envelope discipline and key scoping in service and storage design.
- **backend-dev**: implements tenant/org envelopes, blind indexes, and `kid` handling per this doc.
- **frontend-lead**: owns client-side E2EE flows and opt-in storage UX against the stated scope.
- **frontend-dev**: builds session encryption and consent-gated upload UI without touching raw key material.

## 1. Layer table

| Layer               | Protects                                         | Held by                               | Never sees                                                |
| ------------------- | ------------------------------------------------ | ------------------------------------- | --------------------------------------------------------- |
| L1 client-side E2EE | live session media, confidential doc bodies      | session endpoints (client + provider) | B1 platform/admin, backend, infra, other tenants          |
| L2 tenant/org keys  | stored PII, booking fields, doc envelopes        | tenant scope via Vault Transit        | platform operators, other tenants/orgs                    |
| L3 platform keys    | system-wide secrets, service tokens, infra creds | platform ops via OpenBao Transit (the KMS); sealed at rest with SOPS/age | tenants, app clients                                      |
| L4 TDE              | database files, filesystem volumes at rest       | host/storage subsystem                | plaintext rows (encrypted blocks only, never row content) |

## 2. Hard non-unwrap rule

A lower layer MUST NEVER unwrap a layer above it: L4 never yields L3 secrets, L3 never yields L2 DEKs or KEKs, and neither
ever yields L1 session keys. Decryption rights flow strictly top-down by endpoint ownership, never bottom-up by privilege.
Consequence: a B1 platform owner or admin holds at most the platform and TDE layers, so no single B1 admin can reach all
layers or reconstruct client content — there is no standing decryption right and no break-glass. Explicit consent is a
client-endpoint disclosure action, granted per artifact by its authorized owner — never a standing server key or an
admin unwrap.

## 3. Per-layer details

- **L1 client-side E2EE.** Ephemeral per-session keys, ratcheted per epoch; libsodium-style sealed/message boxes between
  endpoints. Session keys never leave endpoints and are never escrowed server-side.
- **L2 tenant/org keys.** TRK per tenant → per-purpose KEKs → DEKs per (org, purpose), with purposes fixed and few
  (identity, storage, audit, booking — `booking`, not `session`, is the L2 purpose; `session` belongs to L1 CRK
  derivation only). The TRK is a non-exportable Vault Transit key per tenant (`<slug>/keys/<slug>`, aes256-gcm96,
  tenant-lifetime, generated at onboarding by Core); per-purpose KEKs (`<slug>-<purpose>`, derived=true) wrap DEKs and
  never wrap data directly; DEKs encrypt data per (org, purpose) scope. Services request wrap, unwrap,
  and re-wrap by `kid` (`tenant/{tid}/kek/{purpose}/v{n}` for KEKs, `tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`
  for DEKs, full `kid` as Transit context) and never see TRK/KEK bytes, each service identity is authorized on the exact `kid` prefix of its
  tenant/org scope only, and Transit never decrypts or exports L1 session keys. Sensitive ceremonies (rotate, re-wrap,
  escrow-then-destroy) require dual-control approval (≥2 distinct approvers, escrow before destroy)
  and are audit-logged. Strict envelope discipline: the DEK encrypts data, the per-purpose KEK wraps
  the DEK, services handle wrapped DEKs only. Rotation at a lower layer never forces re-encryption of the layers above
  it: a TRK/KEK rotation re-wraps DEKs without touching ciphertext, while a DEK rotation re-encrypts only that DEK's
  org+purpose scope. Superseded `kid` versions stay decryptable until the rotation ceremony completes, then the old key
  material is retired. Cadence: TRK rotate on schedule/incident, destroy on tenant offboard only; per-purpose KEKs
  yearly plus on org offboard; DEKs rotate per purpose policy.
- **L3 platform keys.** Symmetric and signing keys for service tokens, infra credentials, and inter-service auth, sealed
  with SOPS/age. Cadence: roughly every 90 days, plus on personnel or host compromise.
- **L4 TDE.** Percona Server for PostgreSQL with pg_tde (production-ready TDE) plus LUKS/ZFS volume encryption for stolen-disk and compliance-at-rest coverage. Cadence: per
  compliance schedule, independent of all layers above.
- **Independent providers** ride the org key path under a disjoint type-tagged namespace, `org_id =
provider:{provider_id}`, so a solo provider gets the same envelope scoping as an org without a second key hierarchy
  and a provider ID can never collide with an org ID. Vault policy authorizes the exact `kid` prefix of that
  namespace, and provider offboard follows the same dual-control escrow-then-destroy ceremony as org offboard.

## 4. Blind index + key-ID convention

Stored PII stays opaque: the platform operates on ciphertext plus blind indexes only, with per-field scoped tokens so one
index never correlates across purposes. Blind indexes still leak frequency and access patterns, so tokens stay scoped to
one field plus one purpose, high-cardinality fields are preferred, and the ADR must weigh that leakage when picking the
construction. Key IDs are log-safe references, never material. The `tid`/`oid` segments are opaque random IDs
(e.g. `t_9f3k`, `o_7q2m`) — never human-readable slugs or names, which would let logs and headers correlate tenants,
orgs, and purposes:

```text
kid = tenant/{tid}/org/{oid}/{purpose}/v{n}
```

Every envelope records its `kid` and blind-index scope in cleartext headers:

```json
{ "kid": "tenant/t_9f3k/org/o_7q2m/booking/v3", "blind": ["booking.slot.day"] }
```

Log `kid` values freely for rotation tracking. Key bytes, wrapped DEKs, blind-index keys and values, and plaintext PII
never appear in logs, metrics, traces, or spans — `kid` plus scope labels only.

## 5. Self-hosted OSS mapping

Tenant KEKs live in non-exportable Vault Transit keys, authorized per exact `kid` prefix with dual-control ceremonies
and audit logging; platform secrets are sealed with SOPS/age; data volumes use LUKS/ZFS with Postgres TDE; clients use
libsodium-style boxes. Live sessions run over self-hosted mediasoup (SFU) with coturn; identity stays in Keycloak; service
traffic uses NATS with mTLS; crypto operations emit OpenTelemetry spans carrying `kid` plus scope labels only — never
key bytes, wrapped DEKs, blind-index keys/values, or plaintext PII.

## 6. Relation to `read.txt` principles

E2EE scope follows `read.txt`: E2EE covers live sessions and confidential docs, while stored PII is blinded at rest under
tenant/org keys and the platform sees opaque fields plus blind indexes only. Recordings, transcripts, and AI prompts
derived from a session are session content: they live on endpoints only unless the authorized owner gives per-artifact
explicit consent to hold them server-side, and any consented server-held artifact inherits the L2 envelope with
owner-set scope and retention. Opt-in storage applies to these L1 artifacts; L2 operational PII (bookings, directories)
is stored by necessity under tenant keys, not by opt-in. The AI path never pulls non-consented content: disclosure of
session content is a per-artifact client-endpoint action by explicit consent of the authorized client — never a standing
server key or admin unwrap — and no platform, provider, or operations party holds a standing decryption right.

## 7. Non-goals

TDE is compliance plus stolen-disk protection, NOT a privacy control: it says nothing about who may read a row once the
disk is unlocked. This doc pins no primitives — properties over algorithms (forward secrecy, authenticated envelopes,
scoped blind indexes); the ADR chooses constructions such as the AEAD or the group-ratchet design.

## 8. Open questions for the E2EE/key-hierarchy ADR

- Which AEAD and group-ratchet constructions meet the stated properties, and what migrates them later?
- Blind-index construction: deterministic tokens vs keyed hashes, and per-field scope for booking search?
- Per-doc key scope and opt-in storage shapes, including owner-set retention enforcement?
- Per-vertical retention and disclosure table feeding the explicit-consent flow?
- KEK custody and org offboard flow: who authorizes re-wrap vs destroy, and what is auditable?
- Vault Transit policy shape: exact-`kid`-prefix roles, dual-control ceremony tooling, and audit-log review?
- AI path: which service may pull which consented artifact, and how is non-consented content technically unreachable?
- Multi-party consent: whose consent discloses a two-party session artifact, and how are disputes or revocations handled?
- DEK cache discipline: where may unwrapped DEKs live, for how long, and what evicts them on rotation or offboard?

## 9. Handling classes — what may read this field

**Provenance, and the one rule this section breaks.** These three classes were decided by a **user
directive given in conversation on 2026-10-02**. No ticket exists for them, and one is **owed**. Every
other decision in this doc reached the page through a ticket (`:87`, `:101-106` and `:116-124` all
carry ticket or ADR homes); this one did not, and the record says so rather than inventing a number.
The key-material half of the same directive — that key material is not personal data, and that erasure
of data and destruction of keys are different operations — is recorded as an EOF delta on
`docs/adr/ADR-001-e2ee-key-hierarchy.md` dated the same day, appended there because that file is
append-only. This section is inserted after `:125` so that every existing line-number citation into
this file (60 measured 2026-10-02, highest target `:123`) still resolves to the line it named.

The classes are the operative answer to the gate question TKT-189 has been carrying unanswered:
"**GATE — what does 'personal data' mean here?**" (`docs/tickets/TKT-189-account-device-continuity.md:227`),
whose AC "**Scope ruled by the requester**" is still unchecked (`TKT-189:205`) and whose owner is
architect with security as acceptor (`TKT-189:6`).

### 9.1 The architecture does not classify "personal data"

Personal data is a **legal** term with a fixed meaning and fixed consequences — DSAR, lawful basis,
DPIA, breach notification. The platform already has an owner for those questions and it is not this
doc: `docs/research/compliance-readiness.md` (TKT-132, `done`) records DSAR tooling as **Absent** with
the note that the "append-only audit log structurally tensions erasure" (`:85`), a RoPA-equivalent as
**Absent**, to be "compile[d] from PII inventory + basis matrix + register" (`:89`), and DPIA as
**Absent** (`:90`); its requirement rows name the Art. 30 records of processing (`:24`) and the rights
and their clocks (`:26`). Those are legal artifacts. An architecture doc that asserts a field *is*
personal data would be making a legal conclusion with no standing, and the repo shows what that costs:

- `docs/architecture/b2-tenant-analytics.md:34` asserts the conclusion outright — "**Aggregates are not
  personal data.**"
- …and the same file has to walk it back at `:341`, because the assertion was the wrong axis: the rollup
  is "**not** a personal-data class (it holds no person), but the row MUST still be classified, or this
  becomes the only tenant table with no declared class".
- `docs/architecture/chat-messaging.md:946` shows the correct shape: read state "should be treated as
  personal data **in the privacy notice**" — the legal claim is carried by the notice, which is where
  product/legal put it, not by the schema doc.

So: the classes below classify **handling**; the privacy notice and the RoPA classify **legally**. A
handling class is not a privacy-notice determination, and a field's handling class is not evidence
about its legal status in either direction.

Rejected: "personal data" as this doc's classification axis (rejected: **no testable control attaches
to it**. Every class below has an assertion that can be written as a test and can fail — "no decrypt
path exists", "RLS denies cross-tenant", "consent state exists". "Personal data" yields no assertion
at all, so a field labelled with it carries no engineering consequence and cannot fail review).

### 9.2 Two earlier framings, rejected on the record

- **"Anything the client can view on their device."** Rejected: the axis is **capability-dependent**, so
  the classification of a field changes when a screen ships, and an unwritten screen classifies its data
  as not-personal. That makes the class a function of roadmap state. Concretely in this repo: booking
  CRUD and the saga are `draft` (`docs/tickets/TKT-188-booking-crud-saga.md:5`), so under a
  capability-dependent rule, no booking field has an owner-visible surface yet and the whole booking
  surface would classify as not-personal. The class of a field must be knowable at design time; this
  one is not knowable until a UI merges.
- **"Data owned by the client."** Rejected: **ownership is itself a legal conclusion**, and the wrong
  one. In a multi-tenant model the tenant organization is normally the controller and the individual is
  a data subject (`docs/adr/ADR-025-tenant-isolated-identity.md:35` is built on exactly that
  person-vs-tenant split), so "owned by the client" answers a question the platform cannot decide and
  that does not determine the crypto treatment. Right concept, wrong key: what determines treatment is
  **who must be able to read it**, which is what the three questions in §9.4 ask.

### 9.3 The three classes

Each class is defined by **required controls**, not by content, and each carries an assertion that can
be tested and can fail.

| Class          | Test — the assertion that can fail                                                     | Required controls                                                                                                          | Examples in this repo (cited)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| -------------- | ------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **1 — Opaque** | **No server decrypt path exists anywhere** — not in a service, not in a job, not in an admin tool | No server-side unwrap of any kind; server stores ciphertext plus a non-secret handle only; endpoint-side keys only                                                                    | Booking **content** under consumer/client keys — `ciphertext_lt` on the booking row (`docs/tickets/TKT-125-l1-client-root-key-booking-pii.md:106`, `:38`, `:42`; L1 keys in Postgres only, OpenBao reserved for L2/L3, `TKT-125:19`); confidential doc bodies, which this doc's `:25` places at L1 and ADR-001:16 repeats; session/message bodies; recordings before consent (endpoints only, `:101-102`)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| **2 — Tenant-private** | **RLS / schema isolation denies cross-tenant read, and no operator unwrap path exists**      | Per-tenant KEK the operator cannot use (`:26`, `:34`), schema-per-tenant plus RLS, no cross-tenant join, blind indexes scoped per field **and** per purpose (`:69-72`) | Booking **rows** — the schedule, state machine, and routing fields the server must read (`:26`, `:99-104`; ADR-001:20 excludes session metadata from E2EE because routing/billing/audit need it); directory; device registry; search index; analytics graph/rollup (an aggregate row is still a Class 2 row — `b2-tenant-analytics.md:341`); audit event metadata, which is a closed allowlist with a zero-PII scan (`docs/tickets/TKT-150-audit-emitter-wiring.md:59-64`); the `envelopes` index/metadata row that points at a Class 1 blob (`docs/adr/ADR-010-object-storage.md:83`)                                                                                                                                                                                                                                                                                                                                                     |
| **3 — Shared** | **Consent state exists, and visibility is per recipient**                                | Per-recipient wrapping plus an explicit, recorded consent state that gates distribution; no standing server or admin unwrap (`:34-37`) | Recordings shared with participants (consent-as-distribution-gating, `docs/adr/ADR-026-recording-key-hierarchy.md:143`; `consent_status` column per `:97` row 7; retention owner named as TKT-180 per `:83`); multi-party session artifacts — **OPEN**, per `:123` and ADR-026:144                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |

**The Class 3 boundary is drawn at per-recipient visibility, and today's recordings sit on the near
side of it.** ADR-026 §8 is explicit that consent gates *distribution*, not decryption: any participant
holding their `eph_priv` re-derives `recDEK` independently, so the server enforces who receives URLs
and whose wrapped rows are served, and does not cryptographically withhold the key from a key holder
(`ADR-026:143`). v1 is symmetric 1-1, so both sides hold byte-identical key material and Option B
(per-client POV) has no inter-party confidentiality at all (`ADR-026:145`). Therefore a v1 shared
recording satisfies Class 3's **consent-state** half and **fails** its **per-recipient-wrap** half; the
latter is owned by TKT-182 (group direction) and TKT-187 (Option B revisit), both `draft`
(`TKT-182:5`, `TKT-187:5`). Recording that is the point of naming the classes: the gap is now a
falsifiable statement about v1 instead of an adjective.

### 9.4 Decision procedure — three questions, asked of any field

1. **Must the server read it?** Yes → at minimum Class 2, and the answer is *necessity*, not choice.
   No → Class 1 or 3.
2. **May an operator read it?** No → Class 1 or Class 2, never Class 3's raw form. (Operator exclusion
   is asserted at `:26` and `:34`; its enforcement evidence is the RLS/dual-control work, not this doc.)
3. **Is it multi-party, with visibility that must differ per recipient?** Yes → Class 3, and consent
   state is part of the class, not an optional extra.

All three are knowable at design time from files that already exist, and none of them changes when a
screen ships. That is the whole reason this axis was chosen over the two rejected in §9.2.

### 9.5 Reconciliation with the L1/L2/L3 vocabulary in `:23-27`

The layer table and these classes are **two axes, not two names for one thing**, and they are mapped
here so they cannot drift:

| Class                     | Layer home                                                                                                                                  | Note                                                                                                                                                              |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 1 — Opaque                | **L1** for the content (`:25`), **L2** for whatever index or metadata row points at it                                                   | A Class 1 blob and its Class 2 index row are different fields with different controls. `ciphertext_lt` is L1; the booking row carrying it is L2. |
| 2 — Tenant-private        | **L2** (`:26`)                                                                                                                              | This is the direct correspondence, and the reason `:26`'s row is the taxonomy's home.                                                                              |
| 3 — Shared                | **L1** for the content, **L2** for the artifact metadata, index, and consent record                                                          | Consent state is Class 2 data about a Class 1/3 artifact.                                                                                                        |
| — (not a class)           | **L3** (`:27`) and **L4** (`:28`)                                                                                                            | L3 secrets and L4 at-rest blocks are **orthogonal** to this taxonomy, not outside it: they protect all three classes and are not person-linked fields. Classifying them here would be a category error. |

The brief mapping "L1 ≈ Class 1 + Class 3, L2 ≈ Class 2" is directionally right and is **not a
partition** — the classes cut across layers at field granularity, and every Class 1 or Class 3 artifact
has a Class 2 index row. The correction worth stating: L1/L2 answer *which keys*, the classes answer
*who may read it*; a field can be L1 for its bytes and L2 for its row, which is precisely the booking
case in §9.6.

**A second vocabulary already exists and is reconciled here, not replaced.**
`docs/architecture/tenancy-data.md:79-89` carries a five-row "Data classification" table
(`E2EE payload`/L1, `Blinded PII`/L2, `Operational`/L2, `Platform secrets`/L3, `At-rest blocks`/L4).
That table is keyed to **layer and mechanism**; this section is keyed to **required controls**. The
mapping: tenancy §5's `E2EE payload` row **splits** across Class 1 and Class 3 (it does not distinguish
single-recipient from per-recipient visibility, which is the distinction Class 3 exists to draw);
`Blinded PII` and `Operational` are both Class 2; `Platform secrets` and `At-rest blocks` are the
orthogonal L3/L4 pair above. Two consequences are owed to that file's owners and are **not** made here
(`tenancy-data.md:12` names architect for tenancy boundaries, `:15` names security for classification):

- a pointer from `tenancy-data.md` §5 to this section, and
- a note that §5's `Blinded PII` row covers booking identity fields at L2, while booking *content*
  ciphertext is L1 (`TKT-125:38`, `:42`) — the same §1-row ambiguity ADR-026 flagged and assigned to
  architect at `ADR-026:372`.

### 9.6 The `:26` line is correct, and this is what it means

`:26` assigns "stored PII, booking fields" to **L2**. That line is **not changed by this section**, and
it is now explained rather than merely tolerated. Booking data is two different fields with two
different treatments:

- **Booking rows are Class 2** because the server must read them. The state machine, slot inventory,
  hold/release, expiry, and the routing and billing fields the saga needs are server-read by necessity
  — `:99-104` already says this in prose ("L2 operational PII (bookings, directories) is stored by
  necessity under tenant keys, not by opt-in"), ADR-001:20 excludes session metadata from E2EE for the
  same reason, and the orchestration is server-side by design
  (`docs/adr/ADR-007-booking-scheduling-engine.md:194-196`).
- **Booking content is Class 1** because the client keys it: `tenant_{slug}.bookings.ciphertext_lt`
  holds consumer-encrypted PII (`TKT-125:106`), the booking leg is L1-client-side only and must not be
  routed to the L2 Transit `booking` purpose (`ADR-026:217` registry row 4), and L1 key material lives
  in Postgres only (`TKT-125:19`).

So `:26`'s "booking fields" is doing the work this section now names, and ADR-026's flagged conflict
(`ADR-026:372`, which names this file's `:11` architect ownership and asks for exactly this amendment)
is resolved **by the split, not by an edit to the table**: the row keeps L2 for the fields it means,
and the content it does not mean was never in that row.

### 9.7 Necessity and owner-set scope are the existing precedent, now explicit

`:99-106` is the precedent this section generalizes, and it is quoted rather than restated: E2EE covers
live sessions and confidential docs, stored PII is blinded at rest under tenant/org keys, and
recordings, transcripts, and AI prompts derived from a session "live on endpoints only unless the
authorized owner gives per-artifact explicit consent to hold them server-side, and any consented
server-held artifact inherits the L2 envelope with owner-set scope and retention" (`:101-103`). Two
rules are already there and are exactly the class boundaries:

- **necessity selects the layer** for server-read data (`:103-104`), which is question 1 of §9.4;
- **owner-set scope and retention** govern a consented artifact (`:103`), which is the Class 3
  control set — and the reason Class 3's assertion is *consent state exists* rather than *the server
  cannot read it*, since the server legitimately holds the envelope.

`docs/architecture/tenancy-data.md:89` states the same two rules for its own §5 table, and
`ADR-026:143` is the instance: consent gates distribution, not decryption.

### 9.8 §2's non-unwrap rule is untouched, and is not what these classes describe

`:32-33` — "A lower layer MUST NEVER unwrap a layer above it" — **holds unchanged**, and so does its
consequence at `:34-37` (no standing decryption right, no break-glass, consent is a per-artifact
client-endpoint action). The classes describe **handling obligations on fields**; §2 describes **key
custody between layers**. They do not conflict and neither relaxes the other. Concretely: Class 2's
"operator cannot read it" is a statement about *field* access, satisfied by per-tenant KEKs and RLS
(`:26`, `:45-49`) — it is not a claim that a lower layer was granted an unwrap, which `:32-33` forbids
outright. A class assignment never authorizes a new unwrap path; if implementing a class seems to
require one, the implementation is wrong, not the rule.

Note also `:110-111` (§7): TDE "says nothing about who may read a row once the disk is unlocked" —
which is the same reason L4 is orthogonal above. An at-rest block is not a handling class.

### 9.9 What this answers in §8, and what stays OPEN

`:118` asks: "Per-doc key scope and opt-in storage shapes, including owner-set retention enforcement?"
**Answered in part.** In class terms:

- **Doc body = Class 1.** It is confidential content the server must not read; `:25` and ADR-001:16
  already place it at L1, and the object-store layout stores it as `docs/{tid}/{eid}`, "L1 E2EE,
  consent-required" (`ADR-010:33`, `:144`). The assertion is "no server decrypt path exists" — nothing
  in the repo creates one, and no ticket would be permitted to.
- **Doc index and metadata = Class 2.** The envelope row that names the object, its `purpose`, and its
  `kid` (`ADR-010:83`, and this doc's `kid` + blind-index header convention at `:76-84`) is
  server-read by necessity and tenant-private. It is not covered by the body, and it is where a
  cross-tenant leak would actually occur.
- **Retention is owner-set**, and enforcement is the open half: `ADR-010:33` and `:144` record
  "**No automatic TTL**" for confidential documents, so the owner-set window exists as a decision
  (`:103`, `tenancy-data.md:89`, `:113-118`) with **no executor**.

**What remains open, stated as open:** (a) the per-doc **key scope** mechanism — whether a doc gets its
own DEK, a per-(org, purpose) DEK as `:43-49` describes, or a per-doc key distinct from both — is a
construction choice, not a class question, and `tenancy-data.md:120` defers the identical item
("retention enforcement and per-doc key scope") to ADR-001 without answering it; (b) the **retention
enforcer** for consented artifacts is TKT-180 for recordings (`ADR-026:83`, `:185`) and TKT-146 for
bookings, and no equivalent executor is named for docs. Both are recorded here as owed, and
**neither is closed by this section**. `:118` stays in the open-questions list; this subsection is its
partial answer, not its removal.

### 9.10 Scope of this section

- **It asserts no legal status** for any field (§9.1). The RoPA and privacy notice carry that.
- **It changes no pinned value, no construction, and no key scope.** The AEAD, ratchet, and blind-index
  choices stay open at `:116-117`; multi-party consent stays open at `:123`.
- **It edits nothing above `:125`.** Every existing line keeps its number and its text; the classes
  reconcile to the table at `:23-27` rather than replacing it.
- **Owed and not done here:** the `tenancy-data.md` §5 pointer (§9.5), a ticket for this section, the
  ADR-001 delta's acceptor call, and the "may a user hide booking existence from the server" product
  question — that one is **not** answerable in class terms. Hiding a booking's existence would make
  the booking row itself Class 1, which collides with server-side saga orchestration
  (`ADR-007:194-196`), availability and hold enforcement, payments, and the audit emitters
  (`TKT-150:59-64`). It is a product decision about what the platform may know, it has **no home
  ticket**, and no file in `docs/` currently asks it. It is named here so it is not lost, and it is
  deliberately left unruled.
- **Evidence-status disclosure, appended after the two commits that introduced this section.**
  Four sources cited above are **untracked** in the working tree as of 2026-10-02, so they are not
  committed state and can change or vanish without any reviewed diff:
  `docs/research/compliance-readiness.md` (§9.1, and the legal-owner argument rests on it),
  `docs/architecture/b2-tenant-analytics.md` (§9.1's drift example, §9.3 and §9.5's analytics row),
  `docs/tickets/TKT-132-compliance-readiness-research.md` (§9.1), and
  `docs/tickets/TKT-189-account-device-continuity.md` (the GATE quote at `:139`). Every claim is true
  of the tree as read, and the conclusions do not depend on the untracked files alone — `:25-27`,
  `:32-33`, `:99-106`, ADR-001, ADR-010, ADR-025, ADR-026, and `tenancy-data.md` are all tracked — but
  the disclosure is recorded rather than left implicit, following the same rule
  `docs/architecture/content-moderation.md:8` states ("A governance control that lives in an
  uncommitted file is not a control") and ADR-026 R8 applies to its own evidence. **Owed:** tracking
  those four files, or re-citing them from tracked homes. Owner: PM, with the ticket owed above.

---

_Last updated: 2026-10-02_
