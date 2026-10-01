# Account & Device Continuity — Architecture

> **Scope.** A design/spec document: design only, and it may hold broad concepts and scope. It
> carries no status and no acceptance gate, and its existing authorizes nothing — anything binding
> on implementation comes from an ADR or a ticket.
>
> **Runtime:** G (Go core) for session + key authority; clients for presentation and local custody.
> No new runtime.
>
> **Crossrefs:** `adr/ADR-025-tenant-isolated-identity.md` (§2 observational unlinkability, §4 tenant-channel
> login, §6 anchor doctrine, §8 no cross-tenant correlator), `adr/ADR-017-auth-constructions.md` (§0 Core is
> sole JWT authority, §3 refresh rotation + reuse detection, §6 passkey posture), `adr/ADR-026-recording-key-hierarchy.md`
> (§2 collapsed hierarchy, §6 label registry, §8 already-distributed bytes), `adr/ADR-023-valkey-service-cache.md`
> (session-store preconditions), `adr/ADR-004-rbac-rls.md` (§3.1 schema-is-the-boundary),
> `architecture/crypto-layers.md` (L1–L4), `architecture/key-hierarchy-auth.md` (rootKEK scope),
> `architecture/chat-messaging.md` (§256 cursor sync precedent, R5b/R6/R11 device model),
> `migration-policy.md` (§1 Go-first chain), `tenancy-data.md` (§5 classification).

---

## 0. The premise this corrects

The request was "account and device sync — log in and access your personal data from any device."
Reconnaissance established that **the literal request is already ~80% satisfied, and that "sync" is a
misnomer for what is missing.**

| Claim | Finding |
| ----- | ------- |
| A session obtained on device A works on device B | **Yes, already.** The Core JWT is a pure self-contained bearer credential. `Claims` is `sub, tenant_id, roles, aud, iss, exp, iat, kid` — **no `jti`, no `sid`, no `cnf`, no `amr`, no device** (`apps/core/internal/authz/claims.go:28-68`, `:75-84`). Validation is signature/`iss`/`aud`/`exp` plus a denylist keyed on `SHA-256(raw token)` (`apps/core/internal/server/middleware.go:194-355`). No session, device, IP, or user-agent lookup exists. Pinned by `TestExchangeAssertionEchoIsIdempotent` (`apps/core/internal/server/auth_validate_test.go:65-81`): the same JWT twice yields byte-identical echoes, contract stated as *"verification consumes nothing."* |
| There is client state to synchronize | **No.** `apps/web` holds no persistent personal-data state: no IndexedDB, no Cache API, no service worker, no PWA, no offline queue, no drafts, no query cache (TanStack Query/Zustand/SWR are not installed — `rg 'react-query\|zustand\|"swr"' bun.lock package-lock.json` → 0 matches). The whole inventory is: JWT in a JS module var (`apps/web/src/lib/token-store.ts:1-11`), the `HttpOnly` cookie, two `sessionStorage` uses that are **B2 tenant-onboarding, not consumer data** (`apps/web/src/lib/tenant-journey/wizard-state.ts:22-31`, `bootstrap-credential.ts:19-28`), and `next-themes`' `localStorage` **theme** — a device preference that *should stay per-device*. |
| There is a device entity | **No.** `rg -i 'device' apps/core --glob '*.go'` → **0 hits**. The enrollment unit is an identity per `(person, tenant)` (`apps/core/internal/authz/enrollment.go:17-30`); `EnrollmentRequest` carries no device id and the header pins that absence (`:39-43`). `TenantIdent` has `UNIQUE(user_id)` (`apps/core/internal/models/tenant_identity.go:83-86`), so "second device as second credential" is not representable. |

