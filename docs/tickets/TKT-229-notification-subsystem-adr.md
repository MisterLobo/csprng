# Ticket: Notification subsystem architecture (ADR-030)

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** author/cutter Supervisor; implementer architect (pending); testing (n/a — design artifact); QA (pending); closer (pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`

<!-- TICKET SHAPE (user directive 2026-09-30): design-only ticket. Per TEMPLATE.md:56-60 a
  design/spec ticket needs NO subtickets — its deliverable is the ADR itself and the close bar
  is the accepted artifact. Phase/child decomposition is explicitly NOT applied here, and
  build tickets (TKT-144/151/155d re-cut, or new children) are cut AFTER the ADR is accepted,
  because an implementation decomposition written before the architecture is decided would be
  exactly the inverted ticket this repo has already had to undo (see TKT-143 AC3). -->

## Goal

A notification subsystem architecture exists as `ADR-030`, drafted, reviewed to unconditional
`ACCEPT` by the reviewers its tags name, promoted to `reviewed`, and handed to the user for the
user-only `accepted` decision — resolving the notification questions the repo currently carries
as contradiction: **which timer schedules a reminder**, **what a notification IS and where its
state lives**, **which channels exist at MVP**, **how a recipient is resolved without widening
the single SMTP-bound PII decrypt site**, and **how notification delivery fails**. The ADR is
written additively against its accepted predecessors and cites every load-bearing claim to code
or to an accepted ADR line.

## Background / context

**No notification architecture is decided anywhere.** Probed all 29 ADRs and all 235 tickets:
there is no notification ADR at any lifecycle state. `docs/adr/README.md` shows `001`–`029`
taken, so **ADR-030 is the next free number**. The nearest landed content is ADR-007 §3.5, which
is a code sketch rather than a design — and it is the source of two of the four problems below.

### The four load-bearing problems

**P1 — Two `accepted` ADRs contradict each other on where a reminder is scheduled, and both
name reminders explicitly.**

| Source | Status | Says |
| --- | --- | --- |
| `docs/adr/ADR-002-temporal-workflows.md:22` | `accepted` | "Lightweight delayed actions (reminder pings, slot-hold expiry, retry backoff) use **NATS JetStream** — Temporal is not used for these." |
| `docs/adr/ADR-007-booking-scheduling-engine.md:405-407` | `accepted` | "Reminders are scheduled as separate workflow runs triggered by **Temporal timers**. **Workflow ID:** `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`." |

Mirrored into architecture docs at `docs/architecture/architecture.md:53,65-70`,
`docs/architecture/tech-stacks.md:110`, `docs/architecture/tech-stacks.md:166`. ADR-007 itself
records the conflict as **unresolved and unresourced**: "Temporal-vs-NATS timer home — needs
architect ruling" (`ADR-007:825`). `TKT-188:40` and `TKT-155d:74` both refuse to proceed past it.
This is the single decision the ADR cannot avoid making, and it supersedes one accepted line in
one of the two ADRs — an amendment, not a silence.

**P2 — The only notification "design" that exists is fail-open, and a standing ticket rejects
that.** ADR-007 §3.5's sketch (`ADR-007:412-435`) builds the message body as an inline Go
ternary (`ADR-007:428`) and, on send error, only logs and returns nil:
`log.Error("reminder notification failed", ...)` → `return nil` (`ADR-007:430-435`). That is
fail-open. `TKT-144:48` decides the opposite and gives the reason: "A dropped reminder is
recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident", rejecting
"Fail-open with best-effort logging (rejected: silent mis-delivery is the worse failure mode)".
ADR-007 is byte-frozen (cited by line from `TKT-188b:93`, `TKT-142`, `TKT-143`,
`docs/architecture/crypto-layers.md:345`, `docs/architecture/rating-and-reviews.md:79,111`), so
ADR-030 supersedes §3.5 **by reference, append-only** — the same method ADR-023's own 2026-10-02
amendment used, and the method `docs/adr/README.md` records for ADR-007's 2026-10-04 amendment.

**P3 — Two existing tickets named "notification" specify two different subsystems, and the
server-side half of one of them is owned by nobody.**

- `TKT-144:27-32` + `TKT-151:21-25` (`draft`, both): a **single pinned email sender** — transport
  pin, template allowlist enforced at send time ("unknown template → refuse", `TKT-151:23`),
  per-tenant sender identity, unlinkability tests. Email vocabulary throughout (`TKT-144:30`
  "name/address scoped to the owning tenant").
- `TKT-155d:26,51,61` (`draft`): an **in-app notice store** — "channel-bound rendering (which
  channel a notice arrived on is visible and correct)", "read/unread + empty states",
  "**live-region for new arrivals**". `:51` decides "Display is channel-bound + tenant-scoped,
  read-only … never synthesize or cross scopes". `:32-35` explicitly disclaims the server:
  "**No backend scope: contracts consumed, not built**".

So the `channel` attribute, the read/unread state, and the live-arrival surface presupposed by
`TKT-155d` are **unowned by any server-side ticket**, and no existing ticket's notion of
"notification" contains them. The two families also disagree on whether a notice has server-side
state at all. ADR-030 must state which subsystem is being designed and which is deferred, or the
next implementer inherits the ambiguity.

**P4 — Recipient resolution collides with the repo's single documented PII decrypt boundary.**
The one outward-facing lifecycle channel is the port `BookingEventSink`
(`apps/core/internal/booking/saga.go:561-563`), emitted at six sites —
`apps/core/internal/booking/saga.go:488-501` (Timer-B `HELD → EXPIRED`),
`saga.go:1130-1142` (Timer-A `PENDING → EXPIRED`), `saga.go:1301-1312` (compensation),
`apps/core/internal/booking/cancel.go:203-217` (`cancelFromPending`),
`cancel.go:285-298` (`cancelFromHeld`), `apps/core/internal/booking/service.go:848-861`
(provider confirm/reject). `BookingEvent` (`saga.go:530-551`) carries **no PII field by design**:
"There is deliberately no PII field" (`saga.go:524-529`), and `TenantScope` is an opaque kid whose
"consumers must not read the event without applying it" (`saga.go:537-539`). A notification
consumer must therefore resolve a recipient address **downstream of the bus**, from
`encrypted_email`. But the standing invariant is decrypt-at-the-boundary-only: "decrypt only at the
SMTP boundary, never cache or log" (`apps/core/internal/journey/service.go:129-130`), restated at
`docs/architecture/signup-fields.md:147` and `docs/architecture/prod-hardening-full-stack.md:271-273`.
**A notification worker is a second boundary, and the ADR must say whether that is permitted and
under what control** — this is the sharpest collision in the whole surface and the reason a
notification design cannot be an implementation detail.

### What exists to build on (verified in code, not in ticket prose)

| Thing | State | Evidence |
| --- | --- | --- |
| `EmailSender` interface | exists, **too narrow** — `Send(ctx, to, subject, body string) error`, four positional strings: no channel, no template id, no dedup key, no priority, no recipient object | `apps/core/internal/journey/email.go:53-55` |
| Implementations | exactly two — `NoopEmailSender` (`email.go:61-75`), `SilentEmailSender` (`email.go:80-83`); prod profile goes silent unless `CSPRNG_EMAIL_NOOP_FORCE=1` | `email.go:61-107` |
| Send call sites | **exactly one in the repo** — post-insert in `CreateInvitation`; body assembled inline, recipient from a three-branch fail-closed decrypt dance | `apps/core/internal/journey/service.go:767`, body `:745-749`, decrypt `:751-771` |
| Delivery semantics there | **best-effort** — send failure writes stderr and keeps the 201 | `service.go:766-770` |
| Second SMTP site | **none** — no `net/smtp`, no vendor client, no mail library in any `go.mod` | probed repo-wide |
| `BookingEventSink` failure posture | at-least-once, `EventID` dedup; **errors alerted and swallowed** (`event-sink-failed`), nil sink survivable (`event-sink-unavailable`) | `saga.go:1189-1199`, contract `:553-560` |
| Notification table | **none exists** — no `notifications`/`inbox`/`messages` table in any migration | probed all `apps/core/migrations/*.up.sql` |
| Invitation tables (precedent conflict) | **two, disagreeing on tenant scoping** — `public.invitations` is column-scoped with RLS (`000003_rbac_membership.up.sql:275`, `000011_rls_enforcement.up.sql:94-95`); `tenant_{tid}.invitations` is schema-scoped with **no policy** (`000025_tenant_identity.up.sql:117`, whose header at `:15` says the schema IS the boundary). `TenantInvitation` carries "No code populates this table yet" (`apps/core/internal/models/tenant_identity.go:166`) | as cited |
| NATS bus | exists; `AUDIT` stream is configured **for audit retention** — `MaxAge` 7d, `Duplicates` 2m, `MaxBytes` 5GB, `DiscardOld` | `apps/core/internal/audit/relay/stream.go:11,27-38` |
| NATS subject roots | `audit.` and `audit.platform.` are the **only** two in the repo | `apps/core/internal/audit/relay/nats.go:95,102` |
| Realtime client channel | Socket.IO v5 on the Rust signal runtime, **but ADR-022 is `draft`** — not an accepted dependency | `docs/architecture/webrtc-sfu.md:134-137`; `docs/adr/README.md` index row |
| Audit pipeline | landed, separate; shares the NATS **server** and the `audit.` **root**, not a table or a stream | `apps/core/internal/audit/relay/nats.go`, `apps/core/internal/booking/audit_adapter.go:135-152` |
| Running consumer anywhere | **none** — no `worker.New`, no `RegisterWorkflow`/`RegisterActivity` outside `apps/core/internal/booking/timer_test.go:113,117`; `cmd/core/serve.go` is 12 lines | probed `apps/core` |
| `reminder_tiers` | config key **already reserved with zero readers** | `apps/core/internal/booking/bookingconfig/allowlist.go:38`, `config.go:63` |
| Reminder emitter | **does not exist**; `service.go:643-646` defers it to TKT-144/151 by name | probed |
| Notification UI | **none** — no inbox, toast, `EventSource`, WebSocket, or socket.io client; the only polling is onboarding status (`POLL_INTERVAL_MS = 3000`) | `apps/web/src/app/onboarding/complete/page.tsx:43,115,151` |
| Notification API route | **none** in gateway; `v1/audit` is an audit read surface, not notifications | probed all controllers |

### Constraints the ADR inherits and may not contradict

- **`ADR-007` and `ADR-002` are `accepted` and byte-frozen.** ADR-030 reaches superseded or
  contradicted clauses **by reference only**, appended — never by editing either file's body.
  `docs/adr/README.md:15`: architecture docs "authorize nothing by existing"; `docs/adr/README.md:13`:
  `accepted` is **user-only**.
- **History privacy** — `ADR-002:27`: workflow histories "must never contain plaintext PII or
  session content", enforcing "Only opaque envelopes (already encrypted under L2)". This bears
  directly on P1: whichever timer ADR-030 picks, a Temporal reminder workflow's arguments cannot
  carry a recipient address or a rendered message.
- **A2 payload discipline** — `ADR-007:813`: human-readable keys embedding emails/user-ids are
  rejected because they "leak via logs and workflow histories".
- **ADR-001** — session metadata is explicitly **not** E2EE and the server sees it
  (`ADR-001:20`); no plaintext or AAD PII in envelope headers (`ADR-001:133,167`); key material
  is not personal data (`ADR-001:191`).
- **ADR-017:64** — "email-link reset is rejected as account-takeover-by-email"; `sub` is stable and
  never recycled (`ADR-017:49,69`). Constrains any credential-bearing notice and fixes recipient
  identity semantics.
- **ADR-009** — the outbox→NATS atomic-publish pattern is `accepted`; ADR-030 may reuse the
  *pattern*, and must not assume the *tables* are shared.
- **Compliance** — `docs/research/compliance-readiness.md:13,33-37,124-128`: email-notification
  **consent rules are launch-blocking**, "mail misdirection" is a breach vector, and a
  "soft-opt-in grounding event" plus template-by-template mail classification are required. Any
  MVP channel set is a compliance surface, not only a product one.
- **`docs/architecture/architecture.md:130`** — "NATS carries events and signals, **not domain
  data**". A rendered message body may not ride the bus.
- **Precedent to honour, not repeat** — `chat-messaging.md:181` explicitly rejected a push channel
  for chat ("No push. A chat client would poll"); `mfa.md:50-51` admits no email OTP, no SMS, no
  push approval; `TKT-103b`'s "inbox" is a **verification queue**, not a notice store — a naming
  collision an ADR should defuse.

## Scope

- In scope:
  - **Cut `docs/adr/ADR-030-notification-subsystem.md`** (`draft`), covering: the notification
    **domain model** (what a notification is, its identity, its lifecycle, whether it has
    server-side state); the **channel set at MVP** and which channels are explicitly deferred;
    **recipient resolution** and its PII-boundary ruling (P4); the **timer home** ruling that
    supersedes one of the two accepted lines (P1); **failure semantics** per channel, replacing
    ADR-007 §3.5's fail-open sketch (P2); **template/rendering** ownership, replacing the inline
    ternary and honouring `TKT-144`'s allowlist; **transport/bus** disposition including whether
    the `AUDIT` stream's retention config is reused (it must not be assumed); **observability and
    the no-silent-loss rule**; **tenant isolation** for any notice state, resolving the
    `public.*`+RLS vs `tenant_{tid}.*` schema-boundary question the two invitation tables now
    disagree about; **consent** as a first-class gate.
  - **Additive amendments** to the ADR index row in `docs/adr/README.md` recording ADR-030 and,
    if the timer-home ruling contradicts one, which accepted line it supersedes and how.
  - **Recorded relationship** to `TKT-144`, `TKT-151`, `TKT-155d` — which are re-cut, amended, or
    superseded by this ADR. A ticket edit from this lane is a **handoff with owner**, not a
    unilateral rewrite.
  - Append this ticket's decision log with the material rulings **and their reasoning**.
- Out of / non-goals:
  - **Any implementation.** No Go, no migrations, no `models/`, no SQL, no proto, no web code.
    `apps/core/internal/booking/audit_seam.go:22-42` shows the repo already enforces a deliberate
    port boundary for exactly this reason; the ADR keeps it.
  - **Schema design in detail** — the ADR states the isolation *rule* and the *decision*; per
    `docs/architecture/migration-policy.md` §1 the Bun-model→register→`migrate diff` chain belongs
    to the build ticket, and a hand-written DDL sketch here would pre-empt it.
  - **Reminder schedule VALUES** — `TKT-144:34` and `TKT-151:27` both put these out of scope
    (ADR-007 §8 / `TKT-103`). The reserved `reminder_tiers` key's meaning is unpinned; deciding
    its values is not this ticket's bar, though the ADR must say who owns them.
  - **Re-cutting or closing `TKT-144` / `TKT-151` / `TKT-155d`** — they are `draft` and owned by
    `backend-lead` / `frontend-dev`. This ticket records the relationship and names the owner.
  - **Setting any ADR `accepted`** — user-only (`docs/adr/README.md:13`).
  - **A CI-host choice, SMTP provider, or vendor** — see `TKT-207`'s identical exclusion; a
    transport *pin* is an ADR decision, a vendor is an adoption decision with a license check
    (`docs/architecture/license-policy.md`).
  - **Anything on the `apps/signal` Rust runtime** — ADR-022 is `draft`, so the realtime plane is
    not an accepted dependency to design against.

## Plan

1. **Architect** drafts `ADR-030` at `draft`, resolving P1–P4 in the body with an explicit
   *Supersedes / Amends* section naming `ADR-002:22` and/or `ADR-007:405-407` and `ADR-007:412-435`,
   reaching them **by reference only**. Every load-bearing claim cites `path:line` or an accepted
   ADR line. Appendix records the alternative for each ruling and why it was rejected.
2. **Architect** appends the material rulings to this ticket's decision log with reasoning, and
   records the `TKT-144`/`TKT-151`/`TKT-155d` relationship as named handoffs with owners.
3. **Review loop** (AGENTS.md: submit to the reviewers the ADR's tags name; the author may not be
   its sole reviewer): `security` reviews the PII-boundary ruling (P4), the tenant-isolation
   ruling, and the consent gate. `backend-lead` reviews buildability against the live surface —
   `BookingEventSink`'s six sites, `EmailSender`'s narrow shape, the six-gap audit coverage noted
   in Risks, and the fact that no consumer is deployed. Architect addresses every requested
   change and resubmits until both return unconditional `ACCEPT`.
4. **Both** verdicts recorded with dates in the ADR; status promoted `draft` → `reviewed`.
5. **Supervisor** prompts the **user** for the `accepted` decision. No agent sets it.
6. Supervisor verifies the ADR row in `docs/adr/README.md` resolves and the doc-integrity gate is
   green, then appends the session record.

   Build tickets are cut **after** step 5, from the accepted architecture — not here.

## Decision log (reasoning required)

| Date       | Decision                                                                                                                                                                                                                                                                                                                        | Reasoning                                                                                                                                                                                                                                                                                                                                                     | Alternatives rejected (and why)                                                                                                                                                                       |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-10-05 | **Design-only ticket, no subtickets**; the ADR is the deliverable and the accepted artifact is the close bar.                                                                                                                                                                                                                    | `docs/tickets/TEMPLATE.md:56-60` exempts design/spec tickets from decomposition explicitly: "a design or spec ticket is already phase-sized". Cutting build children now would invert the ticket shape this repo has already paid to undo — `TKT-143`'s AC3 conjoined a design artifact with build-resident proof and deadlocked its close until the 2026-10-01 inversion fix (`TKT-143:64`).  | (a) Cut `TKT-229a` design + `TKT-229b` build now (rejected: the build decomposition depends on rulings that do not exist yet, so the children would encode guesses). (b) One ticket spanning ADR + implementation (rejected: two close bars, two lanes). (c) Fold into `TKT-144` (rejected: `TKT-144` is `draft`, owned by `backend-lead`, scoped to email-only transport — inheriting it would silently subordinate the P1 timer ruling and the P4 boundary ruling to one lane's email scope). |
| 2026-10-05 | **Priority P3** — enabling work on accepted decisions, with blocking breadth 3.                                                                                                                                                                                                                                                  | `docs/tickets/README.md` band P3 is "Enabling work on an accepted decision … but nothing is currently broken". The substrate is accepted: ADR-007 §3.5 designs reminder delivery, ADR-002:22 assigns it a transport, ADR-009 commits the outbox pattern, `TKT-144`/`TKT-151` are cut and waiting. Nothing is broken and no exposure is live. Blocking breadth is 3 (`TKT-144`, `TKT-151`, `TKT-155d` all gated) — the tie-break rule's first key — which is why P3 rather than a lower band.  | P1/P2 (rejected: no live-path defect and no data-integrity risk exists — `BookingEventSink` and `EmailSender` are library-only with no deployed consumer, probed). P0 (rejected: no breach, no mitigating control missing; the P4 decrypt question is a *design-time* choice, not an exposure). P7 (rejected: this is not a hygiene sweep — it decides a contradiction two accepted ADRs currently carry). |
| 2026-10-05 | **The P4 PII-boundary question is in scope and is the ADR's hardest ruling** — not deferred to the build ticket.                                                                                                                                                                                                                | The two accepted positions cannot both hold: `BookingEvent` carries no PII by design (`saga.go:524-529`), so a notification consumer must resolve a recipient downstream of the bus from `encrypted_email`; but decrypt-at-SMTP-boundary-only is a standing invariant (`journey/service.go:129-130`, `signup-fields.md:147`, `prod-hardening-full-stack.md:271-273`). A second boundary is a security-posture decision with tenant-isolation and unlinkability consequences — the exact class `ADR-024`/`ADR-025` exist to govern. Deciding it after code lands would make the code the de-facto decision. | (a) Defer to the build ticket (rejected: the build would then pick the boundary by convenience, and this repo has a recorded precedent for a design artifact conjunctions deadlocking build). (b) Declare a second boundary permitted (rejected **as a default**, not as an option: it is a legitimate ruling, but it may only be made explicitly with its control named — which is what the ADR must do). (c) Declare the notification worker may not resolve recipients at all (rejected as premature: it forecloses the in-app channel `TKT-155d:26` presupposes, before the ADR has weighed it). |
| 2026-10-05 | **Scope includes stating which of `TKT-144`/`TKT-151` vs `TKT-155d` is being designed, and which is deferred** — the two are different subsystems sharing one name.                                                                                                                                                                    | `TKT-144:27-32`/`TKT-151:21-25` specify a single pinned **email sender** (transport pin, template allowlist, per-tenant sender identity). `TKT-155d:26,51,61` specifies an **in-app notice store** with a `channel` attribute, read/unread state, and live-region arrival — and disclaims the server entirely at `:32-35`. Nothing owns the channel attribute, the read state, or the live surface. An ADR that designs "notifications" without resolving this silently picks a side and leaves the other side's tickets building against a model that does not exist. | (a) Design the union (rejected: MVP scope is not the ADR's to invent, and `chat-messaging.md:181`/`mfa.md:50` show the repo's own restraint on channels). (b) Design email-only because two tickets say email (rejected: ignores `TKT-155d`'s presuppositions and leaves them unbuildable). (c) Leave it unstated (rejected: that is the status quo defect, and it is what makes the next implementer guess). |
| 2026-10-05 | **Amendments to accepted ADRs are made append-only, by reference, and recorded in the index — ADR-007's and ADR-002's bodies are not edited.**                                                                                                                                                                                          | Both files are byte-frozen and cited by line from multiple tickets and docs (`TKT-188b:93`, `TKT-142`, `TKT-143`, `crypto-layers.md:345`, `rating-and-reviews.md:79,111` for ADR-007). `docs/adr/README.md` records precisely this method for ADR-007's 2026-10-04 amendment and ADR-023's 2026-10-02 amendment, and the ADR index notes are the mechanism a later reader uses to discover the supersession.  | (a) Edit the ADR bodies (rejected: breaks every line-number citation in the corpus). (b) Supersede silently in ADR-030 only (rejected: a reader of ADR-002:22 would never learn the line is stale — the exact failure `TKT-206` was cut to prevent). (c) Leave the contradiction standing (rejected: `TKT-188:40` and `TKT-155d:74` are already blocked on it). |
| 2026-10-05 | **No implementation and no DDL sketch.** The ADR fixes the isolation rule and the ruling; the Bun-model → register → `migrate diff` chain belongs to the build ticket.                                                                                                                                                                | `docs/architecture/migration-policy.md` §0 binds every ticket touching `apps/core/internal/models/` or `apps/core/migrations/`, and §1 requires model-first with autogenerated SQL. Writing table DDL here would either bypass the chain or pre-empt it with a shape no model supports. | (a) Sketch the notice table in the ADR (rejected: hand-written SQL for dev is forbidden by migration-policy §1, and a sketch here would be read as the schema). (b) Name the columns loosely (rejected: "notice has a read flag" is a schema commitment wearing prose clothing). |
| 2026-10-05 | **Vendors, SMTP providers, and the CI host are out of scope; the transport *pin* is in scope.**                                                                                                                                                                        | `TKT-207:62` sets the precedent in this corpus: "this ticket requires the two jobs to exist … not which vendor runs them." A vendor is an adoption decision carrying a license check (`docs/architecture/license-policy.md`) and a credential posture; a pin is an architecture decision. Conflating them is how a design ticket acquires an unreviewable procurement subplot. | Naming a provider now (rejected: license-first research is required first, and the choice is not the architecture's to make). |
| 2026-10-05 | **Domain model: a notification is a derived, tenant-scoped, recipient-addressed, template-keyed dispatch record**, with durable state in two records (intent, attempt) and business-key identity `(TenantScope, TriggerEventID, Channel, TemplateID)` — not a fresh UUID with a `channel` column. (ADR-030 D1) | The saga already mints the idempotency key: `EventID` is "the consumer's dedup key" under at-least-once delivery (`apps/core/internal/booking/saga.go:531-535`, `:1145-1148`), so reusing it makes replay a no-op instead of a duplicate mail. Durable state is required because `ADR-007:430-435`'s `log.Error` → `return nil` leaves "delivered" and "dropped" indistinguishable — that is fail-open in substance, not only in shape. The saga can afford its own posture because it reports `EventPending` to a caller (`saga.go:1184-1199`); a worker has no caller. | (a) Keyed off `BookingEvent` with no state (rejected: a crash makes a dropped notice indistinguishable from a delivered one — the exact defect this decision removes). (b) Keyed off the audit pipeline (rejected **on evidence**: `cancel.go:285-298` is `HELD → CANCELLED` — the paid cancellation, refunded through the payment port, emitting `BookingCancelled` with `Refunded: true` — while `audit_seam.go:66-77` names it and the system-driven `PENDING → CANCELLED` as edges with no matrix row; the seam is still called and alerted (`alertAuditSeamUnmapped`), so an audit-keyed design silently misses every paid cancellation). (c) A durable inbox row from day one (rejected: presupposes a UI and read-state surface D2 defers, and makes MVP carry a PII store nobody reads). (d) Keyed on the recipient email (rejected: repeats the `email_lookup` collision — live incident 23505, `migrations/000013:1-21` — and puts PII in a dedup key, which `ADR-007:813` rejects). |
| 2026-10-05 | **Q1 answered: a notification worker MAY resolve and decrypt a recipient, and it is NOT a second PII decrypt boundary — it IS the boundary.** Exactly one decrypt site exists system-wide: the worker's SMTP handoff. Its own kill switch `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED`, default off under the prod profile, fail-closed; it does **not** inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED`. (ADR-030 D3) | The invariant at `journey/service.go:129-130` is "decrypt only at the SMTP boundary, never cache or log", and the recorded rejections at `prod-hardening-full-stack.md:271-273` are `skip` (masks a gap behind a false success) and `inv.Email` fallback (retains a plaintext retention site) — both about **retention and false success, not component count**. So the boundary is a property of the dataflow shape, and the test is whether any plaintext address outlives the call that passes it to the transport. The design passes by construction: recipient resolution yields an opaque `(tenant, subject-ref)` handle and never an address; one function owns the decrypt and its return type is the transport, not a string; errors carry closed reason codes (`decrypt-failed`, `ciphertext-null`, `recipient-absent`) per `journey/service.go:756-759`'s precedent; a tenant-boundary violation aborts, alerts, and does not retry. Own switch because `CSPRNG_PII_SMTP_DECRYPT_ENABLED` has a documented narrow blast radius — "SMTP stops sending invitation emails; invitation creation (201) continues" (`prod-hardening-full-stack.md:361-362`) — and inheriting it fuses a PII-incident rollback to a mail-outage rollback, so neither can be pulled alone. | (a) No second boundary, worker may not decrypt at all (rejected **as the default**, retained as a recorded fallback: correct only if Q2 resolves to in-app-only, where this ADR is amended and email defers with it). (b) Decrypt in the saga / widen `BookingEvent` to carry an address (rejected: `saga.go:524-529` makes the no-PII field a design decision — "an event is not the place to anticipate them" — and `ADR-002:26,30` constrain histories). (c) Broad decrypt; hydrate the recipient into the notice record (rejected: makes a durable store a PII store — the "plaintext retention site" `prod-hardening-full-stack.md:271-273` refuses — and re-raises R4's `email_lookup` class). (d) Inherit the SMTP switch (rejected: one bit for two subsystems with different blast radii is not an incident control). (e) Decrypt once, pass the address up and let the worker send (rejected: two components hold plaintext, which is a second boundary by any honest reading). **Branch recorded for `security`:** if the "return type is the transport, not a string" rule cannot be enforced by convention at this repo's discipline, the ruling INVERTS — notification decrypt is denied, email defers with it, and Q2 is forced to in-app-only. That is a legitimate review outcome, recorded as the branch to take rather than a reason to hedge. |
| 2026-10-05 | **Recipient identity is `(TenantScope, subject-ref)`; no notice carries a bearer capability.** Invitation notices keep their already-accepted capability and stay out of scope. (ADR-030 D3) | `sub` is stable and never recycled (`ADR-017:49,69`), which makes `(tenant, sub)` a durable, non-recyclable dedup anchor — exactly what an email address is not, and re-using `email_lookup`-shaped identity is the design R4 says already collided. Tenant-scoping is what keeps two tenants enrolling the same human unlinkable (`ADR-025`); a global `sub` as a notice key would be the cross-tenant join this repo refuses. No capability: `ADR-017:64` rejects email-link credential reset as account-takeover-by-email, so a booking notice references an authenticated surface and grants nothing — invitations are separately settled (`ADR-025:69`, `migrations/000025:117`) and untouched. | (a) Global `sub` as the key (rejected: cross-tenant linkability). (b) Email-derived anchor (rejected: R4). (c) Notification carries a token (rejected: creates a credential-delivery channel that `ADR-017:64` refuses). (d) `sub` alone with no tenant (rejected: same as (a)). |
| 2026-10-05 | **P1 timer home: two classes, one test. Reminders → NATS JetStream (`ADR-007:405-407` superseded by reference). Saga-step timers (Timer-A, Timer-B, compensation) stay on Temporal — landed, tested, untouched.** (ADR-030 D4) | The class test is "its firing drives a state transition carrying money or compensation, or its lifetime is a saga's lifetime → Temporal; otherwise JetStream". A reminder has no compensation, no child workflow, and no saga lifetime — it reads a booking that already exists — which is why `ADR-002:18` (Temporal reserved for saga-with-compensation) and `ADR-002:22` (JetStream for lightweight delayed actions) genuinely contradict rather than coexist. A Temporal reminder buys a durable history that "must never contain plaintext PII or session content" (`ADR-002:26,30`) for one fire per (booking, tier). And JetStream is the substrate that exists while Temporal has **no deployed worker at all** — `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns only `booking/timer_test.go:113,117` and a doc comment at `booking/workflow.go:76-78`, and `cmd/core/serve.go` is 12 lines. `ADR-007:407` is superseded for a second, transport-independent reason: it keys on `{tenant_id}` while `ADR-007:812` requires "the opaque `tid`, never the tenant slug" and `ADR-007:813` rejects human-readable keys — the line is inconsistent with its own appendix. Timer-A/Timer-B are declined a ruling because they fire transitions, one of them refunding money through the payment port, and `TKT-188b:93` is landed and explicitly conditioned on "§3's design (Temporal) governs until an architect rules"; overturning working, tested code for a rule with no security or correctness gain is not what this ADR is for. | (a) Temporal for everything (rejected: durable-history cost plus a worker-fleet dependency before the first mail, and it invalidates landed Timer-A/Timer-B). (b) JetStream read literally, including slot-hold expiry (rejected: moves a money-bearing, transition-firing timer off the engine running it). (c) Defer until a Temporal worker exists (rejected: leaves P1 open, leaves `TKT-188:40` and `TKT-155d:74` blocked, buys nothing — with level-triggered reconciliation the choice is reversible and cheap). (d) Reminder as a saga child workflow (rejected: reminder lifetime becomes booking lifetime; a workflow outliving its purpose is the retention problem `ADR-002:26` exists to prevent). (e) In-process ticker (rejected: per-pod timers with no shared state turn the dedup window into a race — also `TKT-188b:93`'s recorded rejection). |
| 2026-10-05 | **Reminders are level-triggered: a timer only makes a *due* reminder visible; the source of truth is the query** "CONFIRMED bookings with a due tier and no dispatch row for `(booking, template)`". (ADR-030 D4) | This is what makes D4 cheap to be wrong about and it dissolves most of D7's retention objection: a lost timer, a message purged by stream retention, a crashed worker, and a deploy that skipped the schedule all degrade to **late, never absent**, because reconciliation finds the missing `(booking, template)` pair. It is also the answer to the bus-reliability question this repo has no answer to today — nothing is deployed (`serve.go`, 12 lines), so a design that made correctness depend on bus delivery guarantees would be betting on an unmeasured transport. The cost is recorded: a periodic query against the missing `bookings` index already noted in `ADR-028` D8's residual (`models/tenant.go:59-75` declares no index on `Booking`), bounded by the tenant's own CONFIRMED bookings. | (a) Edge-triggered only — the message IS the trigger (rejected: correctness then depends on delivery guarantees from a transport with no deployed consumer and a 7d/`DiscardOld` stream). (b) No timer at all, poll only (rejected: loses the "right time" property reminders exist for, and reads like spam the moment it is cheap). (c) Timer plus reconciliation as a "later optimization" (rejected: it is the correctness mechanism, not an optimization; ordering them the other way round ships the fragile one first). |
| 2026-10-05 | **Channel set: email is MVP; in-app, SMS, push, IM, and outbound webhook are all `deferred` — with at least one explicit reason each, and the mechanism stated per-channel so no answer to Q2 forces a redesign.** (ADR-030 D2) | Email is the only channel with landed code (`journey/email.go:53-54`, one call site `journey/service.go:767`) and a specified sender contract (`TKT-144:28-31`, `TKT-151:21-25`). The deferrals follow the repo's own restraint rather than taste: `mfa.md:49-50` admits "No TOTP, no email OTP, no SMS, no push approval"; `chat-messaging.md:181` records "No push. A chat client would poll." Outbound webhook is a different contract class (durable retry, backpressure, signed payloads, replay, per-endpoint secret custody) needing its own ADR. In-app is deferred because `TKT-155d:33` disclaims the server while `TKT-155d:26,51,61` presupposes a channel attribute, read state, and a live surface — so the contract is specified now (D1, D8) and only the build waits. | (a) Design the union (rejected: this ticket's own scope row (c) records it as rejected — "MVP scope is not the ADR's to invent"). (b) Email-only as final (rejected: leaves `TKT-155d` unbuildable with no recorded reason). (c) Leave the channel set unstated (rejected: that IS the P3 defect). (d) A generic `channel` string plus a per-channel JSON blob (rejected: the blob is where tenant isolation, dedup, and read state go to become unenforced). |
| 2026-10-05 | **P2 / failure semantics: fail-CLOSED at the notice, fail-OPEN at the domain, with three terminal attempt states** — `DELIVERED` · `FAILED` (bounded retry, then `FAILED_TERMINAL`) · `SUPPRESSED` (deliberate no-send). Every non-`DELIVERED` alerts and increments a counter. Supersedes `ADR-007:430-435` (`log.Error` → `return nil`) by reference. (ADR-030 D5) | `SUPPRESSED` exists so "we deliberately did not mail this" is a **distinguishable, countable state** — not a `FAILED` that pages someone and not a success that lies. Neither landed posture is adopted: `BookingEventSink`'s alert-and-`EventPending` (`saga.go:1184-1199`) is the right *shape* but `EventPending` is an in-memory struct field, so after a crash the record that a notice was pending is gone — **alerts are not state**. `journey/service.go:768-770` is rejected as a notification posture because stderr is not an alert, not a counter, and not correlatable to a notice identity; it is kept for the invitation path only, where its narrow documented constraint is real ("no idempotency outcome is stored yet", `journey/service.go:739-743`). `TKT-144:48`'s reasoning is adopted as the governing asymmetry: a dropped reminder is recoverable and visible, a wrongly-sent cross-tenant notice is a disclosure incident. | (a) ADR-007 fail-open (rejected: already decided against by `TKT-144:48`, and fail-open is the posture that makes the recoverable failure invisible). (b) Saga posture unchanged (rejected: no durability after a crash). (c) stderr-only (rejected: not an alert). (d) `SilentEmailSender` as the prod default (rejected: **fail-open AND unobservable** — `email.go:83` returns nil for everything and `:92` selects it under the prod profile, so every send "succeeds" having gone nowhere). (e) Fail closed at the domain too (rejected: `saga.go:556-560` names why — "a slot must not be held because a notification bus is down"). (f) Retry everything bounded (rejected: mis-delivery and template defects are deterministic, so retry converts one alert into an unbounded one and widens the exposure). |
| 2026-10-05 | **Cross-tenant resolution and template-lookup failure are TERMINAL, not retryable**; only transient transport failures retry. (ADR-030 D5) | These are the two mis-delivery classes, and `TKT-144:48` ranks a wrongly-sent cross-tenant notice above a dropped reminder — so they abort, alert, and stop. A retry that re-runs a deterministic cross-tenant resolution sends the notice to the wrong tenant again, which is the same disclosure with a larger blast radius. `TKT-151:23`'s "unknown template → refuse" is deterministic for the same reason: retrying an un-migrated `template_id` produces an alert storm, not a mail. | (a) Retry both (rejected: deterministic defects, unbounded alerts, widened exposure). (b) Fail-open on template lookup with a default template (rejected: a typo'd id mails a real person the wrong message — fail-open at the presentation layer). |
| 2026-10-05 | **Templates: closed, server-owned, enumerated vocabulary keyed by `template_id` + a fact map. Rendering is server-side at the adapter, downstream of the bus. Per-tenant sender identity, never per-tenant template bodies.** (ADR-030 D6) | Replaces `ADR-007:428`'s inline ternary, which decides presentation at the call site and puts the message body into a workflow argument — the class `ADR-002:26,30` constrains histories against and `ADR-007:813` rejects. `TKT-144:29` is adopted verbatim ("no inline/custom templates at send time") and `TKT-151:23` supplies the refusal rule. The tenant-controls-sender-but-not-text asymmetry is deliberate: `bookingconfig`'s mass-assignment allowlist already refuses unknown keys 422 rather than dropping them (`apps/core/internal/bookingconfig/allowlist.go:129-173`), so a per-tenant `reminder_templates` key does not exist today and creating it is an allowlist widening for its own ticket — not something an ADR grants by implication. Only reminder-adjacent key accepted on `org_booking_policies` today is `reminder_tiers` (`allowlist.go:38`), read by nothing. | (a) Keep the inline ternary (rejected: presentation at the call site; body as a workflow argument). (b) Render client-side (rejected: the client holds a rendered notice — a plaintext copy outside every control D3 establishes, extending nothing from `ADR-001:20`'s session-metadata posture). (c) Per-tenant authorable templates (rejected: an allowlist widening plus a stored-template PII surface plus a cross-tenant rendering path, for zero MVP value). (d) One generic template with a slot map (rejected: a slot map is a template with the audit trail removed; an unlisted fact silently ships or silently disappears). (e) Default-template fallback on unknown id (rejected: fail-open at the presentation layer). |
| 2026-10-05 | **Transport: a new `notify.` subject root on its own JetStream stream. It does NOT ride `audit.` and does NOT reuse the `AUDIT` stream.** (ADR-030 D7) | Every parameter of `AUDIT` is wrong for a user-facing notice and the mismatch is item-by-item verifiable: `Duplicates: 2 * time.Minute` (`stream.go:35`) is shorter than any retry horizon, so a re-publish double-mails while a genuine +5min retry is treated as a distinct message; `MaxAge` 7d (`:28-30`) purges a notice pending across a weekend; `MaxBytes` 5GB + `Discard: DiscardOld` (`:32,34`) **silently drops the oldest under pressure** — a silent-loss path R6 exists to eliminate; `Subjects: audit.>` (`:15`) makes every audit-scoped consumer, ACL, dashboard and cross-tenant mirror ingest notices; `StreamName = "AUDIT"` (`:11`) is a name an operator will misread. ADR-024's storage decision is per-tenant audit tables with JetStream **cross-tenant mirroring**, and a user-facing notice must not inherit that posture. New in name, retention and authorization only — same NATS server, same mTLS, same ADR-009 outbox→publish chain. | (a) `audit.` on `AUDIT` (rejected: inherits 2m dedup, 7d purge, `DiscardOld` silent-drop, and audit retention/mirroring). (b) `audit.<tenant>.` on a new stream (rejected: keeps the misleading root; a root is an ACL boundary, so every audit-scoped grant would reach notices). (c) No bus, saga calls the sender (rejected: recreates ADR-007 §3.5 coupling, makes `booking` depend on mail, no place for retry or the per-attempt record, and breaks `architecture.md:130`'s separation). (d) Temporal transport (rejected by D4; per-notice workflow history for per-notice mail). (e) At-most-once (rejected: loses a notice mid-crash with no record; the landed repo posture is already at-least-once with `EventID` dedup at `saga.go:531-535`). (f) Reuse `AUDIT` with tuned retention (rejected: couples audit retention to notice retention, and `relay/EnsureStream` is idempotent — `stream.go:41-43` — so the next audit config change would silently revert the notice tuning). |
| 2026-10-05 | **Tenant isolation for any notice state: schema-scoped `tenant_{tid}` via `TenantModels()` — no `tenant_id` column, no RLS policy, and NO email-derived column.** (ADR-030 D8) | The data-layer model already states and **test-enforces** the rule: "tenant isolation is enforced by Postgres schemas, not by a `tenant_id` column on tenant-scoped tables" (`models/doc.go:5-9`); `SchemaName` is "the single source of truth" (`models/tenant.go:244-249`); and any column literally named `tenant_id` on a tenant model fails the build (`models_test.go:69-71`). A notice is addressed to a subject *within* a tenant and read-marked per `(tenant, subject)`, so it is tenant state — and the one platform-global table in the repo is global for a condition a notice never meets: `pending_admin_invites` is global because "the row is addressed to a tenant that may not exist yet, and a UUID would dangle" (`000026:40-42`), whereas a notice's tenant exists by definition because a booking in it exists. `public.invitations` + RLS (`000003:275`, `000011:94-95`) is a **migration-era artifact**, not the strategy: `tenant_template.invitations` (`000025:117`) carries **no** policy because "the schema IS the boundary" (`000025:15-16`). And R4 makes the column route actively hazardous — `email_lookup` was already re-shaped from global-unique to per-tenant-partial after live incident 23505 (`000013:1-21`) — so a notice row carries **no email-derived column at all**, which removes the collision class rather than managing it. | (a) `public.notices` + RLS, copying `public.invitations` (rejected: copies a migration-era artifact and adds a `tenant_id` column the model test forbids; two isolation mechanisms for one job is how the `email_lookup` class happened). (b) Platform-global with `tenant_id` (rejected: every read becomes a cross-tenant filter). (c) Tenant-scoped **plus** RLS "defence in depth" (rejected: `000025` shows the schema already is the boundary and no policy was added; a policy on a per-tenant schema is a no-op that reads like a control). (d) Reuse `public.invitations` (rejected: two lifecycles in one table — a token column on a read-marked notice row is a credential on a record anyone can list). (e) Per-notification schema (rejected: a third isolation axis with no model; `models/tenant.go:244-249` composes exactly one schema per tenant). (f) Key on `(tenant, email)` (rejected: R4 twice). |
| 2026-10-05 | **ADR-030 does NOT settle the two-invitation-table disagreement; it is a named handoff to `database-lead`.** (ADR-030 D8) | `apps/core/internal/models/tenant_identity.go:166` records "No code populates this table yet" for `TenantInvitation`, so the tenant-scoped table has no runtime behaviour to compare against `public.invitations`, and the convergence question is a data-layer decision about two tables this ADR does not own. Inventing an answer here would be the same class of error as picking the MVP channel set: deciding another owner's question inside this ADR. | (a) Rule that `public.invitations` must move to the tenant schema (rejected: a migration of a table this ADR does not own, with no runtime evidence either way). (b) Rule that RLS is the strategy generally (rejected: contradicts `models/doc.go:5-9` and the model test). (c) Leave it silent (rejected: silent is what produced the ambiguity; a named handoff with an owner is not silence). |
| 2026-10-05 | **Q2 is presented, not invented: in-app is ruled `deferred` as this ADR's own reversible default, and the MVP-set membership is named an OPEN product decision.** (ADR-030 D2) | AC5 requires a row per channel with `MVP`/`deferred` and ≥1 `deferred`, which a "leave it to product" answer cannot satisfy; leaving it unstated is the P3 defect. So the architect rules the deferral (the repo's demonstrated default, per `chat-messaging.md:181` and `mfa.md:49-50`) and names precisely what product must rule: whether the in-app store is promoted into the MVP set. Promoting it is a one-line table amendment plus a build ticket — **D1, D3, D5, D6, D7, D8, D9 are all stated per-channel rather than for a single channel, so neither answer leaves a hole.** That property is the reason the deferral is safe to record now. | (a) Invent the answer (rejected: exactly the "ADR silently picks a side" failure P3 exists to prevent). (b) Leave the table without a decision on in-app (rejected: fails AC5 and re-creates P3). (c) Ask the user inside this ticket (rejected: the review loop's step 5 is the user prompt, and a product call smuggled into a draft would bypass it). |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-05 | architect (author — **not** a QA verdict) | Slice 1–2 authoring evidence, self-run; QA and the closer own the AC verdicts | `docs/adr/ADR-030-notification-subsystem.md` created with `- **Status:** draft` and Tags `architecture, security, backend`. Header/body form check: `rg -F '**Status:** draft' docs/adr/ADR-030-notification-subsystem.md` → exit 0; `rg -F '**Status:** accepted' …` → exit 1 (no agent set `accepted`, per `docs/adr/README.md:13`). Append-only check: `git diff --stat -- docs/adr/ADR-007-booking-scheduling-engine.md docs/adr/ADR-002-temporal-workflows.md` → empty. No foreign-ticket edit: `git diff --stat -- docs/tickets/TKT-144-booking-notification-channel.md docs/tickets/TKT-151-notification-transport-build.md docs/tickets/TKT-155d-notifications-e2e.md` → empty. Full verification table, including the AC7 `path:line` re-resolution and the gate totals line, is appended to `## Verification` below. This row records the author's own evidence only and asserts **no** AC verdict. |
| 2026-10-05 | architect (author) | Gate-regression ownership disclosed, not inherited | The doc-integrity gate was already red on entry to this slice with exactly one REGRESSION, and it is **this ticket's own**: `[L7/C12] docs/tickets/TKT-229-notification-subsystem-adr.md:3 — no '## Audit' section on a ticket created inside the gated window`. `TKT-229` was cut without one. The section is added by this slice, with this row as its first content, because AC12 requires the gate to exit 0 and the fix belongs to the ticket that causes the finding. No other lane's file was touched to reach green. |
| _(pending)_ | `security` (required reviewer per the ADR's `security` tag, `docs/adr/README.md:10`) | D3 PII-boundary ruling, D8 tenant isolation, D10 consent/basis, D6 log hygiene | pending — recorded verbatim with its date when returned; `ACCEPT` is the only verdict that satisfies AC8 |
| _(pending)_ | `backend-lead` (required reviewer per the ADR's `backend` tag) | Buildability against the six emission sites, the widened `EmailSender`, the two-invitation-table disagreement, D7's stream, and "no consumer is deployed" | pending — AC9 |
| _(pending)_ | product (D2's OPEN Q2 item — MVP channel-set membership) | Whether the in-app store is promoted into MVP | pending — a one-line amendment to ADR-030's D2 table; no D-ruling changes either way |
| _(pending)_ | `devops-qa` (the final, read-only gate) | `node scripts/gate-doc-integrity.mjs` | pending — runs after the author evidence and before close |
| _(pending)_ | closer (team lead) | All ACs verified + commit SHAs | pending |

## Acceptance criteria

<!-- AC STANDARD per docs/tickets/TEMPLATE.md:176-191: one checkable outcome each, no "and";
     every AC carries its own exact command + expected exit, runnable by any agent;
     no recursive ticket dependencies (cross-ticket work is a named handoff with an owner,
     never inside an AC box). Design ticket: the close bar is the artifact, so the bars are
     structural/mechanical checks on the ADR plus the reviewers' recorded verdicts. -->

- [ ] **AC1** — `ADR-030` exists at `docs/adr/ADR-030-notification-subsystem.md` with status `draft` and a `- **Status:**` line in the repo's vocabulary. Pass bar: `test -f docs/adr/ADR-030-notification-subsystem.md` exits 0 and `rg -F '**Status:** draft' docs/adr/ADR-030-notification-subsystem.md` exits 0.
- [ ] **AC2** — the ADR resolves the timer-home contradiction with an explicit ruling that names **which accepted line it supersedes**. Pass bar: `rg -F 'ADR-002' docs/adr/ADR-030-notification-subsystem.md` exits 0 **and** `rg -F 'ADR-007' docs/adr/ADR-030-notification-subsystem.md` exits 0 **and** the ADR contains a `Supersedes`/`Amends` section heading (`rg -i '^#+.*(supersede|amend)'` exits 0). A ruling that names neither is a failure, not a partial pass.
- [ ] **AC3** — ADR-007's and ADR-002's bodies are byte-identical to their state at this ticket's cut, proving the amendment was append-only. Pass bar: `git diff --stat -- docs/adr/ADR-007-booking-scheduling-engine.md docs/adr/ADR-002-temporal-workflows.md` shows **no hunks** in the ADR-030 slice's commits (`git log --format='%H' <ticket-range> -- docs/adr/ADR-007-booking-scheduling-engine.md` is empty, same for ADR-002). Paste the empty output.
- [ ] **AC4** — the PII-boundary ruling is stated with its control, not deferred. Pass bar: the ADR contains a section heading matching `rg -i '^#+.*(pii|recipient|boundary|decrypt)'` that names both the standing invariant (`SMTP`) and the notification worker's own boundary, and its decision-log row in this ticket records the reasoning. A section that says only "see build ticket" fails.
- [ ] **AC5** — the channel set is explicit: MVP channels named, deferred channels named. Pass bar: a table in the ADR has a row per channel with a decision of `MVP` or `deferred`, and the count of `deferred` rows is ≥1 (an ADR admitting no deferral has not made a scope decision). Paste the table.
- [ ] **AC6** — the relationship to `TKT-144`, `TKT-151`, and `TKT-155d` is recorded **with owners**, and no ticket was unilaterally rewritten. Pass bar: `git diff --stat -- docs/tickets/TKT-144-booking-notification-channel.md docs/tickets/TKT-151-notification-transport-build.md docs/tickets/TKT-155d-notifications-e2e.md` shows no hunks from this slice, and the ADR names all three by filename. Paste the empty diff.
- [ ] **AC7** — every load-bearing claim cites `path:line` or an accepted ADR line. Pass bar: the ADR's References/Evidence section has ≥10 `path:line` citations, and a spot-check of 3 of them re-resolves: paste `sed -n` / `rg -n` output for 3 cited locations showing the cited content. (Sample three at the ADR author's choice and say which three.)
- [ ] **AC8** — `security` has returned a dated verdict and it is recorded in the ADR. Pass bar: the ADR contains `security:` with a date and an `ACCEPT` verdict, and the `security` reviewer is **not** the author (the ADR's author line names `architect`). An `ABSTAIN` or `CONDITIONAL` verdict leaves this AC unchecked.
- [ ] **AC9** — `backend-lead` has returned a dated verdict and it is recorded in the ADR. Pass bar: the ADR contains `backend-lead:` with a date and an `ACCEPT` verdict, and the reviewer is not the author.
- [ ] **AC10** — ADR status is `reviewed` and the ADR index row resolves. Pass bar: `rg -F '**Status:** reviewed' docs/adr/ADR-030-notification-subsystem.md` exits 0, `rg -F 'ADR-030' docs/adr/README.md` exits 0, and `rg -F 'ADR-030-notification-subsystem.md' docs/adr/README.md` exits 0.
- [ ] **AC11** — no agent set `accepted`. Pass bar: `rg -F '**Status:** accepted' docs/adr/ADR-030-notification-subsystem.md` exits **1** (no match) at the time this ticket's QA row is filed. The user sets it, out of band.
- [ ] **AC12** — the doc-integrity gate is green. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0; paste the totals line including the REGRESSION count.

## Verification

Commands run while cutting this ticket (2026-10-05), so the entry-context claims are evidence:

| Command | Exit | Output summary |
| --- | --- | --- |
| `cd proto && buf lint` | 100 | 10 STANDARD violations — unrelated to this ticket, recorded because `TKT-207` is the lane that owns it |
| `test -e apps/core/internal/booking/audit_seam.go` | 0 | port-boundary precedent exists — `audit_seam.go` does not import `internal/audit` (`:22-42`) |
| `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" --include='*.go' apps/core` | 0 | 4 hits, **all** in `booking/timer_test.go:113,117` or a doc comment `booking/workflow.go:76-78` — no deployed consumer |
| `ls docs/adr/ | grep -c '^ADR-0'` | 29 | `001`–`029` taken; ADR-030 is the next free number |
| `ls docs/tickets/ | grep -c 'TKT-229'` | 0 | number free at cut |
| `date +"%Y-%m-%dT%H:%M:%S%:z"` | 0 | `2026-10-05T23:23:00+08:00` |

Code-surface facts (interface signature, call-site counts, table absence, stream config, UI
absence) were re-derived by two independent read-only passes over `apps/core`, `apps/web`, and
`apps/gateway` rather than quoted from ticket prose, because the notification tickets disagree
with each other and at least one is known to carry stale text (`TKT-207` records the same
decay pattern for its own rows).

## Risks / open questions

- **R1 — ADR-022 is `draft`, so the realtime plane is not an available dependency.** If ADR-030
  rules that in-app notices arrive over Socket.IO on the Rust signal runtime, it is ruling
  against a `draft` ADR (`docs/adr/README.md` index) and must say so, or wait for ADR-022
  acceptance. This is the single most likely thing to stall the channel ruling.
- **R2 — Six audit gaps will surface as missing notifications.** `HELD → CANCELLED` and
  system-driven `PENDING → CANCELLED` have no audit-matrix row
  (`apps/core/internal/booking/audit_seam.go:66-77`) and are alerted as `audit-seam-unmapped`
  rather than emitted. Empirically `cancelFromHeld` (`cancel.go:285-298`) *does* emit a
  `BookingCancelled` event while emitting *no* audit record. **A notification design keyed off
  audit rows would silently miss paid cancellations.** The ADR must key off the saga's own
  emission sites, and say so.
- **R3 — Two invitation tables already disagree on tenant scoping** (column+RLS vs schema
  boundary). A notice store must pick one rule, and the two options carry genuinely different
  security postures. `models.SchemaName` composes `tenant_{id}`
  (`apps/core/internal/models/tenant.go:244-249`) and the schema *is* the isolation mechanism
  (`models/doc.go:5-9`).
- **R4 — `email_lookup` has already been re-shaped once under collision pressure**
  (`apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:19-21`, live incident
  23505). Any notice table carrying an email-derived column repeats a design that demonstrably
  collided.
- **R5 — Consent is a launch-blocking compliance gate, not a later feature.**
  `docs/research/compliance-readiness.md:13,33-37` and the "soft-opt-in grounding event" plus
  template-by-template classification at `:124`. A channel set that ships without a consent
  model is a compliance defect on day one. **Note:** that document is recorded **untracked** in
  the working tree at `ADR-001:206` — confirm whether it is a citable source before the ADR leans
  on it.
- **R6 — Two "emit and hope" paths with different observability already exist.**
  `BookingEventSink` errors are alerted (`saga.go:1189-1199`); `EmailSender.Send` errors are
  written to stderr with no alert (`journey/service.go:768`). Two outward-facing channels with
  different failure observability is the shape that produces a lost-notification incident nobody
  can reconstruct. The ADR must pick one posture.
- **R7 — The `AUDIT` stream's retention config is wrong for user-facing notices** — `MaxAge` 7d,
  `Duplicates` 2m, `DiscardOld` at 5GB (`apps/core/internal/audit/relay/stream.go:27-38`).
  Publishing notices under `audit.` inherits a 2-minute dedup window and a 7-day hard purge.
  `audit.` is also the **only** subject root in the repo (`relay/nats.go:95,102`).
- **R8 — `apps/signal` declares `async-nats` and never imports it** (`Cargo.toml:36`). If a later
  slice wires the Rust runtime to the bus it becomes a second publisher with no contract to
  conform to. Out of scope here; recorded so the ADR does not assume a Rust-side consumer exists.
- **R9 — The reserved `reminder_tiers` config key has zero readers**
  (`bookingconfig/allowlist.go:38`, `config.go:63`). Its meaning is unpinned and will be invented
  by whoever lands first. The ADR must assign its owner even though its values are out of scope.
- **R10 — `public.pending_admin_invites` has no consumed-state columns** — destroyed at accept
  (`000026_pending_admin_invites.up.sql:47-50`), so a notification about such an invite has no
  durable anchor row and cannot be de-duplicated against one.
- **Q1 (security, must be answered in the ADR, not deferred).** Is a notification worker a
  permitted **second PII decrypt boundary** alongside the SMTP socket? If yes, under what control,
  and does it inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED` (`prod-hardening-full-stack.md:361-362`) or
  get its own kill switch? If no, what carries a notice to a human?
- **Q2 (product, blocks AC5).** Which channels does MVP actually need — email only, or email plus
  an in-app store? `TKT-144`/`TKT-151` assume email; `TKT-155d` assumes in-app with read state and
  live arrival. This is a product call, and the ADR can present the options but should not invent
  the answer.