**Consequence: there is no reconciliation problem.** No CRDT, no vector clock, no last-write-wins
window. A sync engine would solve a non-problem and would contradict TKT-168 (`:52` offline replay is a
non-goal; `:66` no IndexedDB/persistence; `:96` rejected persisted query state as creating "token/PII
and retention questions").

**What is actually missing is four things, and they are unrelated to each other:**

| # | Problem | State |
| - | ------- | ----- |
| **A** | **Session lifecycle** — safe lifetimes, revocation, rotation | Works but unsafe (§1) |
| **B** | **Device/session inventory** — enumerate, kill one, kill all | Absent (§2) |
| **C** | **E2EE key portability** — a new device reads existing L1 data | Designed in ADR-026, unbuilt, **broken** (§4) |
| **D** | **Cross-tenant workspace container** (mobile) | Needs an ADR-025 ruling (§3) |

Also: **there is no consumer-data endpoint at all.** No bookings handler, no `GET /bookings`, no
dashboard aggregate (`rg -i 'booking' apps/core/internal/server/*.go` → 0 hits). The consumer's entire
persistent footprint is four entity concepts (profile, bookings, sessions, consent) plus per-tenant
identity, and **none has an HTTP surface yet**. A device that can log in has nothing to sync *to*.

---

## 1. D1 — Session lifecycle. **RULED: rotation-gated, denylist-hybrid enforcement.**

### 1.1 Today's shape

| Property | Value | Evidence |
| -------- | ----- | -------- |
| Access token | JWT, HS256 (`RS256` reachable), self-contained | `claims.go:229-338`, `:401`, `:437-448` |
| Access TTL | `InterimAccessTTL = time.Hour` | `mint.go:42`, wired `server.go:447` |
| Refresh | **verify-and-echo — no rotation, no lifetime extension** | `auth_grpc.go:83-97,155-204` |
| Revocation primitive | `authz.Denylist`, `map[tokenFingerprint]expiryUnix` | `mint.go:553-633` |
| Revocation durability | **process-local in-memory, not replicated, lost on restart** | `server.go:455`, `server.go:732` |
| Revocation callers | **zero** — `authRevoke` has no call site | `apps/web/src/lib/auth/api.ts:255-261` |
| Logout | client cookie clear, **calls no backend** | `auth.controller.ts:173-190`, pinned `TKT-070:162` |

**Two incidental findings.** (i) `InterimAccessTTL` is hardcoded with **no env override** at
`server.go:447`, contradicting the comment at `mint.go:44-47` claiming production wiring reads every
value from the environment. (ii) A "Remember me" checkbox is rendered with no `onChange`/state
(`apps/web/src/app/auth/login/page.tsx:289-290`) and `establishServerSession` always uses the token
TTL — so the affordance exists and does nothing.

### 1.2 The theft-window trap, stated because it governs the TTL choice

A stolen bearer token is replayed verbatim. Nothing binds it to a device, and because verification
consumes nothing there is **no reuse signal**. The 1-hour TTL is the *only* mitigation and it is
accidental, not designed.

> **The pressure to raise the TTL for UX is directly a widening of the theft window, with no
> compensating control in existence.** Any lifetime decision under §1 must treat access TTL as the
> **propagation bound** for every compromise response in this design — session revocation included
> (§2.3). Shortening it serves theft response and logout equally; lengthening it degrades both.

### 1.3 Decision: denylist-hybrid, not per-request session check

Two candidate enforcement models for a now-stateful session:

| Model | Mechanism | Cost |
| ----- | --------- | ---- |
| **Per-request session check** | JWT validates, then a `session_id` lookup: live? unrevoked? | A store read on **every** request, and Core's auth path gains a hard availability dependency on that store. A cache outage becomes an auth outage. |
| **Denylist-hybrid (RULED)** | JWT stays self-contained. Revocation writes a marker; validation adds one check: *is this session revoked?* | Only **revoked** sessions cost a lookup. The common path stays stateless. |

**RULED: denylist-hybrid.** Reasoning: it preserves the pinned statelessness of the common path
(`auth_validate_test.go:65-81` deliberately asserts it), it reuses `authz.Denylist` rather than
inventing a store, and it makes the propagation bound **explicit and documented** rather than
incidental. It also keeps auth availability independent of Valkey availability for the 99% case.

**Rejected:** per-request session check — the availability coupling is a worse trade than a
one-request residual window, given §1.2 makes the window explicit and bounded. **Rejected:** staying
stateless with no revocation — that is today, and it means no remote logout exists at all.

### 1.4 The claim profile must gain `sid` — a required amendment

The denylist is keyed on `SHA-256(raw token)`, so revoking "device B" requires knowing every token
issued to it. Under rotation each refresh mints a new access token, so the token set is unbounded.

**Therefore the access token must carry a `sid`, and the denylist must key on `sid`.** The current
`Claims` struct has **no `sid` field and no `JTI` field at all** (`claims.go:28-68`, `:75-84`), and the
profile is described as frozen **v1**.

> **Required: the frozen claim profile gains `sid`.** This is a change to an accepted ADR's artifact
> (`ADR-017` §0/§3) and is the ADR-017 owner's to make, not this document's. It is recorded here
> because §2 cannot be built without it.

### 1.5 The gate: refresh rotation is ratified, unbuilt, and unowned

`ADR-017:49` **already ratifies** refresh rotation with reuse detection revoking the chain, `jti`
single-use on refresh, sender binding fail-closed, and TTL-bound denylist. The day-one AC
`TestRefreshReuseRevokesChain` is named at `TKT-070:468` and **does not exist**
(`rg 'TestRefreshReuse' apps/` → 0 hits). TKT-161 explicitly places "Refresh-token work" out of scope
(`:27`).

> **Rotation is the hard dependency for A, B, and D.** Reason: a session you can kill is only
> meaningful if the thing that mints fresh tokens is also revocable. Today `/refresh` mints nothing, so
> **there is no chain to kill** — which is precisely why §2 is blocked rather than merely unfinished.

**Every ADR-017 lifetime is `OPEN`.** None may be assumed. The `caching.md:23` figures (15 min / 24 h)
contradict the 1 h in code and must be reconciled before §1.3's propagation bound can be stated.

---

## 2. D2 — Device & session inventory, and remote logout

### 2.1 The shape is already ruled

`TKT-114:58` is a **decision, not an open question**: sessions become first-class rows; device
metadata is **informational-only — "UA/IP as hints, never security-bound"**; refresh token bound to
session id; per-device revoke **and** revoke-all both required with different triggers; `sub` unchanged
("sessions multiply, subjects don't"). It rejects device fingerprints as security binding
("unstable, spoofable"), rejects one shared session across devices, and **rejects shipping multi-device
before refresh rotation**.

This document adopts that shape unchanged and supplies the parts the ticket did not.

### 2.2 Decision: a new tenant table, and it cannot be called `sessions`

`tenant_template.sessions` is **already taken** — it is a *tutoring* session (lobby/live/ended, with
`provider_id`/`consumer_id`/`consent_receipt`, `apps/core/internal/models/tenant.go:81-95`). Naming
collision is a real hazard, not a style point.

`auth_sessions` in `tenant_{id}`, one row per `(sub, session_id)`:

- `session_id` — the `sid` claim (§1.4); PK component
- `sub` — tenant-local only; **never a global `sub`** (`ADR-025:87-89`)
- `refresh_family_id` — the rotation chain this session belongs to; reuse detection revokes the family
- `created_at`, `last_seen_at`, `expires_at`, `revoked_at`, `revoke_reason`
- `user_agent` — **informational only.** No fingerprint, no device id, no stable hardware binding
- `last_ip` — **informational only**, and see §2.6 before storing it
- **No `tenant_id` column** — `models_test.go:72` `TestTenantTableHasNoTenantIDColumn` is a hard
  structural test. The schema **is** the boundary (`ADR-004` §3.1)

`UNIQUE (sub, refresh_family_id)` so a family resolves to one live session. Index on
`(sub, revoked_at)` for the kill-one/kill-all paths, and on `(expires_at)` for reconciliation.

### 2.3 Decision: what "remote logout" does and does not do

**Does:** denies the device's next request (denylist hit on `sid`); prevents it minting any further
access token (its refresh family is revoked); survives Core restart (durable store).

**Does not:** recall an access token already copied and still within its TTL. Residual exposure =
**one access TTL**, per §1.2. This is the same bound as the `kid`-compromise propagation bound
`ADR-017:49` already ratifies.

> **Copy rule (D-O2):** the UI may say a session was signed out. It may **not** say the device is
> "now safe" or "no longer has access" — that is false for up to one access TTL and the substrate
> cannot substantiate it.

### 2.4 Store: durable, replicated, Core-written only

Per `ADR-023:53-60` a session store is deferred behind three preconditions, **none met**:

1. A server-side session-store decision must exist. **This document proposes Valkey**, consistent with
   `ADR-023`, on the grounds that the data is TTL-bound, high-churn, and derivable from the durable
   row — i.e. a cache with a durable backing, never the system of record.
2. A **named Core-side writer** plus a `session.*` NATS subject. **Gateway-initiated revoke stays
   forbidden** (`TKT-070:162`) — the gateway is extract-only and must not become an authorization
   actor (`apps/gateway/src/tenant-journey/jwt-hook.ts:27-42`).
3. TTL reconciliation (§1.5).

**Replication is mandatory, not optional.** The current denylist is per-process (`server.go:455`), so
with two Core replicas a revoke can be missed. Remote logout that works on one replica and not the
other is worse than absent — it is a false assurance.

### 2.5 AuthZ matrix

Per-tenant throughout (§3.2 forbids aggregation).

| Caller | Target | Outcome |
| ------ | ------ | ------- |
| **`sub` itself** | own session | `200` list / revoke — it is their own data |
| **`org:admin`**, own org | **revoke-all** | `200` — a blunt action against their own tenancy. No enumeration returned |
| **`org:admin`**, own org | **per-device list / kill one** | **`403 role-denied`** |
| `provider` / `consumer` | any other `sub` | `403 not-owning-party` |
| **`platform:admin`** | any | **`403 platform-read-only`** — no break-glass (see §2.6) |
| unauthenticated | any | `401`, **no** denial audit (`NT-R7`) |

**Two of those rows are deliberate and need their reasoning stated, because both diverge from
precedent.**

**`org:admin` may revoke-all but not enumerate.** This mirrors `AuthorizeReasonRead`'s split (org
scope grants domain access; the sensitive field stays narrow) and, more directly, the ruling that an
**admin-enumerable list is a re-identification surface with no product need** — the same reasoning
that denied `org:admin` a rater list in `rating-and-reviews.md` §6.2. A session list carries
user-agent, last-IP, and last-seen: it is *observation of a person*, not just a control surface.
Revoke-all is permitted precisely because it returns nothing and reveals nothing.

**`platform:admin` is denied outright — no break-glass.** Reasoning, and this is where the requester's
domain correction settles it: **impersonation-support is a B2 function. B1/ops do not interact with end
users.** A B1-triggered session kill has no legitimate workflow behind it — there is no support
relationship for it to serve — so a platform-side capability to act on a tenant-local identity's
sessions would exist only to bypass the tenant boundary `ADR-025` draws. This aligns with
`rating-and-reviews.md` §6.3, which denies `platform:admin` on per-subject reads for the same reason:
B1's mandate is administrative and does not extend to per-subject action. If an emergency
break-glass is ever wanted it is a **separate** decision with its own audit requirements and must not
arrive as a side effect of this design.

**Note on `ADR-025:75`:** B1 anchor access can already map email→tenancies, recorded there as a named
trust assumption of the operator role. That is *observability*, not *action*; it does not license a
kill surface, and this design does not widen it.

### 2.6 `last_ip` is optional and should be treated as a data-class decision

IP is personal data in a way UA is not. `TKT-165` (fraud-IP velocity, `draft`) exists as a *query-path
signal* and **MUST NOT** be used to deny a review write. Consistent with that posture: `last_ip` is
stored for display only, never a security binding, and its retention is a `tenancy-data.md` §5
classification decision. **Recommendation: store it or not, but if stored, give it a shorter retention
than the session row.**

### 2.7 Go-first checklist — one atomic commit or the gates fail

Mirrors `rating-and-reviews.md` §5.5, which is the house precedent and exists because each item has
previously been missed.

1. `internal/models/auth_session.go` — the Bun model
2. Register in `TenantModels()` (`tenant.go:176-192`)
3. `AuthSessionChecks` / `AuthSessionIndexes` + append into `tenantExtraChecks()` / `tenantExtraIndexes()` (`tenant.go:371-380`)
4. `migrations/0000NN_auth_session_ddl.{up,down}.sql` — CHECKs and `CREATE INDEX` lines **verbatim from the Go single source**, per the `recording_consent_test.go:265-278` pattern
5. **`internal/provision/tenant_tables_test.go:214-221`** — the hardcoded migration **file-name** list
6. **`internal/provision/postgres_step_integration_test.go:33`** — the hardcoded **table** list
7. **`docs/architecture/schema-erd.md`** — same commit, enforced by `migration-policy.md` §1
8. No `tenant_id` — `models_test.go:72`
9. **`tenancy-data.md` §5 classification** — a session row is *an observation record about an identified person, held so a person can end access*, not L1 and not anonymous
10. **`docs/architecture/table-schemas.md`** — transcribed from the migration, not from this document
11. **A model≡SQL verbatim test** asserting every CHECK expr and index definition appears in the migration — *a sentence in a design doc is not enforcement*

---

## 3. D3 — Cross-tenant workspace container (mobile). **PROPOSED; needs an ADR-025 ruling.**

### 3.1 What is being asked for

One mobile app, N workspaces, a switcher, so a user does not run N installed apps. Per §0 this is the
only part of the request that requires **amending an accepted ADR** rather than implementing one.

### 3.2 The constraint, and the precedent that makes it arguable

`ADR-025:35` (verbatim): *"A human holding tenancies in N tenants cannot observe any linkage between
them. Credentials, sessions, and recovery are per tenant. No surface — login, signup, password reset,
error messages, emails, tenant switcher — reveals that the same human holds another tenancy."*
Reinforced at `:104` ("no shared session spanning C-side tenancies") and `:85` ("no persisted or logged
cross-tenant correlator").

**The argument that it is permissible, in three parts:**

1. **The enumerated surfaces are platform-rendered.** Every surface named at `:35`/`:115` is something
   the platform draws or sends. A list in the app's own storage is not a platform surface: there is no
   endpoint for it, no enumeration, no log, and the platform never receives it. `ADR-025:85` forbids a
   **persisted** cross-tenant correlator; a client-local one is not persisted *by the platform*.
2. **`ADR-025:47` is a direct in-ADR precedent for the same principle** (verbatim): *"Password reuse
   across a human's tenancies remains their behavior, not structure: identical passwords weaken
   containment by choice, and the server cannot warn without building the shared-password oracle
   linkage forbids (UX nudge permitted, enforcement forbidden)."* A per-human secret reused across a
   human's own tenancies is **permitted**, and the platform's duty is to not build the oracle — not to
   prevent the human. A workspace list is the same class: **the human's behavior, not platform
   structure.**
3. **Co-residency is not spanning.** `ADR-025:104` forbids a session *spanning* tenancies. N sessions
   with exactly one active is not spanning. `TKT-114:58` independently rejects *one session shared across
   devices* — a different axis, and it does not bite here.

**None of this is a ruling.** `:35` names "tenant switcher" explicitly, and this document does not have
the standing to wave that through on an interpretation. It requires an ADR-025 amendment with a
**named security acceptor** — the same treatment `rating-and-reviews.md` §6.3 received for its
`platform:admin` tightening.

### 3.3 Decision: client-local sealed profiles

```
device
 └─ workspace profile (N, opaque, client-only)
     ├─ tid / slug           — routing only
     ├─ per-tenant token     — one active at a time
     ├─ wrapped_crk blob     — opaque, sealed under a profile key
     └─ display metadata     — local, never synced
```

**Normative rules — each is load-bearing:**

- **N1.** No endpoint anywhere returns a workspace list, a workspace count, or a cross-tenant
  device/session count.
- **N2.** Every request is single-tenant. One active token at a time.
- **N3.** The server never receives the profile list, the workspace count, or any root account
  identifier.
- **N4.** Adding a workspace = a **normal per-tenant login through the tenant channel**
  (`ADR-025:§4`, `ADR-025:47` — C-side login starts at the tenant, never a global email lookup), then
  the profile is sealed locally. The platform sees an ordinary enrollment.
- **N5.** A profile's key material is sealed under a key derived from the human root secret (§4.1). A
  lost device without that secret yields **sealed blobs, not keys**.
- **N6.** Revocation is per-tenant (§2.5). The app may not aggregate, count, or summarize across
  workspaces — including "you have 3 devices" in aggregate form.

### 3.4 The costs, stated rather than absorbed

1. **Blast-radius multiplication.** One human root secret spans N tenants' `KEK_identity` rows.
   Compromise of that secret — or of the recovery key — exposes the L1 data of **every** tenancy that
   human is enrolled in. Today that is theoretical because people effectively live in one tenancy; a
   switcher makes it the normal case. This is the price of not running N apps and it belongs in the
   ADR as an accepted cost.
2. **Revocation becomes N operations.** "Remove my phone" is one action per workspace, and **N6**
   forbids the app from showing the user that count. Expect support load.
3. **N×M for any future sync.** The house pattern is per-device `last_seen_seq` cursor catch-up
   (`chat-messaging.md:256`). Under workspace profiles that is per-`(workspace, device)` = **N×M
   cursors**. Deferred (§6) but named now so the model is not chosen blind.
4. **Mobile reverses a deliberate web decision.** `apps/web/src/lib/crk/handoff.ts:105-111` and
   `TKT-125:217` keep CRK material **memory-only** — *"never persisted… at-rest exposure with no
   transport to justify it."* Persistent sealed profiles **invert that ruling** and require a real
   argument (§5).

---

## 4. D4 — E2EE key portability

### 4.1 D4a — `rootKEK` scope. **PROPOSED RULING: per-human.**

**The problem.** `rootKEK` is described as *"account-scoped"* in `key-hierarchy-auth.md:21,53,253`, in
`ADR-026:24`, and in `TKT-181:43`. But **`rg -i '\baccount\b' ADR-025` → 0 hits.** ADR-025 deleted the
account concept — `:10` names what it replaced (*"one `public.users` row, one credential, one `sub`, N
membership rows"*) and `:75` demotes `public.users` to *"a routing table for tenant-scoped identity,
holding only `{email_lookup, encrypted_email}`."*

**"Account-scoped" is therefore a vestigial pre-ADR-025 term denoting a thing that no longer exists.**
It is ambiguous between two readings with opposite consequences:

| Reading | Meaning | Consequence |
| ------- | ------- | ----------- |
| **(a) per-human** | one secret spans all that person's tenancies | §3 works as designed; compromise exposes all N tenancies' L1 data |
| **(b) per-(person,tenant)**, loosely worded | each tenant's own `rootKEK` | no cross-tenant span; §3 needs N independent unlocks; **the feature does not work this way** |

**Per-human is the better-supported reading:** TKT-125:27 withdrew "account-scoped" from the **CRK**
precisely because the CRK must be per-tenant, which implies the surviving wording on `rootKEK` was
meant to be the broader scope. `ADR-026:56` also describes the recovery path as unwrapping *"per
tenancy"* under one root.

**Proposed ruling wording, for the ADR-025 amendment:**

> `rootKEK` scope is **per-human**, not per-tenant. The human is the *unlock principal*; the tenancy is
> the *data principal*. `rootKEK` is client-held, never transmitted, and is therefore not a
> platform-held correlator under `ADR-025:85`. Blast-radius consequence **accepted**: compromise of one
> human's root secret, or of their recovery key, exposes the L1 data of every tenancy that human is
> enrolled in.

**This is not a terminology nit — two accepted artifacts already depend on it.** `ADR-026:219` and
`TKT-181:43` chose the identity leg as **WRAP, not KDF**, and gave the reason verbatim: *"wrap
satisfies §1 forbidden-reuse structurally (fresh random per enrollment) where KDF would need tenant-bound
info over account-scoped `rootKEK`."* **If (b) is correct, that argument is void** — a KDF over a
per-tenant `rootKEK` with tenant-bound info would have been available, which is exactly what they
recorded as unavailable. The answer may still be WRAP; the *justification* would be unsound in a
byte-tested decision (vector W1).

### 4.2 D4b — the device-add ceremony. **RULED: unwrap-or-mint, never mint-only.**

**The defect, stated as the highest-severity finding in this document.**
`apps/web/src/lib/crk/ceremony.ts:559-560`:

```ts
const crk = backend.random32();
const kekIdentity = backend.random32();
```

The ceremony **mints a fresh CRK on every run.** There is no unwrap call site in production code
(`aeadOpen` appears only in spec files). Against the single-column `tenant_{id}.users.wrapped_crk`
(`apps/core/migrations/000025_tenant_identity.up.sql:78-83`, which has **no writer**), a second device
running the ceremony produces a *different* CRK and **overwrites the one row** — orphaning every
`wrapped_srk_p`, `wrapped_eph_priv_p`, and recording derived from the old CRK.

> **This is irreversible data loss, reachable today, independent of this feature.** It should be tracked
> as its own patch item and **not** sequenced behind §3's ADR ruling. It is a landmine that any
> multi-device work steps directly on.

**Decision: the ceremony becomes two-branch, and the schema does not change.**

```
if wrapped_crk exists for (tid, sub):
    unwrap → re-derive KEK_identity → adopt the existing CRK      # device-add path
else:
    mint fresh CRK + KEK_identity → wrap → persist                 # first-enrollment path
```

**One CRK per identity row is preserved** (`ADR-026:91`, one wrap per `KEK_identity`), and
`ADR-026:116`'s "one-wrap property is an opportunity, not a licence" is respected because rotation
re-wraps under the same `KEK_identity` (`TKT-181:43` recommends REUSE). The fix is in the ceremony's
control flow, not the table — which is the smallest change that removes the hazard.

**Required negative test:** a second enrollment for an identity that already has a `wrapped_crk`
**preserves the original CRK byte-for-byte** and does not create a second row.

### 4.3 D4c — the other three blockers

| Blocker | Evidence | State |
| ------- | -------- | ----- |
| **Unlock primitive unpinned** — OPAQUE-export → `rootKEK` throws `CRK_ROOTKEK_UNPINNED`; the wrap purpose token throws `CRK_WRAP_PURPOSE_UNPINNED`; the production hook re-throws every run | `ceremony.ts:433-447`, `:453-485`, `:635-636` | **Orphaned** — owned by TKT-181, which is `done`. TKT-181:43 must be reopened or the residual re-homed |
| **Mandated salts have no column** — `ADR-026:103` requires stored random-32B salts and bans the only implementable substitute (bare `HKDF(CRK,"label")`), but §5 rows 2/3/7 (`:89,90,94`) declare no salt column | logged as `SEC-5 + DATA-1`, `docs/sessions/2026-09-26.md:67`: *"Second device cannot re-derive srkKEK_p → cross-device recovery is broken by construction"* | Unowned. **A sync feature cannot paper over this** |
| **No `sign_kid` trust anchor for a new device** — the pin is TOFU-permanent with no out-of-band check and no revocation; a device that has never met the peer has nothing to verify against | `ADR-026:98,110,111`; TKT-186 `draft` | TKT-186 owns it, `draft` |

**Additionally unowned: the recovery key.** `key-hierarchy-auth.md:151-155`, `:169-177` describe the
24-word device-loss path as *"New device: enter recovery key → unwraps `rootKEK` → account restored."*
It has **zero code references and no ticket**. `ADR-025:119` defers per-tenant recovery kits as OPEN.
It is the only designed device-loss path and it is unowned.

**And one open ruling:** is a **login-time OPAQUE `exportKey`** sanctioned for re-unwrapping `rootKEK`
on a new device? `TKT-114:58` asserts it is *"stable per user across devices by design… good for E2EE
recovery, not a device secret"*; the library returns it from `finishLogin`; but the app destructures
only `finishLoginRequest` (`login/page.tsx:120`) and **no ADR or ticket states this is a permitted
unlock path.** It is the cheapest available unlock primitive and it needs a ruling.

**The unavoidable trade, stated once and plainly:** the escrow that lets a second device read existing
data is the same escrow that bounds forward secrecy to *"ephemeral-key compromise only, while escrow is
retained"* (`ADR-026:81`) and makes already-distributed bytes permanently unrevocable
(`ADR-026:82`, `ADR-001:172`). **Every device added is one more holder the system can never un-grant.**

---

## 5. D5 — Client custody on mobile

**Decision: store the wrapped profiles; re-derive `rootKEK`; do not store `rootKEK`.**

Because `rootKEK` is password-derived (OPAQUE `exportKey`) it can be **re-derived on demand** rather
than persisted. At rest the device then holds: sealed (ciphertext) profile blobs, the wrapped CRKs
inside them, and the user's credential in the platform keystore. **No long-term key is at rest in
plaintext-equivalent form** — which is a stronger posture than the web client's in-memory-only rule and
is available *because* mobile needs persistence at all.

**Preconditions before this ships:**

1. Profiles sealed under a key derived from `rootKEK`, with an explicit AEAD and AAD binding
   `LP(tenant) || LP(sub) || LP("workspace-profile")` — a profile blob must not open under another
   tenant's context.
2. Keystore/Keychain custody for the credential; Secure Enclave non-exportability where available.
3. **A stated argument for persistence at all**, reversing `handoff.ts:105-111` and `TKT-125:217`.
   That decision was made when there was no transport to justify it; the transport now exists. The
   reversal must be argued, not assumed.
4. Threat model for **cloud backup / device restore**. A restored profile plus a restored credential is
   exactly the stolen-token case of §1.2. This is the strongest argument for rotation landing first.
5. No key material in logs, crash reports, or analytics — including the `sign_kid` pin and any staged
   handoff blob.

---

## 6. D6 — Sync. **RULED: deferred, and the client stays stateless.**

**No replication, no offline replay, no client-side reconciliation in v1.** Reasoning: §0 establishes
there is no client state to reconcile, and building any would contradict TKT-168 `:52,:66,:96`.

If and when a read cache is ever wanted, the house pattern is **cursor catch-up, not a replicated
store** (`chat-messaging.md:256`): *"Identical mechanism. Each device holds its own `last_seen_seq`; a
device offline for a week catches up with one `after=` call. No special path."* Under §3 that is
per-`(workspace, device)`, and the N×M cost is named in §3.4.

**Rejected:** CRDT / vector-clock replication — there is no conflicting-writer scenario, the server is
the sole authority for every field. **Rejected:** last-write-wins — it silently discards server
authority, and `TKT-155b` already forbids a client-authoritative clock.

---

## 7. Dependencies and ownership

Ordered strictly. **Every item is unowned.** None is a reviews-style "downstream of the engine" gap —
these are all buildable, but nobody is on them.

| # | Dependency | Needed for | Current owner | Gate? |
| - | ---------- | ---------- | ------------- | ----- |
| 1 | **Refresh rotation + reuse detection + chain revocation** | A, B, D | **none.** Ratified `ADR-017:49`, AC named `TKT-070:468`, excluded by TKT-161 `:27` | **Yes — blocks everything** |
| 2 | ADR-017 **lifetime ratification** (all `OPEN`); reconcile `caching.md:23` 15min/24h vs code 1h | A | ADR-017 owner | Yes |
| 3 | **`sid` claim added to the frozen v1 profile** (§1.4) | B | ADR-017 owner | Yes |
| 4 | Server-side session store decision + `session.*` NATS subject + named Core writer (`ADR-023:53-60`) | B | none | Yes |
| 5 | **ADR-025 amendment** — §3.2 workspace container, §4.1 `rootKEK` scope | C, D | architect + security, named acceptor | Yes |
| 6 | **`wrapped_crk` unwrap-or-mint ceremony** (§4.2) — the data-loss landmine | C | none | **Yes — independently urgent** |
| 7 | TKT-181 residuals reopened: `CRK_ROOTKEK_UNPINNED`, `CRK_WRAP_PURPOSE_UNPINNED` | C | TKT-181 is `done` ⇒ orphaned | Yes |
| 8 | `ADR-026:103` salt columns (`srkKEK_salt`, `userKEK_salt`, `recDEK_salt`) | C | none | Yes |
| 9 | `sign_kid` trust anchor + revocation (TKT-186, `draft`) | C | TKT-186 | Yes |
| 10 | **Recovery key** feature — generation, custody, audit, UX | C | **none, no ticket at all** | Yes for device loss |
| 11 | Ruling: is a login-time OPAQUE `exportKey` a permitted `rootKEK` unlock path? | C | none | Yes |
| 12 | Ruling: a native client target is a platform decision (no PWA/native exists today) | D | none | Shapes D |
| 13 | Ruling: any emergency break-glass, separately audited | §2.5 | none | No — recommend **no** |

**Critical path: #1.** Not because it is the largest, but because nothing in A, B, or D is *safe* to
expose without it, and it is a pure substrate change with no outstanding design question.

---

## 8. Disclosure obligations

Under §1–§5 these are not copy preferences; each is a disclosure the platform owes **because of a
decision it made.**

| # | Where | Obligation |
| - | ----- | ---------- |
| C1 | Session/device list | "Sign out anything you don't recognize." Never "this is your device" — UA and IP are spoofable hints, not proofs (`TKT-114:58`). |
| C2 | After remote logout | Say the session was signed out. **Never** "this device no longer has access" — false for up to one access TTL (§2.3). |
| C3 | Cross-workspace switcher | Signing out is **per workspace**. Never show an aggregate device count (§3.3 N6). |
| C4 | New device, L1 data unavailable | §4.3's blockers mean a new device may not be able to read existing recordings. `privacy-ux.md:377` already anticipates this state (*"Secure setup required"*). Say it plainly. |
| C5 | E2EE setup | Say **booking-verified**, never identity-verified or fraud-checked — the same rule `rating-and-reviews.md` C13 sets for trust marks. |
| C6 | If a trust mark ever references sign-in breadth | May say how many devices are signed in. May **not** say the account is safer, more verified, or more secure for doing so. |
| C7 | Privacy notice | The `auth_sessions` row's `tenancy-data.md` §5 class: an observation record about an identified person, retained so that person can end access, **not** L1 and not anonymous. |
| C8 | B2 support surfaces | `org:admin` can revoke-all for their own tenancy and **cannot** see the device list (§2.5). Support copy must not promise otherwise. |

---

## 9. Open questions

1. **Is a native client a decided platform commitment?** No PWA, no service worker, no native project
   exists; "mobile" in this repo currently means responsive web at ≤480px (`TKT-155b:32`, `TKT-044:85`).
   §3 and §5 are written for a real native app and would be over-engineering for a PWA.
2. **`rootKEK` scope** (§4.1) — per-human or per-tenant. The first question, because reading (b) voids
   the design of §3.
3. **ADR-025:35's "tenant switcher" clause** (§3.2) — does a client-local surface fall inside it?
   Needs a named security acceptor.
4. **Access TTL** (§1.2) — the propagation bound for every compromise response here. Its value is a
   floor-value-owner decision, not this document's.
5. **Is a login-time `exportKey` a permitted unlock path?** (§4.3)
6. **Does the rated provider's own console get an exemption from any inventory floor?** — not
   applicable here, but the same K-floor question from `rating-and-reviews.md` §4.6 will resurface if a
   minimum-visible-sessions rule is ever proposed. Recommend no such rule.
7. **`last_ip` retention** (§2.6) — shorter than the session row, or not stored?
8. **Two stale claims to correct in passing:** `docs/sessions/2026-09-26.md:226` records that TKT-183's
   scope omits `wrapped_crk`; and `WorkspaceSwitcher.tsx:17-20,:56` still hardcodes two tenants and
   still asserts *"Logged in as same user (global identity + per-tenant membership)"* — the exact
   model `ADR-025:115` forbids, and a live violation of an accepted ADR that TKT-070 claimed was fixed.
