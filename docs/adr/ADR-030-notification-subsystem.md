# ADR-030: Notification subsystem — domain model, channel set, recipient resolution, and the timer home

- **Status:** reviewed
- **Tags:** architecture, security, backend
- **Date:** 2026-10-05
- **Author:** architect
- **Linked tickets:** `docs/tickets/TKT-229-notification-subsystem-adr.md` (this ADR's ticket, design-only)
- **Depends on (accepted, unmodified by this ADR):** ADR-002 (Temporal, history privacy), ADR-004 (RBAC/RLS), ADR-007 (booking + scheduling), ADR-009 (transactional outbox), ADR-017 (`sub` lifecycle, email-link reset refusal), ADR-024 (audit storage + JetStream mirroring), ADR-025 (tenant-isolated identity)
- **Supersedes / amends:** see [Supersedes and Amends](#supersedes-and-amends) — `ADR-007:405-407` and `ADR-007:412-435` are superseded **by reference**; `ADR-002:22` is upheld for reminders and annotated as stale for slot-hold expiry. Neither file's body is edited.
- **License posture:** **no new dependency, tool, infra, or runtime.** No vendor, SMTP provider, queue product, or client library is named. Nothing here requires a row in `docs/architecture/license-policy.md`.
- **Naming collision, defused up front:** this ADR's "notification" is a **notice about a booking lifecycle event**. It is not `TKT-103b`'s tenant-admin **verification inbox** (`docs/tickets/TKT-103b-console-inbox.md:1`), which is a queue of pending policy approvals with no user-facing notice surface; and it is not `TKT-155d`'s **display**, which is the client half of the contract this ADR defines. Three artifacts, three names — a notice row, a verification inbox row, and a rendered notification — and they are never interchangeable.

## Purpose

Give the repository its **first** notification architecture. Today no notification design exists at any lifecycle state: ADR-007 §3.5 is a code sketch, not a design, and two `accepted` ADRs contradict each other on where a reminder is scheduled. This ADR decides what a notification **is**, which channels exist, how a recipient is resolved without quietly widening the single PII decrypt site, where a reminder timer lives, and how delivery fails — and it does so additively against its accepted predecessors.

**Audience** (`docs/adr/README.md:3` — the Audience is what review routing resolves against):

| Agent | Acts on what here |
| --- | --- |
| `security` | D3 (the PII decrypt boundary ruling), D8 (tenant isolation), D10 (consent/basis), D6 (rendering and log/trace hygiene) |
| `backend-lead` | D1 (domain model and port shape), D2 (channel mechanism), D4 (timer home), D5 (failure semantics), D7 (transport), D9 (observability) |
| `backend-dev` / the build lanes | every D-ruling, as the normative contract for the build ticket cut after acceptance |
| `database-lead` | D8 (the isolation rule for any notice state) and the two-invitation-table disagreement recorded there |
| `frontend-dev` | D2 (channel set), D11/R1 (arrival is polled, not pushed — and the live-region point) |
| `devops-lead` | D9 (alerts, counters), D3 (the kill switch), D11 (what must be running before any of it is observable) |
| `product` | D2's OPEN item — which channels are in the MVP set |
| `PM` | the handoffs in D11 and the tracking debt recorded in D10 |

## Context

### Five load-bearing problems

**P1 — two `accepted` ADRs contradict on where a reminder is scheduled, and both name reminders.**

`docs/adr/ADR-002-temporal-workflows.md:22` (accepted): "Lightweight delayed actions (reminder pings, slot-hold expiry, retry backoff) use **NATS JetStream** — Temporal is not used for these." `docs/adr/ADR-007-booking-scheduling-engine.md:405` (accepted): "Reminders are scheduled as separate workflow runs triggered by **Temporal timers**," with `ADR-007:407` fixing a workflow ID of `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`. ADR-007 itself records the conflict as unruled — "Temporal-vs-NATS timer home — needs architect ruling" (`ADR-007:825`) — and two build tickets are blocked on it (`docs/tickets/TKT-188-booking-crud-saga.md:40`, `docs/tickets/TKT-155d-notifications-e2e.md:74`). A third problem sits inside it: `ADR-007:407` keys on `{tenant_id}`, while ADR-007's own A6 rule says "Workflow IDs use the opaque `tid`, never the tenant slug" (`ADR-007:812`) and rejects "human-readable keys embedding emails/user-ids" (`ADR-007:813`). **The line that must be superseded is internally inconsistent with its own appendix**, independently of which timer home wins.

**P2 — the only existing notification "design" is fail-open.** ADR-007 §3.5 (`ADR-007:412-435`) builds the body as an inline Go ternary (`ADR-007:428`) and, on send error, logs and returns nil (`ADR-007:431`) — a dropped notice with a zero exit code. `docs/tickets/TKT-144-booking-notification-channel.md:48` already ruled the opposite and gave the reason: "A dropped reminder is recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident", rejecting "Fail-open with best-effort logging".

**P3 — two `draft` tickets named "notification" specify two different subsystems, and the server half of one is unowned.** `TKT-144-booking-notification-channel.md:28-31` and `TKT-151-notification-transport-build.md:21-25` specify a single pinned **email sender**. `TKT-155d-notifications-e2e.md:26` specifies a **notification display UI** with channel-bound rendering, "read/unread + empty states", and `:61` a "live-region for new arrivals" — while `:33` disclaims the server entirely ("No backend scope: contracts consumed, not built"). The `channel` attribute, the read state, and the live-arrival surface are owned by nobody, and no existing ticket's notion of "notification" contains them.

**P4 — recipient resolution collides with the repo's single documented PII decrypt boundary.** `BookingEvent` carries "deliberately no PII field" by design (`apps/core/internal/booking/saga.go:524-529`) and its `TenantScope` is an opaque kid whose "consumers must not read the event without applying it" (`apps/core/internal/booking/saga.go:537-539`). A notification consumer must therefore resolve an address **downstream of the bus**, from `encrypted_email`. But the standing invariant is decrypt-at-the-SMTP-boundary-only: "decrypt only at the SMTP boundary, never cache or log" (`apps/core/internal/journey/service.go:129-130`), restated at `docs/architecture/signup-fields.md:147` and `docs/architecture/prod-hardening-full-stack.md:271-273`. **Is a notification worker a permitted second boundary?** That is [Q1](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1), and it is the hardest ruling in this document. **Updated in review:** P4 also rested on the premise that a notification *can* resolve a recipient at all. It cannot, for an enrolled identity — see [D3's Phase A / Phase B ruling](#the-ruling-that-changed-in-review-there-is-no-resolvable-recipient-today).

**P5 — added in review: there is no resolvable recipient for an enrolled identity, and both reviewers found it independently.** P4 asked whether a notification worker may decrypt a recipient. It did not check that a recipient **exists to be resolved**. For an already-enrolled subject, none does: `bookings.created_by` is a tenant-local `sub` ([authz.go](/apps/core/internal/booking/authz.go) `:45-47`), `tenant_{tid}.users` has no address column ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:77-83`), and `000025:41-44` records that "**no stored anchor↔tenant join exists by design**" — the absence of the link *is* the unlinkability property ([tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:43-51`). The only `encrypted_email` for an enrolled identity is in the platform-global anchor, reachable only by a blind index that cannot be computed from a `sub`. **This was not in the first revision, and it invalidates D3's stated mechanism** — see [D3's Phase A/Phase B ruling](#the-ruling-that-changed-in-review-there-is-no-resolvable-recipient-today) and [the response to review](#response-to-review--round-1-2026-10-06). P4 and P5 together are why this ADR says the notification channel ships dark and names the schema change that un-darkens it.

### What exists to build on (re-verified in code, not quoted from ticket prose)

| Thing | State, as verified 2026-10-05 | Evidence |
| --- | --- | --- |
| `EmailSender` | exists, **too narrow**: `Send(ctx, to, subject, body string) error` — four positional strings, no channel, no template id, no dedup key, no priority, no recipient object | `apps/core/internal/journey/email.go:53-54` |
| Its implementations | exactly two — `NoopEmailSender` (`:71-76`), `SilentEmailSender` (`:83`). **Under the prod profile the resolver returns the silent one** unless `CSPRNG_EMAIL_NOOP_FORCE=1`, and `SilentEmailSender.Send` returns `nil` unconditionally | `apps/core/internal/journey/email.go:83,92` |
| `EmailSender` call sites | **exactly one** — post-insert in `CreateInvitation`; body assembled inline at `:746-750`, recipient from a three-branch fail-closed decrypt dance, `Send` at `:767` | `apps/core/internal/journey/service.go:767` |
| Delivery semantics there | **best-effort**: send failure writes stderr and the 201 is still returned | `apps/core/internal/journey/service.go:768` (the stderr write; `:769-770` are the closing braces the previous revision's range swept in) **and** `:773-774` (`storeOutcome(ctx, op, idemKey, 201, out)` / `return out, 201, nil` — the 201 itself, which `:768-770` does **not** carry) |
| Second SMTP site | **none** — no `net/smtp`, no mail client, no mail library in any `go.mod` | probed repo-wide |
| `BookingEventSink` | a **port**, not an implementation: "notification fan-out is TKT-144/TKT-151 and the audit sink mechanism is TKT-150, and this slice owns neither" | `apps/core/internal/booking/saga.go:553-563` |
| Its six emission sites | `saga.go:488-501` (Timer-B `HELD → EXPIRED`), `saga.go:1130-1142` (Timer-A `PENDING → EXPIRED`), `saga.go:1301-1312` (system `PENDING → CANCELLED` compensation), `cancel.go:203-217` (`cancelFromPending`), `cancel.go:285-298` (`cancelFromHeld`), `service.go:848-861` (provider confirm/reject) | as cited |
| Its failure posture | at-least-once with `EventID` dedup; **errors alerted and swallowed** (`event-sink-failed` at `saga.go:1195`, `event-sink-unavailable` at `:1191`), nil sink survivable, both reported as `EventPending` | `apps/core/internal/booking/saga.go:1189-1199` |
| Notice table | **none exists** — no `notifications`/`inbox`/`messages` table in any migration | probed all `apps/core/migrations/*.up.sql` |
| A sealed address for an enrolled identity | **none exists tenant-side.** `tenant_{tid}.users` is `id`/`display_name`/`wrapped_crk`/timestamps — no email column; `consumers` has no address and no link to `users`; `tenant_{tid}.ident` holds opaque verifiers and "**No code populates this table yet**". The only `encrypted_email` is `public.users.encrypted_email`, platform-global, RLS-gated on `app.current_tenant` | [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:113-136`; [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:41-44,77-83`; [membership.go](/apps/core/internal/models/membership.go) `:97`; [rls.go](/apps/core/internal/db/rls.go) `:91` — **this is D3's Phase A/B gate (P5)** |
| Reminder emitter | **does not exist**. `service.go:643-646` defers it to TKT-144/TKT-151 by name | `apps/core/internal/booking/service.go:643-646` |
| `AUDIT` stream | configured **for audit retention**: `MaxAge` 7d default, `MaxBytes` 5GB, `Discard: DiscardOld`, `Duplicates: 2m`, subjects `audit.>` | `apps/core/internal/audit/relay/stream.go:11,15,23-38` |
| Subject roots | `audit.` and `audit.platform.` are the **only** two in the repo | `apps/core/internal/audit/relay/nats.go:95,102` |
| A running consumer | **none.** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns `booking/timer_test.go:113,117` and a doc comment `booking/workflow.go:76-78`; [serve.go](/apps/core/cmd/core/serve.go) is 12 lines | as cited |
| `reminder_tiers` | a **writable, allowlisted, zero-reader** config key — accepted for `org_booking_policies`, mentioned in a surface comment, read by nothing outside its own allowlist test | `apps/core/internal/bookingconfig/allowlist.go:38`, `apps/core/internal/bookingconfig/config.go:63` |
| Realtime plane | Socket.IO v5 on the Rust signal runtime exists (`docs/architecture/webrtc-sfu.md:134-137`), **but ADR-022 is `draft`** | `docs/adr/README.md:42` |
| Notification UI / API route | **none** — no inbox, toast, `EventSource`, WebSocket, or socket.io client in `apps/web`; the only polling is onboarding status at `POLL_INTERVAL_MS = 3000` (`apps/web/src/app/onboarding/complete/page.tsx:43`); no notification route in the gateway (controllers are `v1`, `v1/audit`, `v1/auth`) | as cited |

### Design consequences of that surface

Three facts drive most of what follows, and each is load-bearing:

1. **`EmailSender` cannot express a notification.** Four positional strings cannot carry a channel, a template id, a dedup key, or a recipient object, and `TKT-151:23` requires "unknown template → refuse" — which needs a template id. The interface must widen, and because a widening interface is a breaking change to every implementor, this is a `backend-lead` build item with an owner, not an implementation detail of this ADR.
2. **The landed prod posture is not merely fail-open — it is silent.** `SilentEmailSender.Send` returns `nil` for every call (`email.go:83`) and the prod profile selects it (`email.go:92`), so a notification sent through today's sender in production **succeeds, unobservably, having gone nowhere**. That is a stronger statement than "stderr only" and it is why [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) cannot adopt either landed posture unchanged.
3. **Nothing is deployed.** No Temporal worker, no `BookingEventSink` consumer, no notice store. Any ruling here is a contract for code that does not exist yet, and the design must not assume a running pipeline — nor may it assume the bus is reliable enough to be the source of truth.

## Decision

### D1 — What a notification is

**Ruling.** A notification is a **derived, tenant-scoped, recipient-addressed, template-keyed dispatch record**. It is not a copy of domain state, not an inbox, and not a workflow. Three separable layers, and only the first two exist at MVP:

| Layer | What it is | Owner | Lifetime |
| --- | --- | --- | --- |
| **Trigger** | one of **seven** trigger sources: the saga's six `BookingEvent` emission sites, **plus D4's level-triggered reminder query** (which is *not* an emission site) | `booking` (landed, for the six) + this ADR (for the seventh) | instant, at-least-once, deduped on `TriggerRef` |
| **Intent** | `(tenant, recipient-anchor, channel, template_id, fact-map)` — the notification proper | this ADR (new) | durable; the only server state MVP requires; **retention-bounded** (D6) |
| **Attempt** | one delivery attempt for one (intent, channel) | this ADR (new) | durable; the reason nothing is lost silently |
| **Notice** | a user-visible stored item with a read flag | **deferred with D2's in-app channel** | — |

#### Identity — ONE closed union, rewritten in review

 `(TenantScope, TriggerRef, Channel, TemplateID)`, where `TriggerRef` is a closed enumerated union that **carries the discriminator**:

```
TriggerRef ∈ { booking:{id}:expired:{from}:{reason}      // saga.go:488 / :1130 — reasons
             , booking:{id}:cancelled:{from}:{reason}    // cancel.go:203 / :285 / saga.go:1301
             , booking:{id}:confirmed:{from}:{reason}    // service.go:848 (confirmAction)
             , booking:{id}:released:{from}:{reason}     // service.go:848 (rejectAction)
             , reminder:{booking_id}:{template_id} }      // D4's level-triggered query
```

**The union must be injective over all seven emissions, and `{from}` is the third term because `{reason}` alone is not a discriminator** (`backend-lead` round 2, F1 — blocking, and accepted in full). [settlement.go](/apps/core/internal/booking/settlement.go) `:82` is `ReasonCancelByConsumer = ReasonConsumerCancel`, and `ReasonConsumerCancel = "consumer-cancelled"` (`:62`), so **the two constants are the same string**. Two emission sites therefore collide on the union as first folded:

| Site | Edge | `Reason` | `Refunded` / `RefundID` | `booking:{id}:cancelled:{reason}` |
| --- | --- | --- | --- | --- |
| [cancel.go](/apps/core/internal/booking/cancel.go) `:203-217` (`cancelFromPending`, `refunds: false`, `cancel.go:81`) | `PENDING → CANCELLED` | `consumer-cancelled` | none | `booking:{id}:cancelled:consumer-cancelled` |
| [cancel.go](/apps/core/internal/booking/cancel.go) `:285-298` (`cancelFromHeld`, `refunds: true`, `cancel.go:83`) | `HELD → CANCELLED` | `consumer-cancelled` | **full refund + `RefundID`** | **the same string** |

`{id}`, `Channel`, and `TemplateID` are identical (one "booking cancelled" template, which this section itself asserted), so the dedup key was identical — and the pair it failed to separate is the paid cancellation `:105` and `:116` call "the single most consequential event a customer can receive". **`Reason` was turning out to be exactly as collapsing as the `EventID` B2 removed.**

**`{from}` is the right fix, and the producer's own comment says why — it is not a guess.** [settlement.go](/apps/core/internal/booking/settlement.go) `:58-60`: "The money effect depends on the **ORIGIN state, not on this code**: out of `PENDING` there is nothing to refund, out of `HELD` there is a full one." So for exactly this pair `Reason` is *documented by its author* as **not** carrying the money distinction, and `From` is the field that does. The same holds for expiry: [saga.go](/apps/core/internal/booking/saga.go) `:74-76` says the two expiry paths "are distinguishable by `Expiry.Reason` **and by whether a refund rode along**" — both. Carrying `{from}` on all four booking arms is therefore injective over the full map, at no new-field cost (`From` is already on the wire, D7 below):

| Site | Edge | `From` | `To` | `Reason` | Collides? |
| --- | --- | --- | --- | --- | --- |
| [saga.go](/apps/core/internal/booking/saga.go) `:488-501` Timer-B | hold expiry | `HELD` | `EXPIRED` | `hold-expiry` | — |
| [saga.go](/apps/core/internal/booking/saga.go) `:1130-1142` Timer-A | pending expiry | `PENDING` | `EXPIRED` | `pending-expiry` | — |
| [saga.go](/apps/core/internal/booking/saga.go) `:1301-1312` | slot lost | `PENDING` | `CANCELLED` | `slot-lost` | — |
| [cancel.go](/apps/core/internal/booking/cancel.go) `:203-217` | cancel, unpaid | `PENDING` | `CANCELLED` | `consumer-cancelled` | — |
| [cancel.go](/apps/core/internal/booking/cancel.go) `:285-298` | cancel, refunded | `HELD` | `CANCELLED` | `consumer-cancelled` | **separated by `{from}`** |
| [service.go](/apps/core/internal/booking/service.go) `:848-861` (`confirmAction` `:703-708`) | provider confirms | `HELD` | `CONFIRMED` | `provider-approved` | — |
| [service.go](/apps/core/internal/booking/service.go) `:848-861` (`rejectAction` `:709-715`) | provider rejects | `HELD` | `RELEASED` | `provider-rejected` | — |

**One unit, two counts, both stated so a reader is not confused by them.** There are **six emission _sites_** — the last of which emits **two** events, because `confirmAction` and `rejectAction` share one body at `service.go:848-861` — so there are **seven emissions**. "Seven trigger sources" below counts sites plus D4's query; the union has **five arms**. Neither number is wrong; they count different things, and this table is the join between them.

**Severity, restated accurately rather than carried over.** F1 is **latent, not live**, and the mechanism is worth stating precisely because the first revision cited the wrong line for it: the one-winner property is enforced on the **write**, by a conditional `UPDATE … WHERE id = ? AND status = ?` ([bun_store.go](/apps/core/internal/booking/bun_store.go) `:199-206`) whose own comment says "`WHERE status = ?` is what makes a double-apply impossible without a lock: the loser of any race matches zero rows" (`:188-189`). This section previously cited [saga.go](/apps/core/internal/booking/saga.go) `:1176-1182` for it; that is `expirySkip`, a **read-back** idempotency check on the expiry path, which is real but is not the CAS and does not cover `cancel`. (`backend-lead`'s round-2 block repeated the same locator, so the correction is recorded here rather than in the append-only review section.) **A store property is not a contract the notification layer may depend on**, exactly as B2 argued — and note it protects against *two winners*, not against the durable key silently failing to *distinguish* two triggers whose fact maps differ, which is the half F1 is about.

**Why the first revision's `(TenantScope, TriggerEventID, Channel, TemplateID)` was wrong, and it is a real defect rather than a nicety** (`backend-lead` B2). It read the saga's `EventID` as a *trigger* key. The producer says the opposite in its own comment: [service.go](/apps/core/internal/booking/service.go) `:618-623` — the two paths that can end a booking the same way "**converge on ONE id per (booking, terminal state) instead of inventing a second key per trigger**" — restated at [saga.go](/apps/core/internal/booking/saga.go) `:74-76`: the two expiry paths "are distinguishable by `Expiry.Reason` and by whether a refund rode along, **never by the event name**". Concretely, [BookingExpiredEventID](/apps/core/internal/booking/saga.go) `:1149-1151` is called from **two** sites (`saga.go:489` hold-expiry, `saga.go:1131` pending-expiry) and [BookingCancelledEventID](/apps/core/internal/booking/saga.go) `:1154-1156` from **three** (`saga.go:1302` slot-lost, [cancel.go](/apps/core/internal/booking/cancel.go) `:204` cancel-by-consumer, `:286` consumer-cancel). **`EventID` is a replay key, not a trigger key**, and under the old tuple distinct triggers collapsed whenever they resolved to the same `template_id` — which "booking cancelled" is exactly the template two of those three share. No notice is lost *today* only because the store's transition write admits one winner per booking — the conditional `UPDATE … WHERE id = ? AND status = ?` at [bun_store.go](/apps/core/internal/booking/bun_store.go) `:199-206` — and **that is a property of the store, not a contract the notification layer may depend on.** `Reason` is the discriminator the producer already publishes and D7 already puts on the wire, so the fix costs no new field.

The seventh trigger is **not an emission site** and is listed separately so a reader does not go looking for a seventh call site: a reminder is derived by a query, so its `TriggerRef` is built by the reconciler. **D4's competing identity `(TenantScope, booking_id, template_id)` is deleted and derived from this union** — one table, one identity, one ADR.

**The design keys off the saga's emission sites, never off audit rows — and this is load-bearing.** Two of the six sites emit an event while emitting **no** audit record: `cancelFromHeld` (`apps/core/internal/booking/cancel.go:285-298`) is `HELD → CANCELLED`, the paid cancellation, and `apps/core/internal/booking/audit_seam.go:66-77` names both it and the system-driven `PENDING → CANCELLED` as edges with **no matrix row to emit into** — the seam is still *called*, so the miss is refused and alerted (`alertAuditSeamUnmapped`) rather than silently absent. **A design keyed off audit rows would silently miss every paid cancellation**, which is the single most consequential event a customer can receive. Concretely: `cancel.go:285-298` transitions the row, refunds through the payment port, and emits a `BookingCancelled` with `Refunded: true` and a `RefundID` — the exact event a customer most needs to hear about, and the exact event with no audit row behind it. The trigger layer is therefore bound to `BookingEvent`, and `emit`'s existing `EventPending` outcome (`saga.go:1184-1199`) is the designated detector for a trigger that never arrived.

**Server-side state: yes, and it is the point.** Two durable records, both keyed by the identity above. Without them the system has the one property it must not have — a notice that nobody can tell was sent, was not sent, or was sent twice. This is what replaces ADR-007 §3.5's `log.Error(...) → return nil`: that sketch leaves no way to distinguish "delivered" from "dropped", which is why it is fail-open in substance and not only in shape.

**What a notification is not.** It is not a credential and carries none. A booking reminder or confirmation may reference an authenticated surface; it must never carry a bearer capability, because a notice that grants authority is a credential-delivery channel, and `ADR-017:64` rejects exactly that shape ("email-link reset is rejected as account-takeover-by-email"). This does **not** reach invitations: a tenant-scoped, single-use, time-bounded invitation token is a separately settled class (`ADR-025:69` — tenant-bound invites live in the tenant's own `invitations` row; `apps/core/migrations/000025_tenant_identity.up.sql:117`) and is out of this ADR's scope. The line drawn here is: **booking notices carry no capability; invitation notices carry the already-accepted capability, unchanged.**

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Notification = a `BookingEvent` consumer with no state (bus in, mail out) | Nothing survives a worker crash, so a dropped notice is indistinguishable from a delivered one — the exact defect D5 exists to remove. The saga can afford this because it reports `EventPending` to a caller; a worker has no caller. |
| Notification = an audit consumer | Two of six emission sites emit no audit record (`audit_seam.go:66-77`); the design would miss every paid cancellation. Ruled out on evidence, not on preference. |
| Notification = a durable inbox row from day one | It presupposes a UI and a read-state surface that D2 defers, and it makes MVP carry the PII-storage burden of a store nobody reads. The dispatch record delivers the durability that is actually needed; the inbox is separable later. |
| Key the intent on the recipient's email address | Repeats the design that already collided once under pressure — `email_lookup` had to be re-shaped from global-unique to per-tenant-partial after live incident 23505 (`apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21`). Also puts PII in a dedup key, which `ADR-007:813` rejects. |

### D2 — The channel set

**Ruling.** Channels are an **extension point behind one interface**, and the MVP set is decided here except for one OPEN product item, named as such. A channel is added by implementing one interface and declaring one purpose — never by branching inside a sender.

| Channel | Decision | Carrier today | Basis |
| --- | --- | --- | --- |
| **Email** (transactional, per-tenant sender identity) | **MVP** | `EmailSender` exists (`journey/email.go:53-54`), one call site (`journey/service.go:767`); the shape is pinned by two tickets | `TKT-144:28-31`, `TKT-151:21-25`; the only channel with landed code and a specified sender contract |
| **In-app notice store** (server half) | **deferred** — contract specified here (D1, D8), build deferred | none — no table, no route, no UI | `TKT-155d:26,51,61` presupposes it while `TKT-155d:33` disclaims the server; the mechanism is channel-agnostic so deferring costs no rework. **OPEN — see below** |
| **SMS** | **deferred** | none | [email.go](/apps/core/internal/journey/email.go) `:24` — the delivery-seam package header lists "SMS channel" among its own explicit follow-ups, alongside "real SMTP/SES/vendor transport … templates/HTML, retry/bounce": the channel is *named as a known follow-up of this very seam*, which is the on-point and in-domain basis. **Corrected in review:** the first revision cited [mfa.md](/docs/architecture/mfa.md) at a locator one line off, and the citation was a **category error** besides — the quoted text sits under "## 1. Factor class: asymmetric only" and is a statement about **second factors** ([mfa.md](/docs/architecture/mfa.md) `:50-51`: "The only admitted second factor is a **WebAuthn credential**. No TOTP, no email OTP, no SMS, no push approval"), so it says nothing about SMS as a *notification channel* |
| **Push / mobile** | **deferred** | none | `docs/architecture/chat-messaging.md:181` — "No push. A chat client would poll." No push plane exists and [R1](#r1--adr-022-is-draft-so-the-realtime-plane-is-not-an-available-dependency) rules push out of scope |
| **WhatsApp / other IM** | **deferred** | none | No vendor, no credential posture, no license clearance — out of scope by `docs/tickets/TKT-207`'s identical exclusion (a pin is an ADR decision, a vendor is an adoption decision with a license check, `docs/architecture/license-policy.md`) |
| **Outbound webhook** | **deferred** | none | A different contract class: durable retry, backpressure, signed payloads, replay, and per-endpoint secret custody. It would need its own ADR, and `TKT-144`'s scope is the sender, not a fan-out protocol |

#### Q2 — the MVP set is a product call, presented not invented

Two coherent MVP sets exist. This ADR does **not** choose between them.

| | **Option A — email only** | **Option B — email + in-app store** |
| --- | --- | --- |
| MVP ships | transactional email for the six saga sites | the same, plus a server-held notice store with read state |
| Server state added | dispatch record only (D1) | dispatch record + notice store (both need D8's isolation rule) |
| PII surface | one decrypt boundary (D3) | unchanged — the store is keyed on `(tenant, sub)`, never an address (D3, D8) |
| What it unblocks | `TKT-144` + `TKT-151` as written | `TKT-155d:26,51,61` in full, incl. read/unread |
| What it defers | the whole display question, and `TKT-155d`'s ACs stay unimplementable | nothing on display |
| Cost of choosing it | if product later wants B, the notice store is additive to A — no rewrite | if product never wants B, the store is a PII-holding table nobody reads, and D8's rule has to hold for nothing |

**Ruling on the parts that are mine, deferral on the part that is not.** The in-app row is marked **`deferred`** because deferral is this ADR's own reversible call and it is the repo's demonstrated default: `chat-messaging.md:181` and `mfa.md:50-51` both refuse channels on exactly this reasoning, and `TKT-229`'s own decision log records that designing the union is rejected because "MVP scope is not the ADR's to invent". **What product must rule** is whether the in-app store is promoted into the MVP set. Promoting it is a **one-line amendment to this table plus a build ticket**; nothing in D1, D3, D5, D6, D7, D8, or D9 has to change, because all of them are stated per-channel rather than for a single channel. That property — the ruling is stable under either answer — is the reason the deferral is safe to record now. **One boundary on the claim, added in review:** it is stable for **Q2** and it is **not** stable for the SMS row, which is why that row carries its own note (below).

**What is settled regardless of Q2**, so neither answer leaves a hole: the channel interface's required members (D1 identity, D5 attempt outcome, D6 template, D9 metrics), consent/basis per template (D10), and the isolation rule for any channel that keeps state (D8).

**Why "stable under either answer" does not extend to SMS** (`security` change 5). SMS promotion is **not** a second row of the same interface with a different carrier. A phone number is a **separate PII class**: a different L3 key (`pii-phone`, not `pii-email`), a separate retention profile, a separate consent surface, and a separate carrier-telemetry exposure (delivery receipts, handset identifiers, network metadata — none of which an SMTP send has). **It therefore needs a second kill switch**, and D3's own blast-radius argument for refusing to fuse `CSPRNG_PII_SMTP_DECRYPT_ENABLED` applies with *more* force to a second channel on a second key: one bit cannot gate two PII classes with different exposure profiles. So the SMS row's deferral is stable; its **promotion is not** a config change — it is a D3 amendment, a D10 consent amendment, and a new switch. Recorded so "stable under either answer" is not read as covering SMS.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Email **and** in-app, decided here | Q2 is product's. Inventing it here is the exact "ADR silently picks a side" failure `TKT-229` P3 exists to prevent. |
| Email only, stated as final | Ignores `TKT-155d`'s presuppositions and leaves two of its tickets unbuildable with no recorded reason — the status-quo defect. |
| The union of all six rows as "MVP" | Six channels means six consent bases (D10), six sets of failure semantics (D5), and six retention stories, for a product that has no notice surface at all (`apps/web` has none). |
| A generic "channel string" on one record with a per-channel JSON blob | Reintroduces the ambiguity D1 removes: the blob is where tenant isolation, dedup, and read state go to become unenforced. Each channel gets a typed port; the union lives in the code, not in a JSON column. |

### D3 — Recipient resolution and the second PII decrypt boundary (Q1)

**The plain answer to Q1 — unchanged.** **Yes: a notification worker may resolve and decrypt a recipient, and doing so does not make it a second boundary.** `security` ruled the recorded branch **PERMITTED** on 2026-10-06 — the branch does **not** fire, Q2 is not forced to in-app-only, and email is not deferred with it. The invariant is not "one component may decrypt"; it is "plaintext email exists only at the SMTP socket, and nowhere else" (`apps/core/internal/journey/service.go:129-130`, quoted verbatim below). A worker whose only plaintext operation is handing an address to the SMTP transport satisfies that invariant. **The worker gets its own kill switch** — `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED`, default off under the prod profile, fail-closed when off — and does **not** inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED` ([why](#why-the-switch-is-its-own-and-not-inherited)).

#### The ruling that changed in review: there is no resolvable recipient today

> **Ruling, stated plainly because the build lane needs it before it writes code:**
> **No MVP notification has a resolvable recipient until `tenant_{tid}.users` carries a sealed address. That column does not exist, and the schema forbids the two things that would let the design pretend otherwise.**

D3 as first drafted said the resolver reads `encrypted_email` *"inside the tenant scope"* (`ADR-030:159`, prior revision). **That premise is false against the accepted schema**, found independently by `backend-lead` (B1) and `security` (change 1), from opposite directions. Verified here before accepting it — every row below was re-derived from source in this pass:

| Table | Schema | Carries an address? | Source |
| --- | --- | --- | --- |
| `bookings` | `tenant_{tid}` | No. `CreatedBy string` is a **tenant-local `sub`** | [tenant.go](/apps/core/internal/models/tenant.go) `:89-108`; [authz.go](/apps/core/internal/booking/authz.go) `:45-47` — "UserID is the tenant-local opaque sub: the audit actor id, never a global-sub join" |
| `consumers` | `tenant_{tid}` | No — no email, no `sub`, no link to `users` at all | [tenant.go](/apps/core/internal/models/tenant.go) `:162-170` |
| `users` (`TenantUser`) | `tenant_{tid}` | **No** — `id`, `display_name`, `wrapped_crk`, two timestamps | [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:113-121`; rendered DDL [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:77-83` |
| `ident` (`TenantIdent`) | `tenant_{tid}` | The only tenant-scoped `sub` — and "**No code populates this table yet — model + table only**" | [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:128-136`, `:124-127` |
| `invitations` (`TenantInvitation`) | `tenant_{tid}` | **Yes** — `encrypted_email BYTEA` | [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:121`; [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:173` |
| `users` (`public.User`) | **`public`** | Yes — `encrypted_email` | [membership.go](/apps/core/internal/models/membership.go) `:97`, frozen to 5 columns by [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:37-43` |

**And the reason there is no join is a decision, recorded three times, not an omission.** [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:41-44` (SHAPE NOTES): "`users.id` UUID PK … **NO email_lookup column (the anchor owns blind-index routing — duplicating the tag per tenant would persist a cross-tenant correlator; no stored anchor↔tenant join exists by design)**". Restated at [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:43-51`: "There is deliberately NO stored anchor↔tenant join: **the absence of the link IS the unlinkability property.**"

So `(TenantScope, subject-ref)` has **no path to a ciphertext** for an already-enrolled identity, and the design's own P4 premise (`BookingEvent` carries no PII by design) means it is not permitted to acquire one by widening the event.

**Two corrections to the reviewers, on evidence.** Both reviewers' readings are right about the gap and slightly wrong about the shape of the fix:

- **`security`'s closing phrasing is wrong about which guard applies.** `anchor_test.go` guards **`public.users`**, not the tenant-scoped `users` — its allowlist is the 5 columns of [membership.go](/apps/core/internal/models/membership.go) `:92-100`, and a `sub` or any other accretion there fails the build ([anchor_test.go](/apps/core/internal/models/anchor_test.go) `:109-126`). It does **not** block adding a sealed column to `tenant_{tid}.users`. What [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:41-44` forbids on the tenant table is specifically **`email_lookup`** — the blind-index *tag*, whose reason (a byte-identical HMAC tag replicated across N schemas is a cross-tenant correlator at rest) **does not transfer to a ciphertext**, because a ciphertext carries no index and is not comparable across schemas. (I originally wrote "a ciphertext sealed under the tenant's own key, which is not decryptable without that tenant's DEK"; **that clause was false** and round 2 killed it — see [Phase B's key class](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver). The *correlator* argument stands on its own and does not need it.) And the accepted schema **already sanctions the pattern**: `tenant_template.invitations.encrypted_email` ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:121`) is a tenant-scoped sealed address. So the honest statement is not "which the guard currently forbids" — it is that the correct shape is **already accepted for the pre-identity row and simply was not built for the enrolled row**.
- **`backend-lead`'s proposed join chain is broken by design, not merely hazardous.** B1 proposed the reachable chain `bookings.created_by` → `public.opaque_records.sub` → `public.users.encrypted_email`. For an enrolled C-side or B2 subject that chain does not exist: a tenant-local `sub` is **fresh per enrollment** and never ported ([tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:77-86`: "The legacy global `sub TEXT PRIMARY KEY` on `public.opaque_records` is **the shape forbidden here**"), and `public.opaque_records` was **demoted** — it "serves operator/B1 verifiers only; C-side reads `tenant_{id}.ident`" ([opaque_record.go](/apps/core/internal/models/opaque_record.go) `:57`). This matters: the reviewer called it "implementable but defensible"; it is **not implementable**, which removes the only argument for taking it.

#### The ruling: two phases, and Phase A ships dark

**Phase B (the destination) — a tenant-scoped sealed address.** A `encrypted_email BYTEA` column on `tenant_{tid}.users`, sealed under **the platform-global L3 `pii-email` Transit key** — the same key every `encrypted_email` in this repository already uses — mirroring [TenantInvitation](/apps/core/internal/models/tenant_identity.go) `:173`. Under it, D3's original claim becomes **true for the first time**: resolution is a read of the tenant's own schema, inside the tenant's transaction, and "the worker is not a second boundary" is a statement about a tenant-schema read. **This is a schema change and it is not this ADR's to build.** Owner **`database-lead`**, chain per [migration-policy.md](/docs/architecture/migration-policy.md) §1 (Bun model → register in `TenantModels()` → `migrate diff` SQL → model + SQL in one commit). `TKT-125` Phase 0 already owns the "Phase-0 PII column names are TBD" gate ([saga.go](/apps/core/internal/booking/saga.go) `:527-528`) and is the natural home; `ADR-025` remains the authority that the anchor does not accrete.

#### Phase B's key class: L3 `pii-email`, and what it does **not** deliver

> **Ruling, stated plainly because both reviewers independently found the document contradicting itself here: Phase B reuses the existing platform-global L3 key. It delivers tenant-scoped _routing_, not tenant-scoped _confidentiality_. The "not readable outside its tenant" justification is deleted, and the confidentiality upgrade is re-owned away from `database-lead` to `security`.**

This section replaces a claim that appeared in **four** places with four different key classes. `backend-lead` B1′ and `security` change 1 found the same defect from opposite directions; both were verified against source before this ruling was written, and the verification is below rather than asserted.

| Layer | Protects | Held by | **Never sees** |
| --- | --- | --- | --- |
| **L2 tenant/org keys** | stored PII, booking fields, doc envelopes | tenant scope via Vault Transit | platform operators, other tenants/orgs |
| **L3 platform keys** | system-wide secrets, service tokens, infra creds | platform ops via SOPS/age | **tenants**, app clients |

([crypto-layers.md](/docs/architecture/crypto-layers.md) `:26-27`.) "The tenant's own **L3** key" is therefore not a thing by construction: an L3 key is by its own row the key *tenants never see*. **What the repository actually has** is not a matter of interpretation — four independent records, three of them in code and one in a migration, all saying the same thing:

| Record | Says |
| --- | --- |
| [email_encrypt.go](/apps/core/internal/openbao/email_encrypt.go) `:14-15` | `emailEncryptMount = "pii"`, `emailEncryptKeyName = "pii-email"` — **one** key, `pii/keys/pii-email` (`:21-23`), with no tenant scoping in its path |
| [pii.go](/apps/core/internal/authz/pii.go) `:81-83` | the port's own doc comment: "computes **L3** AES-GCM ciphertext from a normalized email via the separate `pii-email` Transit key" |
| [b1.go](/apps/core/cmd/admin/b1.go) `:187-188` | "EncryptEmail seals the folded email to **L3** AES-GCM ciphertext via the pii-email Transit key" |
| [000026](/apps/core/migrations/000026_pending_admin_invites.up.sql) `:45-47` | "email + email_lookup + encrypted_email … ciphertext = the **L3 `pii-email` payload** decrypted at the send call" |

**And there is no tenant binding in the ciphertext.** `EncryptEmail` ([email_encrypt.go](/apps/core/internal/openbao/email_encrypt.go) `:59-75`) sends `{"plaintext": …}` and **nothing else** — no `context`, therefore no Transit AAD binding to a tenant, in direct contrast to the paths that *do* bind one: [transit.go](/apps/core/internal/openbao/transit.go) `:200-208` `WrapDEK(slug, plaintextDEK, context)`, and [kek.go](/apps/core/internal/openbao/kek.go) `:99` and `:136`, which pass `kid.String()` as `context`. The per-tenant key *grammar* exists — [kid.go](/apps/core/internal/openbao/kid.go) `:45`, `tenant/{tid}/org/{oid}/deks/{purpose}/v{n}` — but **no code seals email under it**, and `DeriveDEKWrappingKey` ([kid.go](/apps/core/internal/openbao/kid.go) `:207`) has no production caller at all: `rg DeriveDEKWrappingKey apps` returns the definition and one `_test.go` copy.

**So, honestly: the L2 reading is not merely unbuilt, it is unavailable.** A per-tenant email DEK would need all of the following, none of which exists anywhere in the tree:

1. **A new L2 purpose.** L2's purposes are "fixed and few (identity, storage, audit, booking)" ([crypto-layers.md](/docs/architecture/crypto-layers.md) `:44`); a PII/email purpose is not among them.
2. **A DEK-based encrypt/decrypt helper.** [kek.go](/apps/core/internal/openbao/kek.go) offers `WrapDEKForPurpose` (`:89`), `UnwrapDEKForPurpose` (`:126`), and `ReadTRK` (`:171`) — it wraps and unwraps a DEK but **never encrypts data with one**. `rg 'EncryptWithDEK|DecryptWithDEK|EncryptData|DecryptData' apps/core` returns no matches. The nearest existing thing is `Encrypt(slug, plaintext, context)` at [transit.go](/apps/core/internal/openbao/transit.go) `:314`, and that one is **forbidden as a data path by the layer doc itself** — "per-purpose KEKs … wrap DEKs and **never wrap data directly**" ([crypto-layers.md](/docs/architecture/crypto-layers.md) `:46-47`) — and it has no production caller either (only `openbao_test.go:330,337`).
3. **A new write path in the enrollment ceremony.** The sole producer of a sealed address today is [enrollment_bun.go](/apps/core/internal/authz/enrollment_bun.go) `:217`, writing `public.users`.

**What Phase B therefore buys, stated without inflation.** It is a **tenant-schema read with no stored anchor↔tenant join** — the routing is tenant-scoped, and the schema boundary does the isolating. That is a real gain over the anchor read and it is *why* "the worker is not a second boundary" becomes true by construction rather than by assertion. What it does **not** buy is any confidentiality property the `public.users` ciphertext lacks: under L3 `pii-email`, one platform key reads every tenant's row, so the Phase-B ciphertext's confidentiality profile is **identical to the ciphertext it was chosen over**. The unlinkability claim is unaffected and is the one that matters here, because it rests on the *absence of a join* ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:41-44`), not on key separation.

**What `tenant_template.invitations.encrypted_email` is precedent for.** A **column**. It is not precedent for a key, and `backend-lead`'s round-2 distinction is the right one: [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:166` says "No code populates this table yet — model + table only", and there is no `INSERT` into a tenant `invitations` table anywhere in the repository — the only invitation-address writer is [bun_repo.go](/apps/core/internal/authz/bun_repo.go) `:290`, and it writes **`public`.invitations** under the platform L3 key. So the precedent licenses DDL and nothing about custody. **No ruling in this ADR rests on it for a key property.**

**Ownership, corrected — this is the part that decides an estimate.** A `database-lead` ticket may add the column and register the model; that is genuinely all it takes to make Phase B function under L3. The **key** was assigned to nobody, and `security`'s finding is that it must be assigned to somebody or explicitly declined. It is **not** part of Phase B's scope, and this ADR records it as a named, separate deferral: **R11b, owner `security`** — if the repo ever wants tenant-scoped confidentiality for stored email, that is a new L2 purpose plus a new DEK helper plus a new enrollment write path, with `TKT-125` as the prerequisite and a place in `docs/architecture/key-hierarchy-lifecycle.md`. **Phase B does not wait on it and must not be re-scoped to include it.** The one thing Phase B must **not** do is claim a confidentiality property it does not have; that is why the justification above is the row-locality one.

**Phase A (day one) — no recipient, stated rather than engineered around.** Until Phase B lands, **every enrolled-recipient booking notice terminates `SUPPRESSED{recipient-unresolvable}`** (D5's vocabulary, D9's counter). Nothing decrypts, no platform-global read occurs, no anchor access is created, and the machinery — dispatch record, attempt record, template resolution, isolation, transport posture, kill switch — lands and is tested. **This is a deliberate, visible incompleteness rather than a defect**, and the reason is that the alternative used to look like completeness: reading the anchor.

| Option | Verdict | Why |
| --- | --- | --- |
| **Tenant-scoped sealed address** (`tenant_{tid}.users.encrypted_email`) | **ADOPTED as the destination (Phase B)** | The one shape the accepted schema already licenses for a tenant-scoped sealed address (`tenant_template.invitations`, [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:121`); makes the one-boundary claim true rather than asserted, because resolution becomes a tenant-schema read. **Adds no cross-tenant correlator, and the reason is the join's absence — not key separation:** the column is stored under the platform L3 `pii-email` key ([key ruling](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver)), so its confidentiality profile is identical to the `public.users` ciphertext it was chosen over. Owned by `database-lead`; gates the recipient path, not the subsystem. |
| **Blind-index read from `public.users`** | **REJECTED — and it is not merely inadvisable, it is unreachable** | The anchor is reachable only by exact match on `email_lookup` ([ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) §6, `:75`), and **an email address's blind index cannot be computed from a `sub`** — computing it needs the plaintext address, which the design has forbidden itself from carrying ([saga.go](/apps/core/internal/booking/saga.go) `:524-529`). It would also make the worker a **new, unnamed holder of anchor access** inheriting [ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) `:75`'s residual ("B1/operators with anchor access can map email→tenancies"). Adopting it would resolve the reachability gap by creating the exposure gap — strictly worse than shipping dark. |
| **Defer recipient-bearing notifications entirely** | **ADOPTED as the Phase-A posture** | The build is not deferred — the intent/attempt/transport/isolation machinery is exactly the same work, and Phase B is a schema addition behind it, not a rewrite. What is deferred is *mail to enrolled subjects*, and the deferral is **counted and alerted** ([D9](#d9--observability-and-the-no-silent-loss-rule)), never silent. |

**What this costs, stated rather than absorbed.** A Phase-A deployment mails nothing to a consumer, provider, or admin, and `notification_suppressed_total{recipient-unresolvable}` is the counter that says so. A builder who is not told this will "resolve" it by reading the anchor — and the first revision's answer was that the guard stopping them would be a *documentation* convention rather than a build failure. **`security` ruled that answer insufficient and that ruling is accepted**: ship-dark plus an unenforced prohibition is the one shape in which this decision degrades into theatre. So the prohibition is now [guard (d)](#rule-2-as-a-construction-requirement-not-a-comment) — build-failing, with its own blindness check **reproducing the bypass chain rather than one of its steps** ([the chain fixture](#the-bypass-chain-as-the-blindness-check)) — and the counter is the second line of defence rather than the only one. Both are stated because neither alone suffices: **the counter fires when no recipient resolves and stays silent when a builder resolves the *wrong* one successfully**, so on its own it is not a control. **And the guard's phase is stated, because "we already have one" is the reading that loses the Phase-B race:** under Phase A it has nothing to police, and under Phase B it is a **precondition** — the chain is unreachable while there is no resolver and becomes reachable the moment Phase B adds one ([why](#guard-ds-fail-condition-is-a-closed-enumeration-not-a-list-of-forms)).

#### What the invariant actually protects, read rather than assumed

The source reads, verbatim (`apps/core/internal/journey/service.go:129-130`, the word *decrypt* is on `:129`):

> // decryptEmail resolves ciphertext through the L3 `pii-email` Transit
> // key at the SMTP boundary only. Plaintext is never cached or logged.

(The first revision quoted this as "decrypt only at the SMTP boundary, never cache or log", which is sense-faithful but **not the source's wording**; `backend-lead` N2 and `security`'s citation audit caught the paraphrase and it is now quoted exactly.) The surrounding fail-closed reasoning at [prod-hardening-full-stack.md](/docs/architecture/prod-hardening-full-stack.md) `:271-273` records the two rejected alternatives — "skip" (masks a real operational gap behind a false success) and "`inv.Email` fallback" (couples SMTP to the legacy plaintext column and "retains plaintext retention site"). Both rejections are about **retention and false success**, not about component count. So the boundary is a property of the *dataflow shape*, and the test a design must pass is:

> Does any plaintext address outlive the call that passes it to the transport, reach a struct field, a log line, a metric label, an error message, a trace attribute, or a durable row? If no, the decrypt happened at the boundary.

The notification design passes that test by construction ([the shape below](#the-shape-that-keeps-it-one-boundary)), and fails it in every design where a recipient address or a rendered body is stored, logged, or handed to the caller. That is why the alternative "no second boundary at all" was rejected as the *default* rather than accepted as the *rule*: it is stricter, and it is the correct answer **only** if product declines email as well as in-app — which is not this ADR's to decide (Q2). Both readings are recorded below so the choice is visible rather than assumed.

#### The shape that keeps it one boundary

Five rules. **Rule 2 is a construction requirement, not a design property** — see [the change in review](#rule-2-as-a-construction-requirement-not-a-comment) below.

1. **Recipient resolution yields an opaque handle, never an address.** The handle is `(TenantScope, subject-ref)` for a booking notice and `(TenantScope, row-id)` for a pre-identity notice. An email address is not a value any caller of the resolver receives.
2. **The plaintext never crosses a signature as a `string`.** Normative, and it covers the **port**, not only the helper: **no exported function outside the one decrypt owner may accept or return a plaintext address as a `string`** — including the widened `EmailSender`. The recipient crosses the port as an **opaque handle the sender resolves itself**, so `Send(ctx, to, subject, body string) error` ([email.go](/apps/core/internal/journey/email.go) `:53-54`) **stops being a legal signature**, and the shipped `NoopEmailSender.Send`, which prints `to` to stdout ([email.go](/apps/core/internal/journey/email.go) `:71-75`), cannot survive the widening unchanged. **The recipient's type is named, not incidental:** it crosses as `notify.Recipient`, a struct with unexported fields and no `String()` method, so the guard that polices this is a type-identity check rather than a parameter-name heuristic (see [guard (b)](#rule-2-as-a-construction-requirement-not-a-comment)). This is the change the first revision described but never made binding.
3. **The tenant-scope mechanism is named, because it constrains the transaction layout.** The only sanctioned mechanism is **per-transaction**: `SET LOCAL search_path` as the **first** statement ([setters.go](/apps/core/internal/db/setters.go) `:25-34`, ordering contract-tested at [db_test.go](/apps/core/internal/db/db_test.go) `:53-58`) plus `set_config('app.current_tenant', …)` ([rls.go](/apps/core/internal/db/rls.go) `:91`). Because it is `SET LOCAL`, **the intent write, the resolution read, and the attempt write cannot share one transaction** — which D1's at-least-once model requires them not to, so this is recorded as a fact of the mechanism rather than left to be rediscovered. `WithSearchPath` takes a **caller-supplied schema string** ([db/doc.go](/apps/core/internal/db/doc.go) `:20-31`), which is what makes the sweeping actor a security question (D8).
4. **Errors never carry the address.** Failures propagate as closed reason codes (`decrypt-failed`, `ciphertext-null`, `recipient-absent`, `recipient-unresolvable`), never as a wrapped value that could format the address into a string. `journey/service.go:756-760` is the precedent: a NULL `encrypted_email` is a **fail-closed skip with a stderr note that names the invite id and not the address**. The range is `:756-760` because the stderr write is on `:760`; `:757-759` is the comment block above it and `:756` is the `else if` that opens the branch.
5. **A tenant-boundary violation aborts, alerts, and does not retry.** If resolution would cross a tenant scope, the send is refused — never "best effort in the wrong scope". This is the mis-delivery that `TKT-144:48` ranks above a dropped reminder, and it is the one error class D5 treats as terminal rather than retryable. **Compatibility is ruled explicitly:** under Phase B the resolution leg is a tenant-schema read and this rule is never tested; under Phase A there is no read at all. The rule survives as a **future assertion** — if Phase B is ever built with an anchor read instead of a tenant-scoped read, that is a tenant-boundary violation by this rule and it is terminal. **The worker reading `public.users` is not an implementation detail; it is the one thing this rule exists to stop — and as of round 2 it was the one thing this rule did not mechanically stop either**, which is why it is promoted to [guard (d)](#rule-2-as-a-construction-requirement-not-a-comment). **What the guard polices is anchor *reachability*, not the spelling `public.users`**: as of round 3 it fires on a `public` search path, an anchor-routing column, an unqualified anchor table name, and a blind-index tag producer, because a prohibition a builder can satisfy by reading four forbidden spellings was not a prohibition ([the closed enumeration](#guard-ds-fail-condition-is-a-closed-enumeration-not-a-list-of-forms)).

#### Rule 2 as a construction requirement, not a comment

The first revision wrote rule 2 as "one function owns the decrypt, and its return type is the transport, not a string". `security` is right that this is **not expressible in Go** — a function cannot both *return* a transport and *hand the plaintext to* it, and the plaintext is a `string` local for the body regardless — so the clause was a construction pretending to be a rule. Worse, the vector it missed is the one the ADR itself mandates: the widened port, whose shipped implementor **prints the address to stdout**.

`security` also ruled that this repo's standard for a PII-adjacent invariant is neither the type system nor bare convention but **a build-failing mechanical guard accompanied by a mutation test proving the guard is not blind** — and that the branch's premise ("this repo enforces by convention, not by type system") is **false about this repo**. On the raw toolchain it is true (`security` built a probe whose decrypt leaks through a wrapped error, a log line, and a retention map while `go vet` exits 0; there is no `.golangci.yml` anywhere). But this repo **buys construction**, three times, in the required shape: [lib.rs](/apps/signal/src/lib.rs) `:18` `#![cfg_attr(not(test), forbid(unsafe_code))]` (a compile error), [models_test.go](/apps/core/internal/models/models_test.go) `:69-71` (a build-failing `reflect` structural test), and [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:109` — **plus** `:135-143` `TestAnchorGuardFlagsAccretion`, which asserts the guard *must* flag a scratch shape carrying `sub` and fails if it does not. TKT-214/TKT-215 exist because "zero production `unsafe` is a **fact about today's tree**, not a **guarantee about tomorrow's commits**". `anchor_test.go:135-143` is the most precise statement of that standard anywhere in this corpus, and it is the shape rule 2 now takes:

| # | Guard | Fails the build when | Blindness/mutation check |
| --- | --- | --- | --- |
| **(a)** | **Decrypt-site enumeration** (already promised; now normative) | A **third** decrypt site appears anywhere in `apps/core`, or a second one appears outside the two owners (journey invite path, notification owner) | The checker is handed a synthetic third-site list and **must** reject it, or the test fails |
| **(b)** | **Delivery-path shape guard — the new one** | Any **exported** function or method outside the one decrypt owner whose signature accepts or returns a plaintext address as a `string`. Covers the **widened `EmailSender` port**, not only the helper — so `Send(ctx, to, subject, body string) error` cannot survive the widening, and `journey/service.go:126`'s injectable seam `DecryptEmail func(ctx, ciphertext string) (string, error)` — the repo's only existing decrypt seam, and **exactly the shape rule 2 forbids** — is inside the boundary that the guard polices | A synthetic type carrying a plaintext-address parameter is **must** be flagged; a permitted non-address `string` parameter is **must** not be, or the guard is too broad to keep |
| **(c)** | **No-plaintext-storage guard on the Phase-A/Phase-B path** | A struct field, map key, or persisted column holding a plaintext address is added on the notice path | A synthetic struct **must** be flagged |
| **(d)** | **No-anchor-read guard on the notification path** — rule 5 promoted to construction | `internal/notify` (or any package outside the one decrypt owner) satisfies **any** of the five forbidden forms in the closed enumeration below — **in a model, a SQL string literal, or an import** | **The mutation fixture is the bypass itself, not one of its steps** ([the chain fixture](#the-bypass-chain-as-the-blindness-check)). A synthetic single anchor reference **must** be flagged; a legitimate tenant-schema read **must** not be |

**Guard (b) as specified was unsatisfiable, and `security`'s change 2 is accepted in full** (`security` round 2). The guard above cannot be built as first written, because Go reflection cannot satisfy both halves of its own blindness check: [email.go](/apps/core/internal/journey/email.go) `:53-54` is **four `string`s in one parameter list**, and nothing in the type system distinguishes the address from the subject line. A mechanical predicate is therefore forced into one of two broken forms — key on the **parameter name** `to`, which is a naming convention defeated by renaming it to `r` (precisely the "construction pretending to be a rule" defect rule 2 was rewritten to kill), or key on the **type** `string`, which flags `subject` and `body` too and so fails its own stated mutation check.

**The fix is one sentence added to rule 2: the recipient crosses the port as a distinct named type, not as a `string` that happens to be an address.** `notify.Recipient` — a struct with **unexported fields and no `String()` method**; a `string` parameter at the recipient position is forbidden. That converts guard (b) from a name heuristic into a **type-identity allowlist**, which is exactly the [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:37-43` shape: compare type identities against an allowlist, not names against a list. The blindness check then becomes satisfiable and meaningful, because a synthetic type carrying a `string` where a `notify.Recipient` belongs is detectable **by type**, not by guesswork.

**Guard (d) is new, and its own ruling is recorded rather than its author's.** `security` ruled that the anchor-read prohibition must become a build-failing guard, on three grounds: this ADR set the standard itself three paragraphs earlier and applied it to three shape guards but not to the rule governing **cross-tenant data access**; the guard is trivially writable in the repo's own idiom (`models_test.go:69-71` already reflects over every `TenantModels()` member and fails the build), so **a guard that is easy to write and omitted is worse than one that is hard to write and demanded**; and without it `notification_suppressed_total{recipient-unresolvable}` is a wish rather than a control. It is terminal on the strength that a boundary crossing is detectable, and until it lands **rule 5 is the only rule in D3 expressed as a comment** — which is the one whose violation is a disclosure incident ([TKT-144](/docs/tickets/TKT-144-booking-notification-channel.md) `:48`: "a wrongly-sent cross-tenant notice is a disclosure incident").

#### Guard (d)'s FAIL condition is a closed enumeration, not a list of forms

`security`'s round-3 change 1 is accepted in full, and the reviewer's framing of it is the reason this subsection exists rather than one more clause: **"a clean-looking list" is not enforcement.** The first version of guard (d) enumerated **four** forbidden forms — `public.users`, `public.opaque_records`, the `models.User` anchor type, an `authz` anchor reader — each detectable in a model, a SQL literal, or an import. A builder who read that list, wrote code matching none of the four, and shipped was **in compliance with the text as written**, which is the defect. So the FAIL condition is now a **closed enumeration of five forms over two surfaces**, and the two things a builder would otherwise infer are stated rather than left to be inferred.

**Surface 1 — declared port interfaces. Surface 2 — the exported surface of `internal/notify`.** Both, not either: a helper that is not on a declared interface slips past a guard that walks interfaces alone (`backend-lead`'s N1, non-blocking, adopted). The enumeration is therefore over the **union**, and a symbol reachable by either route is in scope.

| # | Forbidden form | Why it is forbidden, and the source that establishes it |
| --- | --- | --- |
| **1** | A model, type, or import naming an **anchor** object: `public.users`, `public.opaque_records`, `public.bootstrap_sessions`, `public.pending_admin_invites`, or the Bun types `models.User` / `models.OpaqueRecord` | The anchor is exactly-match-only with no enumeration surface ([ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) `:75`), and `anchor_test.go:37-43` is the precedent for pinning it by column allowlist. **Concrete symbols, not a characterisation** — the first version said "an `authz` anchor reader", and form 4 exists precisely because that phrase is what let the enabler through |
| **2** | **A `public` (or any non-`tenant_*`) schema string passed to `WithSearchPath`, or to `SET search_path`, anywhere on the notification path** | `WithSearchPath` takes a **caller-supplied** schema string ([db/doc.go](/apps/core/internal/db/doc.go) `:20-31`) — "the schema the caller named", not "the tenant the caller is authorised for" — and D8's own invariant calls authorisation-by-named-schema "exactly the shape a sweep exercises". "Point it at `public`" is the smallest possible edit to the seam every tenant-scoped handler already uses |
| **3** | **A blind-index ROUTING column — `email_lookup` or `sub_lookup` — anywhere on the notification path**, qualified or not | This is the form that made form 2 necessary: an unqualified `SELECT … FROM users WHERE email_lookup = $1` is a legal statement under form 2's `public` search path and carries none of form 1's tokens. `email_lookup` is the anchor's routing key ([membership.go](/apps/core/internal/models/membership.go) `:96`); `sub_lookup` is `public.bootstrap_sessions`' correlator ([000009](/apps/core/migrations/000009_pii_blind_indexes.up.sql) `:63`). **Unconditional, and the reason matters: the notification path has no legitimate use for a routing column.** Its whole job is to read a *sealed address* out of the tenant's own `users` row ([tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:114`), which is a `tenant_{tid}.users` read under a tenant search path. **`encrypted_email` is deliberately NOT in this list**, because it is the name the sanctioned Phase-B read uses — see the [must-not-flag half](#the-bypass-chain-as-the-blindness-check) |
| **4** | **A blind-index tag producer on the notification path** — `authz.BlindIndexer`, i.e. `BlindIndexEmailLookup` / `BlindIndexOpaqueSub` ([pii.go](/apps/core/internal/authz/pii.go) `:62-66`) | This is the **enabler**, and the first version left it out because its doc comment says "computes HMAC-SHA256(email)" rather than "reads the anchor". It is the anchor-routing function for `public.users` / `public.invitations` by its own doc comment (`:63-64`). The chain cannot be walked without it, so it belongs in the same enumeration as the read it enables |
| **5** | A SQL literal on the notification path naming an **anchor-only** table — `pending_admin_invites`, `opaque_records`, `bootstrap_sessions`, or `invitations` — **qualified or not** | The residue of form 2 after forms 1 and 3: an unqualified table name plus `search_path` is how the anchor is reached, and forms 1 and 3 each miss a table name that carries no column token. **These four have no tenant-schema counterpart, which is what makes them safe to forbid outright.** **`users` is deliberately NOT in this list** — it is the Phase-B destination ([tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:114`) as well as the anchor ([membership.go](/apps/core/internal/models/membership.go) `:93`), so forbidding the name would forbid the sanctioned resolution. **`invitations` IS in the list for a different reason**: a tenant-schema invitations read is a legitimate thing to write, but ADR-030 puts notices about invites out of scope ([R10](#r10--publicpending_admin_invites-has-no-consumed-state-columns)), so the notification path has no business naming it at all |

**Why the plaintext is not the control, stated so nobody mistakes the severity.** The chain requires a plaintext address, and `tenant_template.invitations.email` is `TEXT NOT NULL` ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:119`) inside the tenant's own schema — a **permitted** tenant read. So a builder holding one can blind-index it (form 4) and reach the anchor (forms 2, 3, 5) with **no form-1 token anywhere in the diff**. That plaintext availability is a fact of the accepted schema, not a defect this ADR can remove, and it is not mitigated by rules 2 or guard (c): those govern an address *crossing a signature or being stored*, while a legitimate tenant read returns one in a row value.

**Reachability, per phase, because the honest severity differs by phase.** **In Phase A the bypass is unreachable, and for a reason that is not a control:** there is no resolution leg at all — every enrolled-recipient attempt terminates `SUPPRESSED{recipient-unresolvable}` before any read — and the one table that would supply the plaintext has no writer ([tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:166`, "No code populates this table yet"). **In Phase B the bypass becomes reachable**, because Phase B's whole purpose is to add the resolver. **Consequence, and it is a scheduling requirement rather than a note:** guard (d) is a **Phase-B precondition**, not a Phase-A nicety. It lands with R11's column, and the Phase-B build ticket is not permitted to start without it. Recorded here because "the guard is already in place under Phase A" is exactly the reading that would let the Phase-B slice assume it is already handled.

#### The bypass chain as the blindness check

The first version's blindness check was a synthetic **anchor reference**. That is precisely the fixture that cannot catch the bypass, because the bypass contains no anchor reference — so a checker that flags it and nothing else passes its own test and misses the real attack. **The fixture is therefore the chain**, all three steps, in the shape a builder would actually write:

```go
// chain fixture — the builder's minimal edit, in the repo's own idiom
db.WithSearchPath(ctx, "public", func(tx *sql.Tx) error {          // form 2
    row := tx.QueryRow(`SELECT encrypted_email FROM users          // forms 3, 5
                        WHERE email_lookup = $1`, tag)             // form 3
    ...
})
tag, _ := blindIndex.BlindIndexEmailLookup(ctx, invEmail)           // form 4
```

**Both halves remain required, and both are stated as MUSTs so the check cannot be weakened to one.** The chain above **must** be flagged. The sanctioned Phase-B resolution —

```go
// sanctioned Phase-B resolution: a TENANT search path, an unqualified `users`
// read, and the sealed-address column. This MUST NOT be flagged.
db.WithSearchPath(ctx, models.SchemaName(kid), func(tx *sql.Tx) error {
    row := tx.QueryRow(`SELECT encrypted_email FROM users WHERE id = $1`, sub)
    ...
})
```

— **must not** be flagged. **This half is load-bearing and the first version of the enumeration contradicted it twice**, which is why `encrypted_email` is excluded from form 3 and `users` is excluded from form 5: both names appear in the sanctioned read, so an enumeration that forbade either by name would have failed its own second half on the very first Phase-B build. The two exclusions are the guard's specification, not concessions. Stating the second half is also what keeps the guard from being deleted as a nuisance by the first build that trips it — and **the second half is the half a builder can check the ADR against**, since it is the one legitimate resolution the design has.

**Implementability, re-derived by `backend-lead` rather than asserted here.** Two of the three sources need an AST walk and the idiom exists twice: [counter_test.go](/apps/core/internal/availability/counter_test.go) `apps/core/internal/availability/counter_test.go:5,138-139` (`parser.ParseFile(…, parser.ImportsOnly)`) for the import source and [contract_test.go](/apps/core/internal/cache/contract_test.go) `apps/core/internal/cache/contract_test.go:4-5,76-81` (`ast.Inspect` over a package's files) for the SQL-literal source; `reflect` over `TenantModels()` is [models_test.go](/apps/core/internal/models/models_test.go) `:68-80`; and the mutation-check shape is [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:128-143`. Form 2's source is the same literal-walk, comparing a schema *string* against a list rather than a table reference against a list — which is the reviewer's own framing of the fix, and it is one step out from form 1.

**One caveat carried forward rather than dropped**, because a guard with an unstated limit is the defect this subsection exists to remove: forms 1–5 are a **frozen enumeration**, which is a maintenance obligation, not a proof. **Widening the enumeration is an ADR-level decision, not a code tweak** — the same rule `anchor_test.go:33-36` states for its own allowlist ("Widening this set is an ADR-level decision, not a code tweak"). A sixth form therefore requires amending this ADR.

Guards (a) and (b) are the load-bearing pair; (b) is what makes the widening normative rather than aspirational, and (d) is what makes the phase transition unfakeable. "Guarded, not type-enforced" is the honest description and is recorded here rather than left to be inferred.

#### Why the switch is its own and not inherited

`CSPRNG_PII_SMTP_DECRYPT_ENABLED` is documented with a specific, narrow blast radius: "SMTP stops sending invitation emails; invitation creation (`201`) continues" (`docs/architecture/prod-hardening-full-stack.md:361-362`). A booking notification is not an invitation. Inheriting the bit would fuse two independent rollback actions onto one switch: an emergency PII incident (which wants **every** decrypt off) and a mail-transport outage (which wants **only one channel** off, without touching the PII posture or stopping tenant onboarding). One bit that can only turn two unrelated subsystems on or off together is not an incident control. So: **own switch, default off under the prod profile, fail-closed when off** — the same posture as `NewNoopEmailSenderFromEnv` selecting the silent sender unless forced (`apps/core/internal/journey/email.go:92`), except fail-closed means *no send plus an alert plus a dispatch record in **`SUPPRESSED{kill-switch-off}`**, not a silent success (D5). **`FAILED` is not the word here, and the first revision used it at this site alone** (`security` round 2, change 4): D5's own table makes `FAILED` **retried** with bounded backoff ([below](#every-reason-code-classified-exactly-once)), so a PII switch whose off-state generated retry traffic would be a small fail-open — the operator disabled the decrypt and the system keeps asking. All three sites now read `SUPPRESSED{kill-switch-off}`.

**Three consequences of that posture, which the first revision did not state and every reader would otherwise assume away** (`security` change 6):

1. **The MVP notification channel ships dark in production.** Read literally with D5's `SUPPRESSED` semantics, every prod notice is `SUPPRESSED{kill-switch-off}` until someone flips the bit. That is materially better than [email.go](/apps/core/internal/journey/email.go) `:83,92` — which succeeds unobservably — and counting it is exactly what separates the two. But "flip it on at launch" is the reading a reader will assume, and that is the silent-success trap the ADR criticises three lines earlier. **The day-one state is: the channel is inert in prod, and `notification_suppressed_total{kill-switch-off}` is the only evidence that it is.**
2. **Default-off-in-prod makes the production posture the *untested* one, which is backwards.** "Default off under the prod profile" implies default **on** elsewhere — and the branch whose fail-closed path matters most is the branch CI never exercises. That inverts TKT-215 AC6's exact lesson ("proven NOT to be silently broken"), and [email.go](/apps/core/internal/journey/email.go) `:8-9`'s "Default-on in dev" precedent is fine for a print-to-console noop and **wrong for a PII decrypt gate**. **Requirement: the build's tests cover the switch-off path explicitly** — that with the switch off, an attempt is `SUPPRESSED`, alertable, counted, and no decrypt occurred.
3. **A `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED_FORCE`-style override is forbidden outright.** `CSPRNG_EMAIL_NOOP_FORCE=1` ([email.go](/apps/core/internal/journey/email.go) `:12-14,92`) exists precisely because a redaction switch that can be overridden in prod is not a control. This switch guards PII, so the escape hatch is not reproduced. **If the channel must be exercised in a prod-like profile, the test flips the switch explicitly and says so.**

#### Recipient identity semantics

The recipient anchor is `(TenantScope, subject-ref)`, and it rests on three accepted facts:

- **`sub` is stable and never recycled** (`docs/adr/ADR-017-auth-constructions.md:49,69`), which makes `(tenant, sub)` a durable, non-recyclable anchor — the right property for dedup, and precisely what an email address is not.
- **It is tenant-scoped, so two tenants enrolling the same human get two unlinkable rows.** `ADR-025`'s per-tenant B2/C-side posture is the authority; a global `sub` as a notice key would be the cross-tenant join this repo refuses to make.
- **No notice carries a bearer capability.** ADR-017:64 rejects email-link credential reset as account-takeover-by-email, so a booking notice references an authenticated surface and never grants one. The invitation class keeps its already-accepted capability (`ADR-025:69`, `apps/core/migrations/000025_tenant_identity.up.sql:117`) and is out of scope.

For a pre-identity notice — an invite, before any `sub` exists (`apps/core/internal/models/tenant_identity.go:166`, "No code populates this table yet") — the anchor is the row id, which is why [R10](#r10--publicpending_admin_invites-has-no-consumed-state-columns) matters: a row that is **destroyed at accept** (`apps/core/migrations/000026_pending_admin_invites.up.sql:49-50`) leaves no anchor to de-duplicate against.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| **No second boundary — the worker may not decrypt at all** | Correct *only* if no channel ever reaches a human outside an authenticated in-app session. That forecloses email, which two tickets specify and which has landed code, before Q2 is answered. Retained as the recorded fallback if Q2 resolves to in-app-only; then this ADR is amended and the SMTP-only invariant stands alone. |
| Decrypt in the saga / widen `BookingEvent` to carry an address | `saga.go:524-529` states the no-PII field as a **design decision** ("an event is not the place to anticipate them"). Widening it to make a downstream job convenient reverses that decision for a convenience, and it would put an address in a message that `ADR-002:26` and `:30` constrain histories against. |
| Broad decrypt in the worker; hydrate the recipient into the notice record | Makes a durable notice store a PII store. That is the "plaintext retention site" `prod-hardening-full-stack.md:271-273` refuses, re-introduces the `email_lookup` collision class (R4), and inverts `ADR-001:134,168`'s no-plaintext-in-headers posture for a record that does not need it. |
| Inherit `CSPRNG_PII_SMTP_DECRYPT_ENABLED` | Fuses two rollback actions with different blast radii onto one bit ([above](#why-the-switch-is-its-own-and-not-inherited)); a PII incident response could not disable notification decrypt without also stopping invitations, and vice versa. |
| One decrypt, but pass the address up to the worker and let it send | Two components hold plaintext, which is a second boundary by any honest reading, and it is the shape that makes the next feature request ("let the notice store show the address") incremental instead of architectural. |
| **Read `public.users` (the anchor) from the worker to obtain a ciphertext** | **Unreachable, then inadvisable — in that order.** Unreachable: the anchor routes on `email_lookup` ([ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) `:75`) and a blind index cannot be computed from a `sub`. Inadvisable: it makes the worker a new holder of the capability [ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) `:75` records as an operator-trust residual. **This is the alternative the Phase-A posture exists to prevent**, and it is recorded as a rejected alternative rather than left as an obvious next step. |
| **Keep the existing decrypt helper and call it from the worker** | [journey/service.go](/apps/core/internal/journey/service.go) `:135-154` is an **unexported method on `*journey.Service`** returning `(string, error)` — unreachable from another package, which is a **reachability** problem rather than a state one (it reads no `Service` field except the test override at `:126`). It also builds a fresh `openbao.TransitClient` from `os.Getenv` **on every call** (`:139-145`), so a per-notice call site would build a TLS client per notice. **Ruled: a package-level resolver in the new `internal/notify` package (see [D7's placement ruling](#the-workers-runtime-and-the-seams-placement)) owns the decrypt, and the journey helper is refactored to delegate to it** rather than duplicated. Two decrypt implementations is two boundaries. |

**For `security`'s review specifically — RESOLVED, and the branch did not fire.** The recorded branch asked `security` to invert the ruling if it judged that a decrypt helper returning a `string` cannot be structurally prevented from leaking "at the discipline this repo enforces by convention rather than by type system". **`security` ruled PERMITTED on 2026-10-06: the branch's premise is false about *this* repository.** On the raw Go toolchain it is true; but this repo buys construction for this invariant class three times — [lib.rs](/apps/signal/src/lib.rs) `:18`, [models_test.go](/apps/core/internal/models/models_test.go) `:69-71`, [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:109` — and in the anchor case with a **mutation check on the guard itself** at `:135-143`. Q2 is not forced to in-app-only and email is not deferred. What the ruling *did* close is standard-setting, and it changed this ADR: [rule 2](#rule-2-as-a-construction-requirement-not-a-comment) is now a build-failing guard plus a blindness check rather than a claim about a return type. The verdict text is preserved above in [Review verdicts](#review-verdicts); the superseded framing of the branch is superseded **here only**, and the branch is not re-opened by this paragraph.

### D4 — Timer home: NATS JetStream for reminders; Temporal stays for saga-step timers

**Ruling.** Two timer classes, one test between them:

> **A timer belongs to Temporal iff its firing drives a state transition carrying money or compensation, or its lifetime is a saga's lifetime. Otherwise it belongs to JetStream.**

| Class | Instances | Home | Authority |
| --- | --- | --- | --- |
| **Saga-step timer** | Timer-A (`PENDING → EXPIRED`, releases a slot), Timer-B (`HELD → EXPIRED`, refunds through the payment port), compensation | **Temporal** — unchanged | ADR-002:18 reserves Temporal for saga-with-compensation; `TKT-188b:93` already built and tested these there |
| **Reminder timer** | ADR-007 §3.5 / §8.4 reminder pings | **NATS JetStream delayed delivery** — `ADR-007:405-407` superseded by reference | `ADR-002:22` (upheld); this section |
| **Retry backoff inside a saga step** | activity retry | **Temporal SDK retry** | `ADR-002:22`'s `retry backoff` example, read (not superseded) |
| **Retry backoff outside a saga** | — | unclassified | left open; no consumer exists to classify it |

**Why the reminder is JetStream, on the merits:**

1. **It is not a saga step.** A reminder has no compensation, no child workflow, and no human-in-the-loop; it reads a booking that already exists and acts on what it finds. `ADR-002:18` reserves Temporal for "Saga with compensation" and `ADR-002:22` for nothing — which is what makes the two accepted lines a genuine contradiction rather than a compatible reading.
2. **A Temporal reminder buys durable history it does not need.** Histories persist payloads, retries, and sleeps and must never carry plaintext PII (`ADR-002:26,30`). A reminder produces one fire per (booking, tier) whose history outlives the notice's usefulness, for a job whose correctness D4 makes independent of the timer anyway ([level-triggered](#level-triggered-reminders-the-source-of-truth-is-a-query-not-a-message)).
3. **JetStream is the substrate that exists.** `ADR-002:22` is accepted and its stream-config path has landed (`apps/core/internal/audit/relay/stream.go:23-38`, adapted per D7), and ADR-009's outbox→publish chain is `accepted`. Temporal has **no deployed worker at all** — `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns only `apps/core/internal/booking/timer_test.go:113,117` and the doc comment at `apps/core/internal/booking/workflow.go:76-78`, and [serve.go](/apps/core/cmd/core/serve.go) is 12 lines. Ruling reminders to Temporal means standing up a production worker fleet before the first mail; ruling them to JetStream does not.
4. **The reminder has no need for a workflow identity at all.** `ADR-007:407`'s `{tenant_id}:booking:remind:{booking_id}:{reminder_type}` is superseded, and it is superseded for a reason independent of the transport: it keys on `{tenant_id}` while `ADR-007:812` requires "the opaque `tid`, never the tenant slug", and `ADR-007:813` rejects human-readable keys outright. The replacement identity is the reminder arm of [D1's single `TriggerRef` union](#identity--one-closed-union-rewritten-in-review) — `reminder:{booking_id}:{template_id}`, resolved inside the tenant scope — a business key, no slug, no PII, nothing that needs a workflow ID to be unique. **The first revision of this section declared a second, competing tuple `(TenantScope, booking_id, template_id)`, which `backend-lead` B2 correctly identified as one ADR specifying two identities for one table. That competing declaration is deleted: D4 now derives from D1 rather than restating it.**

#### Level-triggered reminders: the source of truth is a query, not a message

This is what makes the ruling cheap to be wrong about, and it is the design's main contribution:

> A reminder timer exists only to make a **due** reminder visible at the right moment. It is never the source of truth. The source of truth is the query — *CONFIRMED bookings with a due tier and no dispatch row for `(booking, template)`* — run periodically.

**The predicate has a scope term, and it is load-bearing rather than an optimisation** (`backend-lead` round 2, F2 — accepted in full). It reads: *CONFIRMED bookings **whose slot has not yet passed** with a due tier and no dispatch row for `(booking, template)`*. The scope term is **`slot_start >= now()`**, and D6's 30-day purge makes it mandatory rather than tidy:

- **Without it the purge inverts this section's own guarantee.** D6 purges an Intent row 30 days after its attempt reaches a terminal state ([D6](#the-fact-map-closed-enumerated-field-level-no-pii-and-bounded)). Past that point the "no dispatch row" predicate is **true again** for any still-eligible booking, so the reconciler re-derives a reminder the customer already received — once per 30 days, indefinitely. D6's stated mitigation ("the reconcile-gap query must never read a purged row") runs the **opposite direction**: it protects the query from the purge, not the notice from re-derivation.
- **With it the two bounds are disjoint — but only for tiers that close before `slot_start`, and that had been asserted rather than required.** The first version of this bullet proved disjointness from the claim that "every tier in `ADR-007:721-737` is a pre-booking lead". **That claim is established for three tiers and assumed for the fourth** (`backend-lead` round 3, B2′ — blocking), so the proof step rested on an undecided value. A notice dispatched at `slot_start − 24h` reaches its terminal state immediately and is purged 30 days later, by which time `slot_start` is ~29 days in the past and out of scope; the arithmetic is right, and it is right **conditional on the tier's due window closing before `slot_start`**. That condition is now a requirement on the tier vocabulary ([below](#the-tier-due-window-requirement-r9-mirrors-it)), so disjointness holds by construction rather than by assumption.

#### The tier due-window requirement (R9 mirrors it)

> **Requirement on the reminder-tier vocabulary, not a ruling about it: every tier's due window MUST close strictly before `slot_start`.** A tier is due when `now()` reaches its window's opening edge, and **a tier whose computed window does not close before `slot_start` is not schedulable** — the reconciler refuses it, counts it and alerts it ([the carrier is named below](#the-tier-due-window-requirement-r9-mirrors-it)). It is not silently dropped, and it is **not clamped into a firing**: the `min()` in the paragraph below computes the window's **opening** edge and is applied in every case, but a window it opens at `slot_start − 1s` **closes** at or after `slot_start` for every `lead ≥ 1s`, so the clamp lands *in* the refusal path rather than beside it. **Refusal is the only disposition this ADR states.** A clamp that fired would violate the MUST it exists to satisfy, and the first version of this subsection stated both answers six lines apart, which is the defect `backend-lead` round 5 raised as **B6′** — three readings for one builder and no precedence between them.

**Why the property is required rather than asserted, and the concrete booking that breaks it.** Three of the four tiers in `ADR-007:721-737` are **offsets** from `slot_start` — `24h`, `1h`, `15min` ([ADR-007](/docs/adr/ADR-007-booking-scheduling-engine.md) `:727`) — so they are pre-booking by construction. **`morning_of` is not an offset.** It is a **calendar-day anchor**: the same value list (`:727`, and `DefaultReminderTiers` at `:729-735`) and its rationale, "same-day **morning** reminder" (`:709`), name a wall-clock time on the booking's local date. **That instant is defined nowhere in the corpus** — `rg -i morning docs/adr/ADR-007-booking-scheduling-engine.md` returns the four tier-name rows and nothing else, and ADR-007's own §3.5 spells offsets only (`:297` "24h before + 1h before"; `:410` `reminder_type = "24h" | "1h"`). R9 hands the vocabulary to `product` and calls ADR-007 §8.4's table "a proposal, not a decision"; `rg -n 'reminder_tiers' --glob '*.go' apps/core` returns the writable set, one comment, and two fixtures, and **nothing reads the value**.

Take a booking whose `slot_start` is **07:30 local** — reachable, since `min_booking_notice_minutes` defaults to 60 (`ADR-007:747`, `:706`). Under the only reading its name supports, `morning_of` fires at, say, 08:00 local that morning: **after `slot_start`**. Under the first version of this section, D4's scope term evaluates `slot_start >= now()` as **false** at 08:05 and the reminder is never derived. Not late — **absent**, and **silently**, because `notification_reconcile_gap_total` fires only on work the query finds and this booking is out of scope by construction, so the signal D9 names as the guarantee's evidence reports a healthy system. **That is the failure class this whole section exists to eliminate**, and it was introduced by the round-2 fix that closed the duplicate-mail hole.

**The requirement is expressed so a builder implements it rather than reads it, and it is ONE test applied uniformly rather than two dispositions** (`backend-lead` round 5, B6′ — accepted in full; the earlier text answered the same predicate with *refuse* and *clamp*). `lead` is the notice's lead time — how long before its due moment the notice is still useful. It is a **notice parameter, not a tier value**, which matters only because the arithmetic below needs it named.

For an **offset** tier the window is `[slot_start − Δ, slot_start − Δ + lead)`, so the property holds **iff `lead < Δ`**. That condition is stated rather than asserted as "holds by arithmetic" (`security` round-5 observation 7 — the earlier sentence over-claimed, and the requirement is a MUST, so the sentence under it has to carry its condition).

For a **day-anchored** tier the window's opening edge is the tier's wall-clock instant on the booking's local date, computed with a `min()` so an anchor at or after `slot_start` cannot open the window past it:

```
opening  = min(<the tier's wall-clock instant on the booking's local date>, slot_start − 1s)
closing  = opening + lead
schedulable  ⟺  closing < slot_start
```

**The disposition is refusal, stated once, and the test above decides it in every case.** A tier whose `closing` is not before `slot_start` is **not schedulable**: the reconciler refuses it, and the refusal is **counted and alerted** on `notification_tier_unschedulable_total` — an operator-only counter added to [D9's signals](#who-may-read-a-label-the-visibility-rule) for this purpose, because none of D5's ten reason codes or D9's original five signals could carry it (`backend-lead` round 5, **N6**; the carrier's placement and label set are [below](#the-tier-due-window-requirement-r9-mirrors-it)). `notification_suppressed_total{reason=recipient-unresolvable}` is still the wrong class, and the reason is structural rather than a matter of taste: **a refusal produces no attempt at all**, so there is nothing for a reason code to classify — D5's vocabulary classifies attempts, and adding an eleventh slug for a row that does not exist would break both D5's closure and the totality test of [the visibility split](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs), whose stated domain is D5's ten slugs.

**Why the `min()` is the opening edge and not a licence to fire — the two are different edges, and conflating them is what put two dispositions in one subsection.** `min()` answers *where the window opens*. The requirement is about *where it closes*. When the `min()` fires, `opening = slot_start − 1s` and therefore `closing = slot_start − 1s + lead`, which is **at or after `slot_start` for every `lead ≥ 1s`**, and `lead` is measured in minutes or hours. So **the clamp lands in the refusal branch of the very test above, every time** — which is not a corner case but the 07:30-booking case this requirement exists for. Under a clamp that fired, the tenant would receive a `morning_of` reminder **one second before** the appointment, whose content is already stale, and because the tier's *value* is still malformed nothing would alert: the same **silent** defect class in a new costume, with a stronger appearance of working. Refusal sends nothing, counts the refusal, and hands `product` a named value to change.

**Where the refusal is decided, and how often it is counted, are two different questions, and the previous version of this paragraph answered them as one** — the same defect class as B6′ (`backend-lead` round 6, **B7** — blocking; accepted in full). *Where* is forced by the deciding input. For an **offset** tier the predicate reads `Δ` (the tier's own offset) and `lead` (a notice parameter, `:429`), both properties of the loaded configuration, so **a load-time verdict exists** and the reconciler takes it when it validates `org_booking_policies.reminder_tiers`. For a **day-anchored** tier the deciding input is the **booking's `slot_start`**, so **no load-time verdict exists** — one `morning_of` value firing 08:00 local with `lead` 1 h closes 09:00 and is schedulable against a 12:00 booking and not against a 07:30 booking — and the verdict is a property of the **(tier, booking) pair**, reached **per booking**. *Where that per-booking verdict is reached* is stated too, because a rate bound over a check that never runs is not a control: **the sweep evaluates the predicate for every CONFIRMED booking inside its own scope term (`slot_start >= now()`), not only for those whose window has already opened.** That matters exactly here, because a day-anchored tier whose `min()` fires opens its window at `slot_start − 1s` while the booking leaves scope at `slot_start` — a due-and-in-scope window **one second wide**, narrow enough that a sweep coarser than a second would never observe the case this requirement exists for. Evaluating before the due filter costs a predicate over rows the sweep already reads (`:416`) and moves no ruling's scope term. *How often* is **the same for both classes and is stated once**: **`notification_tier_unschedulable_total` increments at most once per `(kid, tier)` per reconciliation tick**, a tick being one sweep of one tenant's scoped query (`:459`), with the deduplication an **in-memory set of tier ids scoped to that tick** — a local variable, so **no durable dedup row, no column, and no §1 migration item**, leaving R9's no-migration argument at the owner table below untouched. **The bound, stated as a bound rather than as an adjective:** the counter's rate is `unschedulable tiers × ticks × reconciler replicas`, and **none of those three is a function of the tenant's booking count** — which is the alert-storm property the previous sentence was reaching for, obtained by a route that exists. A tenant with 100,000 bookings and one bad `morning_of` produces **one** increment per tick per replica, not 100,000. The tick cadence and the reconciler's replica count are **not pinned by this ADR and do not need to be**: the claim is independence from booking volume, which holds for any value of either. **What the counter counts, stated rather than absorbed:** the number of `(tenant, tier)` pairs found unschedulable in a tick — **not** the number of bookings refused, which the reconciler's structured log line answers instead, and that line is already where *which* tier is answered (`:447`); so nothing is lost, it is simply not a metric, and the alert posture is unchanged (**non-zero is an alert**, as for `notification_reconcile_gap_total` at `:710`). **Withdrawn by name:** "**The check runs on the tier value, not per booking**", "**once per load per tier**", and "**never once per booking**" — the first and third are true of an offset tier and unsatisfiable of a day-anchored one, because for that class the check *does* run per booking and no tenant-level verdict exists to evaluate; the second is true of both classes only because the reconciler happens to load the value once per tenant per tick, which is an accident of the sweep rather than a stated property. **The disposition, the label set, the operator-only visibility, and the span test's input set are unchanged** — a tier that fails the test is still refused, counted at most once per tick, and alerted.

**The tier id is not a metric label, and that is a ruling rather than an omission.** A tier is tenant configuration of **tenant-controlled cardinality**, which is the enumeration surface [D9's rejected alternatives](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs) already rule out (`template_id` is admissible because it is a *closed server-owned* vocabulary; a tier id is neither). So `notification_tier_unschedulable_total` carries **`kid` + scope labels only**, exactly as D6's log/trace hygiene rule states, and **which** tier is offending is answered by two things that are already tenant- or operator-readable: the reconciler's structured log line, and the tenant's own `reminder_tiers` value. That value is tenant *configuration*, not an identity-row fact, which is why the counter is **operator-only** on [D9's visibility table](#who-may-read-a-label-the-visibility-rule) and why it adds **no tenant-readable series** — the span test at [the invariance](#why-the-tenant-visible-suppression-space-is-one-dimensional) is therefore unchanged by its existence.

**Two things this requirement deliberately does not do**, because both are R9's to decide and this ADR does not own the vocabulary. It does not pick a firing instant for `morning_of` — that is `product`'s, and any instant it picks is now checked against this property rather than trusted. And it does not scope the predicate on the tier's own due window instead of on `slot_start`, which `backend-lead` recorded as an **equally sound alternative**; the chosen form keeps one predicate for all tiers, including tiers added after this ADR, which is what makes "the scope term is sound for every tier **including future ones**" a property rather than an observation.

The bus leg needs the mirror-image half of the same argument, and it is [D7's `MaxAge`](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted) — a redeliverable message must always find its dedup row, which inverts the inequality the first revision asserted.

So a lost timer, a message purged by stream retention, a crashed worker, or a deploy that skipped the schedule all degrade to **late**, never to **absent**: the reconciliation query finds the missing `(booking, template)` pair and produces the dispatch row. **"Never absent" is now conditional on the [tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it), and that condition is a requirement on the vocabulary rather than an observation about it** — which is the difference between the guarantee holding and the guarantee holding for the three tiers that happen to be offsets. **Stated at its true width, because B6′'s fix is a weakening of the headline and a weakening has to be named as one:** the guarantee is **unconditional for every tier whose window closes before `slot_start`**, and for a tier whose *value* does not, the reminder is **absent** — counted on `notification_tier_unschedulable_total`, alerted, and named in the reconciler's log, so **loudly** absent rather than silently. That is precisely the distinction the requirement buys: the failure class above is "Not late — **absent**, and **silently**", and refusal is the one disposition that removes the second half while leaving the first. The remedy is a one-value change to `reminder_tiers`, owned by `product` (R9); no operator action on a notice is required, because no notice was ever produced. `notification_reconcile_gap_total` (D9) is the alert that fires when the query finds work, so the gap is visible rather than inferred. This is why D7's stream-retention objection is survivable and why D4 does not have to be right about delivery guarantees.

#### What "late, never absent" does **not** cover — three honest limits

The first revision stated the guarantee without its boundary. It has three, and each is a different mechanism:

1. **The query is per-tenant, not one scan** (`backend-lead` N3). It runs **once per tenant inside that tenant's scoped transaction**, so its cost is *N schemas per tick*, not one global statement. "Bounded by the tenant's own CONFIRMED bookings" is a reassurance about **one statement**, not about N schemas, and the inherited missing-`bookings`-index residual ([ADR-028](/docs/adr/ADR-028-rate-limit-counter-dimensions.md) D8; `tenant.go:89-108` declares no index on `Booking`) is multiplied by that N. **Owner `database-lead`**, same as D11/R4.
2. **It cannot recover a row that exists but never delivered** (`security` change 3). The query's predicate is "**no dispatch row** for `(booking, template)`". A `FAILED_TERMINAL` attempt **wrote** a dispatch row, so the pair is marked dispatched and the query will never re-derive it — the recovery mechanism and the failure record are the same artifact. The landed invite path survives the equivalent case only because it re-reads the **domain** row ([service.go](/apps/core/internal/journey/service.go) `:757-759`: "The invitation row remains the source of truth; delivery will converge once the backfill completes"), and a booking has no analogue of that row. **So "late, never absent" is true of the *trigger* and false of the *delivery*.** A `FAILED_TERMINAL` notice is recovered only by an operator replaying from the durable row — which is exactly why D5 makes that row queryable and why [the reason-code classification](#every-reason-code-classified-exactly-once) records which classes reconciliation can and cannot recover.
3. **It cannot run at all until every tenant's schema has the table** (`backend-lead` B3 — see [B3's materialization precondition](#the-materialization-precondition-a-new-notice-table-does-not-exist-in-any-existing-tenant)). Without it the query throws against the missing relation and **stops covering that tenant without reporting anything** — a silent loss of the design's own correctness mechanism, which is the worst possible failure mode for a reconciliation job.

#### The materialization precondition: a new notice table does not exist in any existing tenant

**Stated as a precondition of D4's guarantee, because D8's ruling makes "late, never absent" false until it is met** (`backend-lead` B3). `EnsureTenantSchema` materialises each `TenantModels()` member with `CREATE TABLE IF NOT EXISTS` ([tenant.go](/apps/core/internal/models/tenant.go) `:399-407`), and its only non-test callers are **tenant birth**: [provisioner.go](/apps/core/internal/provision/provisioner.go) `:503` and [store.go](/apps/core/internal/seed/store.go) `:151`. There is **no path that re-converges an already-materialised schema**, and [migration-policy.md](/docs/architecture/migration-policy.md) §1 says so outright: "Tenant tables are materialized via `EnsureTenantSchema`, never via iterating AutoMigrate across tenants … per-tenant tables are created **on demand**."

Consequences, all three load-bearing:

- A new notice table lands **only in tenants provisioned after the model ships**. For every pre-existing tenant the dispatch write fails with `relation "…" does not exist`.
- D5 classifies a deterministic defect as **terminal and alerting** — so the first deploy produces **one alert per pre-existing tenant**, which is the storm D5's terminal classes exist to prevent, arriving *because* of D5.
- D4's reconciliation query throws against the same schema, so the design's stated correctness mechanism **silently stops covering those tenants** — no `notification_reconcile_gap_total` increment, because the job never got to run.

**Precondition, named with an owner.** Before the worker or the reconciliation job starts: **enumerate every existing tenant schema and run `EnsureTenantSchema` for each.** The enumeration source is named in [D8's actor rule](#the-sweeping-actor--not-ruled-before-review) — `public.tenants`. **Owner `database-lead`**, and this is the same drift class as **`TKT-216`**, still `open`; this ADR references it rather than duplicating it, and that reference did not previously exist. **D11's "landed and running together" is necessary but not sufficient** — running together on an unmaterialised schema is still broken, which is why the conformance step is enumerated rather than assumed.

**What this ruling does NOT do.** It does not overturn Timer-A/Timer-B. They fire transitions — one of them refunds money — and `TKT-188b:93` is landed, tested, and explicitly conditioned on "§3's design (Temporal) governs **until an architect rules**". Ruling for them now would be a rewrite of working code for no security or correctness gain, so this ADR ratifies the landed position and records `ADR-002:22`'s `slot-hold expiry` example as stale **by landed code** rather than by this decision ([Supersedes and Amends](#amends--adr-00222)). The cost of that choice is stated: a repo reader comparing `ADR-002:22` to `TKT-188b:93` finds a disagreement, and this section is where the disagreement is resolved.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| **Temporal for everything** (ADR-007:405 as written) | Pays durable-history cost and a worker-fleet dependency for a job with no compensation, and leaves a key (`{tenant_id}`) that its own appendix forbids. Would also invalidate landed, tested Timer-A/Timer-B code. |
| **JetStream for everything** (ADR-002:22 read literally, including slot-hold expiry) | Moves a **money-bearing, transition-firing** timer off the engine that already runs it and whose compensation semantics the saga relies on, for no gain. Literal maximalism is not the class test. |
| Temporal for reminders, deferred until a worker exists | Leaves P1 open, leaves `TKT-188:40` and `TKT-155d:74` blocked, and buys nothing: with level-triggered reconciliation the choice is reversible and cheap, whereas leaving it open is the status quo this ADR exists to end. |
| Schedule reminders with the saga as a child workflow | Makes a reminder's lifetime the booking saga's lifetime, so an open saga accumulates a reminder history per tier per booking, and a workflow that outlives its own purpose is the retention problem `ADR-002:26` exists to prevent. |
| An in-process ticker, no bus | Per-pod timers with no shared state: two pods schedule the same reminder and the dedup window is a race, not a guarantee. Rejected — and it is also `TKT-188b:93`'s recorded rejection for the same reason. |
| Store the scheduled instant in the booking row and let a reader compute "due" | That **is** level-triggering, and it is the reconciliation half of this ruling rather than an alternative to it. Recorded because it is the cheapest possible implementation and the one a builder should recognise as already-ruled. |

### D5 — Failure semantics: fail-closed at the notice, fail-open at the domain

**Ruling.** Two postures, deliberately split, and they replace `ADR-007:412-435`'s `log.Error` → `return nil`:

| Concern | Posture | Why |
| --- | --- | --- |
| **The booking transition** | **never rolls back.** A notification failure must not un-expire a booking, un-refund a deposit, or release a slot again | The saga already has this right and it is upheld: `emit` alerts and reports `EventPending`, and the expiry still completes (`saga.go:1184-1199`; the port contract at `saga.go:556-560`: "a slot must not be held because a notification bus is down") |
| **The notice** | **fail-closed.** Every attempt ends in exactly one of `DELIVERED` · `FAILED` · `SUPPRESSED`, durably, and every non-`DELIVERED` outcome alerts and increments a counter | Without a terminal per-attempt state there is no way to tell delivered from dropped — `ADR-007:430-435` conflates them, which is why P2 is a substance defect and not a style one |

**Every attempt terminates in a recorded state.** `FAILED` is retried with bounded backoff; on exhausting the bound it becomes `FAILED_TERMINAL` and stays queryable rather than disappearing. `SUPPRESSED` is the intentional no-send: consent withdrawn (D10), recipient absent, the recipient unresolvable (D3 Phase A), or the kill switch off. `SUPPRESSED` exists so that "we deliberately did not mail this" is a **distinguishable, countable state** rather than a `FAILED` that pages someone or a success that lies.

#### Every reason code classified exactly once

The first revision left two of D3's three closed reason codes falling through all three buckets (`security` change 3), which is a defect rather than an omission because an unclassified code has no defined retry behaviour and no defined counter. **Every code lands in exactly one class, and each row states whether D4's reconciliation can recover it** — because a row that wrote a dispatch record can never be re-derived (see [limit 2](#what-late-never-absent-does-not-cover--three-honest-limits)).

**The vocabulary is pinned here, once, and it is closed at ten codes** — and pinning it is a **self-audit finding of round 3, not a reviewer's**: the fold fixed the *instances* (`security` change 3) but left the table claiming to be "the authoritative classification of every closed reason code" while (a) naming three of its rows in **prose** where D9 names the same three by **different slugs** (`cross-tenant`, `template-unknown`, `transient`) — so a builder cannot implement `notification_failure_total{reason}` from D5 and D9 together without an undocumented translation — and (b) **omitting three codes that the rest of this ADR names**: `consent-withdrawn` and `kill-switch-off` (both named in D5's own prose above and in D9's `suppressed_total`), and `backpressure-exhausted` (introduced by D11 rule 5 last round, classified `FAILED_TERMINAL` there and in **no table**). That is the same defect `security` change 3 was raised for, one level up: unclassified codes have no retry behaviour and no counter. The table below is now the single source; **any code not in it is not in the vocabulary.**

| Reason code (canonical slug) | Emitted when | Class | Bound | Recoverable by D4's reconciliation? |
| --- | --- | --- | --- | --- |
| `cross-tenant` | resolution would leave the tenant scope (D3 rule 5) | **TERMINAL** + alert | none — never retried | **No** — dispatch row exists; operator replay only |
| `template-unknown` | a `template_id` with no registry entry (D6 rule 2) | **TERMINAL** + alert | none — deterministic build defect | **No** — same |
| `ciphertext-null` | the resolved address column is NULL | **TERMINAL** + alert | none | **No** — and this is the sharp one. The landed invite path keeps its convergence property only because the **domain row is re-read** ([service.go](/apps/core/internal/journey/service.go) `:756-760`); a booking has no analogue, so an un-encrypted address is **permanent loss by accident**. Ruled terminal explicitly so it stops being accidental, and an alert — a class that is *silent today* is worse than one that pages. |
| `backpressure-exhausted` | the per-tenant backlog is at its ceiling (D11 rule 5) | **TERMINAL** + alert | none — never retried (a retry would only re-fill the queue) | **No** — dispatch row exists. **Under Phase A the ceiling is unreachable**, so this code is Phase-B-and-transport-only |
| `decrypt-failed` | the Transit seal/unseal call failed | **RETRYABLE → `FAILED_TERMINAL`** | **bounded**, ≤3 attempts, exponential backoff, then terminal | **No** — retry is the mechanism; reconciliation is not |
| `transient` | the transport refused or dropped the send | **RETRYABLE → `FAILED_TERMINAL`** | **bounded**, ≤3 attempts, exponential backoff, then terminal | **No** — retry is the mechanism |
| `recipient-absent` | the recipient's **anchor row no longer exists** — e.g. a pre-identity invite row destroyed at accept (R10) | **SUPPRESSED** | none — intentional | **No** (and should not be: there is nobody to mail) |
| `recipient-unresolvable` | no sealed address column exists for this subject — **the Phase-A steady state** (D3) | **SUPPRESSED** + alert (transitioning to Phase B) | none — a schema gate, not a transient | **No** — and its counter is the signal that Phase B is still owed |
| `consent-withdrawn` | a promotional template with no per-`(tenant, subject)` consent record (D10) | **SUPPRESSED** | none — intentional | **No** (and should not be: the policy is the answer) |
| `kill-switch-off` | `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` is off (D3) | **SUPPRESSED** + alert | none — an operator action | **No** — and deliberately **not** retried, which is why the off-state is `SUPPRESSED` rather than `FAILED` |

**`recipient-absent` and `recipient-unresolvable` are not synonyms, and the first revision never said which to emit.** `recipient-unresolvable` is the **Phase-A schema gate**: the subject exists, the column does not, so there was nothing to read. `recipient-absent` is the **anchor-gone** case: the subject's row itself no longer exists, so there is nothing to de-duplicate against or mail (R10's destroyed invite). The classification is the same (`SUPPRESSED`) and so is the visibility (both operator-only, D9), but a builder choosing between them needs the distinction, and conflating them would report a schema gate as a data-loss event.

**The bound is stated, because "bounded retry" without a bound is not a decision** (`backend-lead`'s standing question). **≤3 attempts per `(intent, channel)`, exponential backoff, then `FAILED_TERMINAL`, queryable, never retried automatically.** `decrypt-failed` is retryable specifically because OpenBao seal/unseal and Transit rate limits are **transient in the way a mail transport is not** — a wrong key name or an unresolvable L3 key is a config defect that would simply repeat, so it is also alerted on the **first** occurrence rather than only at exhaustion.

**`DELIVERED` has no producer until a transport is adopted** (`backend-lead` B4). Verified in this pass: `rg 'smtp|mail|gomail|sendgrid|ses|postmark' apps/core/go.mod` → **no matches**; `rg '"net/smtp"'` across all Go sources → **no matches**; the only two implementors are `NoopEmailSender` (prints, [email.go](/apps/core/internal/journey/email.go) `:68`) and `SilentEmailSender` (returns `nil`, `:83`). So D5 rules `DELIVERED` / `FAILED` / `FAILED_TERMINAL` / `SUPPRESSED`, D9 rules five counters keyed on `outcome`, and D7 rules a delivery leg — **all over a sender that does not exist.** The ADR rules the *semantics* of a delivery it declines to select, which is correct (a vendor is an adoption decision with a license check), but it must say the selection is **missing**: **transport selection is a named precondition, owner `backend-lead`, exactly as `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` is a named precondition** (D11). Until it lands, `DELIVERED` is unproducible and the honest first-deploy state is that every attempt terminates in `SUPPRESSED` or `FAILED_TERMINAL`.

**One interface, two failure contracts — resolved here** (`backend-lead`'s standing question, second half). Widening the port forces a decision about whether the invitation call site keeps its best-effort posture while the booking path does not. **Ruled: the port expresses the notification contract, and the invitation path is migrated onto it — its best-effort posture is preserved as an explicit, narrow carve-out, not as the port's default.** The reasoning is that `journey/service.go:739-743`'s constraint ("no idempotency outcome is stored yet … failing here would push the client to retry into a duplicate row") is a genuine property of **that flow**, and keeping it does not require the port to carry two contracts: the carve-out is a *call-site* decision (the invitation path catches a send error and keeps its 201), while the port's own contract is uniform (every attempt is recorded). **What is forbidden is the port itself acquiring a best-effort mode** — a `Send(ctx, …) error` whose error a caller may ignore *by contract* would re-create the `SilentEmailSender` defect one layer up.

#### Reconciling the two landed postures

`TKT-229` R6 records two outward-facing channels with different failure observability. Both are inspected, and **neither is adopted**:

| Landed posture | Where | Verdict |
| --- | --- | --- |
| `BookingEventSink` — alert on error, swallow, report `EventPending` | `apps/core/internal/booking/saga.go:1189-1199` | **Adopted as the shape; the notification path adds durability beside it — and the saga's own contract is NOT changed.** The first revision's cell read "Adopted as the shape, **extended**", which a builder could read as licence to reshape the field (`backend-lead` N4). It is not: **`EventPending` is unchanged.** It is an exported field on the API-facing `TransitionOutcome` ([service.go](/apps/core/internal/booking/service.go) `:569`), it flows into the Temporal activity results ([workflow.go](/apps/core/internal/booking/workflow.go) `:190,509,578`), and five references in `saga_test.go` pin it. **What "extended" means: the notification side adds its own durable attempt record and leaves `EventPending` as the crash-window detector it already is** (D7). It is the better of the two postures because the failure is *observable and correlated to a caller-visible outcome*; what it lacks is durability, since `EventPending` is an in-memory struct field and dies with the process |
| `EmailSender.Send` — write stderr, keep the 201 | `apps/core/internal/journey/service.go:768,773-774` | **Rejected as a notification posture.** Stderr is not an alert, not a counter, and not correlated with a notice identity |
| `SilentEmailSender.Send` — return `nil` for everything, selected under the prod profile | `apps/core/internal/journey/email.go:83,92` | **Rejected outright, and this is the strongest single argument for D5.** Under the prod profile every send **succeeds, unobservably, having gone nowhere**. That is fail-open *and* silent: no error to alert, no counter to move, and a caller that checked the return value would conclude delivery happened |

**The one posture reconciled onto: alerted, counted, durable, retried.** The saga's alert vocabulary (`event-sink-failed`, `event-sink-unavailable`) is the precedent for how this repo names an outward-channel failure, and the notice path uses the same shape with a notice-scoped vocabulary.

**Fail-closed applies to the two mis-delivery classes specifically, and they are terminal, not retryable:**

1. **Cross-tenant resolution** — abort, alert, never retry. `TKT-144:48`'s reasoning governs: "A dropped reminder is recoverable and visible; a wrongly-sent cross-tenant notice is a disclosure incident."
2. **Template resolution failure** — refuse the send, alert, never retry. An unknown or undeclared template is a build defect, and retrying it produces a repeated alert storm rather than a mail (`TKT-151:23`: "unknown template → refuse").

**Retryable:** transient transport failures, which is what `TKT-144:31` means by "send failure → logged + retried per policy, never a silent state change", plus `decrypt-failed`. **The authoritative classification of every closed reason code — including the bounds and which of them reconciliation can recover — is [the table above](#every-reason-code-classified-exactly-once); this paragraph states the two terminal mis-delivery classes, not the whole vocabulary.**

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Adopt ADR-007 §3.5 fail-open (log and return nil) | Already decided against by `TKT-144:48`, and the reason is sound: a dropped reminder is recoverable, a mis-sent notice is a disclosure incident, and fail-open is the posture that makes the first one invisible. |
| Adopt the saga's posture unchanged — alert and swallow | `EventPending` is an in-memory field, so after a crash the record that a notice was pending is gone. Alerts are not state. |
| Adopt `journey/service.go:768` (stderr only) | Not an alert, not a counter, not correlatable to a notice. Kept only for the **invitation** path, where its documented constraint is real and narrow: no idempotency outcome is stored yet, so failing there would push the client to retry into a duplicate row (`journey/service.go:739-743`). That constraint is a property of the invitation flow and does not transfer to reminders. |
| Adopt `SilentEmailSender` semantics as the prod default | It is a *delivery-off* switch (`email.go:79`: "delivery off, issuance unaffected"). As a notification posture it is fail-open **and** unobservable — see the table above. If delivery must be off in prod, the correct expression is `SUPPRESSED` (a counted, alerted state), not `nil`. |
| Fail closed at the domain too — refuse to complete a booking whose notice failed | Couples a money path to a mail provider. `saga.go:556-560` already names why that is wrong: "a slot must not be held because a notification bus is down". |
| Retry everything, bounded | Mis-delivery and template defects are deterministic; retrying them converts a single alert into an unbounded one and, in the mis-delivery case, widens the exposure. The two classes are terminal. |
| Queue indefinitely until delivered | An unbounded queue for a notice about an expired booking is a store of stale mail; bounded attempts plus a queryable `FAILED_TERMINAL` is the honest outcome, and the row is what an operator replays from deliberately. |

### D6 — Template and rendering ownership: server-owned, closed vocabulary

**Ruling.** A notification carries a `template_id` and a **fact map**, never a rendered message. Rendering is server-side, at the delivery adapter, downstream of the bus. The template vocabulary is closed, server-owned, and per-tenant-resolvable; a `template_id` with no entry is **refused**, never rendered from a default.

This replaces ADR-007:428's inline ternary (`req.ReminderType == "24h" ? "Your session is in 24 hours" : "Your session starts in 1 hour"`), which hard-codes presentation at the call site and puts the message body in a workflow argument — the class `ADR-002:26,30` constrains histories against and the class `ADR-007:813` rejects.

**Four rules:**

1. **Closed, enumerated vocabulary.** Every template is registered with an id, a per-tenant sender binding (D2's email row; `TKT-144:30`), a declared **purpose** (D10), and a fact schema. `TKT-144:29`'s rule — "every booking template enumerated; no inline/custom templates at send time" — is adopted verbatim.
2. **Refuse on unknown.** `TKT-151:23`: "Template allowlist enforcement at send time (unknown template → refuse)". Refusal is terminal (D5), not a fallback render.
3. **No body on the bus.** `docs/architecture/architecture.md:130` — "NATS carries events and signals, not domain data" — and a rendered body is domain data that carries a person's booking facts. Only `template_id` and the fact map cross the bus; rendering happens inside the tenant scope at the adapter.
4. **Per-tenant sender identity, never per-tenant template bodies.** Templates are server-owned; the tenant controls the **sender identity** it sends as (`TKT-144:30`), not the message text. That asymmetry is deliberate: `bookingconfig`'s mass-assignment allowlist already rejects unknown keys 422 rather than dropping them (`apps/core/internal/bookingconfig/allowlist.go:129-173`), so a per-tenant `reminder_templates` key does not exist and would be a deliberate widening of that allowlist — which is an allowlist change for its own ticket, not something an ADR grants by implication. Today the only reminder-adjacent key accepted on `org_booking_policies` is `reminder_tiers` (`bookingconfig/allowlist.go:38`), and it is read by nothing (D11's R9).

**Log and trace hygiene.** No rendered body, no address, and no template-substituted string appears in any log, metric, trace, span, or error. Labels are `kid` + scope only, per `docs/architecture/signup-fields.md:147` — **and, so this rule does not depend on an untracked source, per two tracked restatements of the same clause: `docs/architecture/crypto-layers.md:86-87` ("never appear in logs, metrics, traces, or spans — `kid` plus scope labels only") and `docs/architecture/tenancy-data.md:103-104`.** This is the D3 rule restated for the rendering layer, because a render is the most likely place for a name or a time to escape into a log line.

**The hygiene rule covers the recipient *handle* too, not only post-resolution values** (`security` round 2, change 5 — accepted in full). The first revision's rule named rendered bodies, addresses, and template-substituted strings, all of which are **post-resolution** values, and said nothing about **`subject-ref`** — which is what a notice is *keyed* on, what D4's reconciliation query needs to find a booking, and what D5's operator replay needs to find a notice. **A `(tenant, subject-ref)` tuple in a log line is a stable per-person correlator**, and the corpus's own position is that `sub`-bearing values are deliberately kept out of log-safe identifiers: `ADR-026:109` makes `{kref}` random "precisely so the kid carries **no per-person correlator**", and `ADR-025:89` holds `signer_kid` "routing-only, never an identity correlator". So the rule is extended, explicitly and by naming the two paths that would leak it:

- **`subject-ref` never appears in any log, metric label, trace, span, or error**, in the operator replay path included. Replay identifies a notice by its **durable row identity** (`(TenantScope, TriggerRef, Channel, TemplateID)` — D1's tuple, all four opaque), which is exactly what the notice is keyed on and carries no per-person value. The operator replay path is named here because it is where a `(tenant, subject-ref)` pair would otherwise be *most* natural to write, and therefore where it would actually appear.
- **The same holds for D4's reconciliation query** and any log it emits: a gap is reported per `(booking, template)`, never per subject.

This is the field-level companion to [D6's fact-map no-PII rule](#the-fact-map-closed-enumerated-field-level-no-pii-and-bounded) part 2, and it is the same discipline applied to the one value that is PII-adjacent without looking like it.

#### The fact map: closed, enumerated, field-level no-PII, and bounded

The first revision put a **durable** fact map in D1's Intent tuple and on the bus in D7, while rule 3 justified the bus ban as "`architecture.md:130` — 'NATS carries events and signals, not domain data' — and a rendered body **is domain data that carries a person's booking facts**" — and then shipped the same facts unrendered. `security` change 7 is right that the rule contradicted itself; the distinction is real but was never drawn. It is drawn now, in four parts.

1. **What is banned and what is permitted, precisely.** Rule 3 bans a **rendered** body — prose assembled by server-controlled template text, whose content and length are both unbounded. The fact map is a **closed, enumerated field set per `template_id`**, machine-valued, whose arity is fixed by the template's declared schema and whose values are already tenant-scoped facts that exist in the tenant's own schema. So: **no free text, no rendered prose, and no per-template computed sentence crosses the bus.** The rule and the payload are now consistent because the payload is bounded and the ban is on the unbounded thing.
2. **The fact schema is closed and enumerated per template, with an explicit no-PII field rule.** Every field of every fact schema is declared at registration alongside the template's `id` and `purpose` (rule 1), and **a field whose value is or derives from a person other than the recipient is refused at registration** — a name, an address, a phone number, a free-text note, a display name. The MVP vocabulary is the subject's **own** booking facts (slot start, duration, status, a booking-scoped reference), which the booking row already holds. **The fact-schema registry is covered by the same shape-guard family as [D3's (b) and (c)](#rule-2-as-a-construction-requirement-not-a-comment)**, so a fact field of a PII-bearing type fails the build rather than a review.
3. **The durable Intent row carries a stated retention bound.** The first revision stated **no retention value for notice bodies anywhere** in D1, D5, D7, or D9 — an unbounded retention surface shipped by omission. **Bound: an Intent row is retained for 30 days after its attempt reaches a terminal state (`DELIVERED`, `FAILED_TERMINAL`, `SUPPRESSED`), and an attempt row for the same 30 days; both are then purged.** A notice is a transient communication, not a record of account activity, and 30 days exceeds D7's longest retry horizon (≤3 attempts with backoff, D5) with margin while bounding the surface. **The number is this ADR's ruling and its owner may tune it; the existence of a bound is not tunable**, because an unstated bound is the defect. **Purge is part of the design, not an operational task** — it is D7's `MaxAge` constrained against it, and it is the **upper** bound on `MaxAge` rather than the lower one (below). **Owner: `backend-lead`,** alongside R14 and R15 and for the same reason: a bound whose enforcement has no named owner is an aspiration, and this one is load-bearing for D7's dedup invariant. **A late purge is in the safe direction** — the dedup row outliving its bound still dedups, so the failure mode is a longer-than-stated retention window, never a duplicate mail. **An absent purge is the dangerous direction**, because D7's inequality is stated *against* this bound: it would silently hold a tenant's notice rows forever, which is the unbounded-retention surface the first revision shipped by omission.

   **The purge has exactly one required consumer-side obligation, and it is a scope term, not a query filter** (`backend-lead` round 2, F2 — accepted in full). Two things may consult a purged-row question, and they need opposite treatment:

   | Consumer | Obligation | Why |
   | --- | --- | --- |
   | **D4's reconciliation query** | must be scoped so it **cannot re-derive** a purged notice: `slot_start >= now()` ([above](#level-triggered-reminders-the-source-of-truth-is-a-query-not-a-message)) | sound **given the [tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it)**, which is what makes every tier's window close before `slot_start`; the query horizon and the purge bound are then disjoint by construction rather than for the three tiers that happen to be offsets |
   | **The consumer's dedup on `TriggerRef`** | must outlive **every message the stream can still redeliver**, which pins D7's `MaxAge` **at or below** this bound | a redelivered message with no Intent row dedups against nothing and mails again — and at-least-once is a decided property, not an accident |

   Stating it the other way round (as the first revision did — "the query must never read a purged row") is incoherent, because the query *is* the thing that must not come back to the purged booking. **The replay window is therefore also 30 days**: a `FAILED_TERMINAL` notice is operator-replayable (D4 limit 2, D5) only until its rows purge, and that bound is now named rather than left to be discovered.
4. **D7's bus field list is reconciled with rule 3**, by naming the fact map there explicitly with its closed-schema constraint attached, rather than leaving the two sections to be read as contradicting each other.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Keep ADR-007:428's inline ternary | Presentation decided at the call site; the body becomes a workflow argument, colliding with `ADR-002:26,30`; and it is exactly the "inline/custom template at send time" `TKT-144:29` forbids. |
| Render client-side from the fact map | Moves the message into the client, which then holds a rendered booking notice — a plaintext copy outside every control D3 establishes. Rejected for the same reason `ADR-001:20`'s session-metadata posture is not extended to message bodies. |
| Per-tenant authorable templates | An allowlist widening plus a stored-template PII surface plus a cross-tenant rendering path, for zero product value at MVP. `bookingconfig/allowlist.go:129-173` already treats unknown keys as 422-and-refuse, so this is a deliberate exception, not a default. |
| One generic template with a slot map | Slot maps are templates with the audit trail removed: the fact map becomes the vocabulary, and an unlisted fact silently disappears or silently ships. A closed per-template fact schema is the same discipline applied per template. |
| Fall back to a default template on lookup failure | Recreates fail-open at the presentation layer: a typo'd or un-migrated `template_id` mails a real person the wrong message, and `FAILED` is the correct outcome. |

### D7 — Transport: a `notify.` root and its own stream, never `audit.`

**Ruling.** The notification intent rides a **new subject root `notify.`** on **its own JetStream stream**. It does not ride `audit.` and does not ride the `AUDIT` stream. The saga keeps calling the `BookingEventSink` port unchanged (`saga.go:553-563`); the notification worker is that port's first real implementation, which is the layering `apps/core/internal/booking/audit_seam.go:22-42` already argues for ("This package CALLS, TKT-150 SIGNS") — `booking` must not learn what a bus subject is.

**Why `AUDIT` is the wrong stream, item by item.** `apps/core/internal/audit/relay/stream.go:23-38` is configured for audit retention and every one of its parameters is wrong for a user-facing notice:

| `AUDIT` config | Value | Why it is wrong for a notice |
| --- | --- | --- |
| `Duplicates: 2 * time.Minute` | `:36` | The dedup window is shorter than any plausible retry horizon, and it is shorter than a reminder's lead time. A re-published notice is re-delivered — the mail the customer receives twice — while a real retry at +5 min is treated as a distinct message |
| `MaxAge` (7d default) | `:24-26,32` | A notice whose delivery is pending across a weekend is purged before anyone retries it. Correct for a rolling audit window, wrong for a queue |
| `MaxBytes` 5GB + `Discard: DiscardOld` | `:33,35` | Under pressure the stream **silently drops the oldest** — a silent-loss path, which R6 exists to eliminate. An audit record losing a race is tolerable; a customer's refund notice losing one is not |
| `Subjects: audit.>` | `:15` | Reusing the root makes every `audit.`-scoped consumer, ACL, dashboard, and cross-tenant mirror ingest notices. ADR-024's storage decision is per-tenant audit tables with JetStream **cross-tenant mirroring** — a user-facing notice must not inherit that retention and mirroring posture |
| `StreamName = "AUDIT"` | `:11` | The stream is named for its purpose. A notice in a stream called `AUDIT` is a lie an operator will read six months later |

`audit.` and `audit.platform.` are the only subject roots in the repo (`apps/core/internal/audit/relay/nats.go:95,102`), so a new root is genuinely new — and it is a **companion root in the sense the gate means**, not a fork: same NATS server, same mTLS posture, same outbox→publish chain from ADR-009, same JetStream. New in name, retention, and authorization only.

**What crosses the bus, and what does not.** Across: `TenantScope` (opaque kid), `TriggerRef` (D1's closed union, including `Reason`), `BookingID`, `Type`, `From`, `To`, `At`, `Reason`, `SlotReleased`, `Refunded`, `RefundID` — i.e. `BookingEvent` as landed — plus the notification's own `(channel, template_id, recipient-anchor)` and **the fact map, under D6's closed-schema and no-PII-field constraints** (this is the reconciliation D6 rule 3 owes: the payload crossing here is enumerated and machine-valued, not rendered prose). Never across: a recipient address, a rendered body, or any PII. This inherits `BookingEvent`'s own discipline (`saga.go:524-529`) rather than widening it.

#### Delivery guarantees — every parameter named, including the one the first revision omitted
 JetStream with **explicit ack**, so an unacknowledged message is redelivered after the worker's ack wait; at-least-once, deduplicated by D1's `TriggerRef` on the consumer side, never by the stream's 2-minute window.

| Parameter | `AUDIT`'s value | `notify.` — decided here | Note |
| --- | --- | --- | --- |
| `Replicas` | `1` — "single replica for dev; 3 for prod" ([stream.go](/apps/core/internal/audit/relay/stream.go) `:37`) | **3 in prod, 1 in dev** | **`backend-lead` B8 is right and the omission was material**: a notice queue whose prod replica count is unstated has not had its durability decided, and replicas decide whether a notice survives a node loss — a strictly bigger question than the 2-minute dedup window the ADR did address. Replicas must be configured per environment, so this is a value the deploy profile carries, not a code default |
| `MaxAge` | 7d ([stream.go](/apps/core/internal/audit/relay/stream.go) `:24-26,32`) | **constrained on both sides: `> ` the longest retry horizon (≤3 attempts with backoff, D5) and `≤ ` D6's 30-day purge bound.** The value itself is `devops-lead`'s (R7); the **inequality is this ADR's**, and the second half is the half that was wrong before | **The upper bound is the dedup invariant** (`backend-lead` round 2, F2 — accepted in full): with explicit-ack at-least-once, any message the stream can still redeliver must be younger than its own dedup row's lifetime, or it dedups against nothing and **mails a real person a second time**. So `MaxAge ≤ purge bound` is what makes D1's at-least-once-plus-dedup pair sound. The first revision asserted `> ` D6's retention, which is the **wrong direction**: it guarantees a redeliverable message outlives its dedup row. The honest cost of the corrected direction is named at [the retention paragraph](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted) below — and note `AUDIT`'s 7d is *inside* both bounds, so inheriting it would not have been wrong on this axis |
| `Duplicates` | 2m ([stream.go](/apps/core/internal/audit/relay/stream.go) `:36`) | **does not carry dedup** — the consumer dedups on `TriggerRef` | The stream window cannot dedup a 30-day identity |
| `Discard` | `DiscardOld` ([stream.go](/apps/core/internal/audit/relay/stream.go) `:35`) | **`RejectNew`** (or equivalent backpressure), **never `DiscardOld`** | Silent-loss path; R6 exists to remove it |
| `MaxBytes` | 5GB ([stream.go](/apps/core/internal/audit/relay/stream.go) `:33`) | **set, with an alert on the stream's byte-used ratio** | Unbounded bytes is the other silent-loss shape |
| `Subjects` | `audit.>` ([stream.go](/apps/core/internal/audit/relay/stream.go) `:15`) | `notify.>` | New root (see above) |

Retention tuning here is a configuration detail rather than a correctness argument **only because D4 makes a purge a latency event** — and that is now stated with its bound rather than asserted.

**What the corrected `MaxAge` bound costs, stated rather than absorbed.** Holding `MaxAge` at or below the purge bound means a worker outage longer than `MaxAge` loses the message outright — and **only the reminder arm can recover that**, because D4's reconciler is scoped to due tiers on `CONFIRMED` bookings. A lost **saga-triggered** notice (a cancellation, a refund, an expiry) has no reconciler at all: recovery is operator replay from the durable row, within the same 30-day window (D6 part 3). That cost is already ruled and bounded elsewhere — D4 limit 2 names operator replay as the only recovery, and [D7's acknowledged gap](#the-sagas-direct-sink-call-is-acknowledged-as-a-bounded-gap) names `EventPending` as the detector for the emit-side window — so the corrected inequality adds no new failure class. **It is recorded here because the alternative is worse**: an over-long `MaxAge` turns a *late* notice into a *duplicate* one, and D4's whole thesis is that late is survivable while a customer mailed twice about a refund is a support incident.

#### The worker's runtime, and the seam's placement

**Where it runs — a separate cobra binary, `apps/core/cmd/notify-relay`** (`backend-lead` B9). Every item D7 hands to `devops-lead` was scoped on a runtime the ADR never named. The repo's **only** precedent is a separate cobra binary: [audit-relay/main.go](/apps/core/cmd/audit-relay/main.go) `:26` (`main`), `:76` (`runRelay`), `:99` (`EnsureStream`) — against a `apps/core/cmd/core/serve.go` that is 12 lines of `server.Run`. **Ruled: a separate deployment unit, not a goroutine in `serve`.** A `notify.` root means a new subject namespace, and a durable pull consumer with explicit ack means a long-lived process with its own lifecycle, its own scaling story, and its own failure domain. Folding it into `serve` would couple notice delivery to HTTP request-liveness: a `serve` restart must not be a notice-queue restart, and a notice backpressure condition must not consume HTTP workers. A new subject root also means **new ACLs and new dashboards** scoped to that binary's credential, which is a sharper boundary than a shared process. **Owner `devops-lead`** for the deployment unit; `backend-lead` for the binary.

**Where the seam lives — extracted to `apps/core/internal/notify`, reversing `TKT-099:51`** (`backend-lead` B7). The first revision widened the interface and **never mentioned placement**, so `TKT-099:51` survived on a condition that is now met. That decision co-located the seam over a new `internal/notify` package — "premature abstraction — one interface, one impl, one caller" — and **named its own extraction trigger**: "If T4/B1/SMS follow-ups add more senders, extracting a package then is cheap." The condition is met and exceeded: six emission sites, a **second** decrypt site, a worker, a template registry, and a kill switch. **Ruled: `internal/notify` is created; `journey/email.go`'s `EmailSender` and its two implementors move there; the journey package keeps only its one call site and delegates the decrypt** to the package-level resolver [D3 requires](#the-shape-that-keeps-it-one-boundary) so that two decrypt implementations never exist. The reversal of `TKT-099:52` (the four-positional-string shape) is unaffected and stands on its own evidence (`backend-lead` confirms it in its item 10).

#### The saga's direct sink call is acknowledged as a bounded gap

`emit` calls the sink inline and reports `EventPending` in memory (`saga.go:1184-1199`); there is no outbox row for a `BookingEvent` today. So between the saga's emit and the worker's durable dispatch row there is a window in which a crash loses the trigger. It is **bounded and detected** rather than closed here: `EventPending` is the detector, `notification_reconcile_gap_total` is the backstop, and closing the window properly means an outbox row in the booking transaction — which is ADR-009's pattern applied to the saga, and that is a **build-ticket** item for `backend-lead`, named here rather than quietly assumed.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Publish under `audit.` on the `AUDIT` stream | Inherits a 2m dedup window, a 7d purge, and `DiscardOld` silent-drop, and puts a user-facing notice into an audit retention and cross-tenant-mirroring posture. See the table above. |
| Publish under `audit.<tenant>.` with a new stream | Keeps the misleading root. A subject root is a namespace boundary an operator and an ACL both read; reusing `audit.` means every audit-scoped grant now reaches notices. |
| No bus — the saga calls the sender directly | Recreates ADR-007 §3.5's coupling, makes the booking package depend on mail, and gives nowhere to put retry or the per-attempt record D1 requires. It also breaks `docs/architecture/architecture.md:130`'s separation, which keeps events off the transactional path. |
| Temporal as the notification transport | Rejected by D4 for reminders; for the *delivery* leg specifically, a workflow per notice is durable history per mail (D4 reason 2). |
| At-most-once (ack before send) | Loses a notice on a crash mid-send with no record. The landed repo posture is already at-least-once with `EventID` dedup (`saga.go:531-535`); keeping at-least-once and making the **consumer** idempotent is the consistent choice. |
| Reuse `AUDIT` with a longer `MaxAge` and no `DiscardOld` | "Fixing" the audit stream for a second purpose couples audit retention to notice retention, and `relay/EnsureStream` (`stream.go:41-43`) is idempotent — so the next audit config change would silently revert the notice tuning. |

### D8 — Tenant isolation: schema-scoped, not column-scoped, not RLS

**Ruling.** Any notice state — the dispatch record (D1) and, if Q2 promotes it, the notice store — is a **`TenantModels()` member in a `tenant_{tid}` schema**. It carries **no `tenant_id` column** and **no RLS policy**. The subject row is addressed by its opaque kid inside the tenant schema, and tenant isolation is the schema boundary.

**The rule, and the three sources that already state it:**

1. "Tenant isolation is enforced by Postgres schemas, not by a `tenant_id` column on tenant-scoped tables … the application sets `search_path` on the connection so that queries resolve against that schema only" — `apps/core/internal/models/doc.go:5-9`.
2. `SchemaName` composes `tenant_{tid}` and is "the single source of truth for the mapping" — `apps/core/internal/models/tenant.go:244-249`.
3. The rule is **test-enforced**: any column literally called `tenant_id` on a tenant model fails the build — `apps/core/internal/models/models_test.go:69-71`.

**Why notices are tenant-scoped and not platform-global.** A notice is addressed to a subject *within* a tenant and read-marked per `(tenant, subject)`. Compare the one table that **is** platform-global by construction: `public.pending_admin_invites`, justified at `apps/core/migrations/000026_pending_admin_invites.up.sql:40-42` because "the row is addressed to a tenant that may not exist yet, and a UUID would dangle". A notice never has that condition — the tenant it belongs to exists by definition, because a booking in it exists. So the 000026 exception does not transfer, and a notice is not a `PublicModels()` member.

**Why not column-scoped + RLS, when one existing table does exactly that.** `public.invitations` is column-scoped with a `tenant_id` column (`apps/core/migrations/000003_rbac_membership.up.sql:275`) and a retrofitted RLS policy (`apps/core/migrations/000011_rls_enforcement.up.sql:94-95`). That is a **migration-era artifact**, not the strategy: `tenant_template.invitations` (`apps/core/migrations/000025_tenant_identity.up.sql:117`) deliberately carries **no** policy, because "the schema IS the boundary" (`000025:15-16`). Having two tables that each pick one of the two strategies is the defect; adding a third table that picks a third way would triple it. One mechanism, and the mechanism the data-layer model enforces.

**And R4 makes the column-scoped route actively hazardous here.** `email_lookup` already had to be re-shaped from global-unique to a per-tenant partial unique index after live incident 23505 — two tenants inviting the same email collided (`apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21`). R4's generalizable lesson is that an email-derived column on a shared table invites collisions under exactly the pressure a multi-tenant system applies. **A notice row therefore carries no email-derived column at all** — the recipient is `(tenant, subject-ref)`, so there is nothing for `email_lookup`-style uniqueness to collide over.

**What this ADR does NOT settle.** The disagreement between the two existing invitation tables is **not** resolved here. `apps/core/internal/models/tenant_identity.go:166` records that "No code populates this table yet", so the tenant-scoped table has no runtime behaviour to compare, and choosing between them is a data-layer question about two tables this ADR does not own. **Handoff, owner `database-lead`:** converge `public.invitations` and `tenant_template.invitations` on one strategy, or record why both must persist. ADR-030 applies its own rule to notice state and takes no position on theirs.

#### The sweeping actor — not ruled before review

D8 rules the isolation of notice **state**. It did **not** rule the isolation of the **actor** that reads that state across tenants — and D4 mandates exactly such an actor, because D4's reconciliation query has no `TenantScope` from the bus: it is a **cross-tenant sweep**, and D4 makes it the correctness mechanism. `security` change 4 is right that D8 + D4 together imply a new, security-relevant capability that no section named, bounded, or assigned. Five things are now named.

1. **What enumerates the tenants.** `public.tenants` — [public.go](/apps/core/internal/models/public.go) `:57-74`. It carries `id`, `slug`, and **`schema_name`** (`:64`), so the sweep needs no string composition of its own: the row already holds the schema it owns, and `models.SchemaName` ([tenant.go](/apps/core/internal/models/tenant.go) `:244-249`) stays the single source of truth for *how* a schema name is derived. `deleted_at` (`:73`) is the soft-delete filter, so a deleted tenant is not swept. **Two locator corrections, both off by one** (`security` round 2, change 8): `schema_name` is `:64` (`:63` is `Name`), and `deleted_at` is `:73` (`:74` is the closing brace). The range is also tightened from `:57-75` to `:57-74`, since `:75` is a blank line.
2. **From which table, read under what authorisation.** The enumeration is a read of `public.tenants`, a `PublicModels()` member. It is a **platform-global** read by a component that is otherwise tenant-scoped, and it is the single operation in this design that is legitimately not tenant-scoped. It carries **no PII** — `public.tenants` holds provisioning metadata, not identity — so it does not touch `signup-fields.md:147`'s rule. **The stored `schema_name` is validated, not trusted** (`security` round 2, change 6 — accepted in full, and it is a new rule rather than a citation fix): item 4's invariant derives the schema string from this column, but `schema_name` is a **plain stored column** (`public.go:64`) and `WithSearchPath` takes a **caller-supplied** schema string ([db/doc.go](/apps/core/internal/db/doc.go) `:20-31`) — "the schema the caller named", *not* "the tenant the caller is authorised for". So the sweep would otherwise `SET LOCAL search_path` to whatever the column says, with no check that it equals `tenant_{tid}`. **Required: the sweep MUST assert `schema_name == SchemaName(tid)` and refuse the row otherwise** — not log-and-continue. This is stated as defence-in-depth and **not** as a live exploit: the column is written by the provisioner, `SchemaName` calls `ValidateTenantID` first ([tenant.go](/apps/core/internal/models/tenant.go) `:244-249`), and no tenant-writable path to it was found in this pass. But rule 5 makes an anchor read *terminal* on the strength that a boundary crossing is detectable, and a sweep whose target schema is unvalidated makes the same class of mistake one column away — with the additional property that the refusal is the cheap defence against a drifted row or one restored from a backup taken under a different naming scheme.
3. **The worker's credential is a cross-tenant read capability, and that is accepted with its stated limit.** A role that can `SET search_path` to any tenant schema **can read any tenant's notice state**. This is not incidental and it is not removable without losing the reconciler, so it is recorded as an accepted capability with one limit: **the worker's DB role is read-write on notice tables only**, and it holds **no** platform role — no B1 admin, no anchor read. Under D3 Phase B it reads only the tenant's own `users` row; it **never** reads `public.users` (D3's rule 5). **This is the precise sense in which the worker is not a second boundary: its capability is tenant-scoped state, and its one global read is a non-PII tenant enumeration.**
4. **The invariant a sweep must hold.** `WithSearchPath(ctx, schema, fn)` sets `search_path` from a **caller-supplied schema string** ([db/doc.go](/apps/core/internal/db/doc.go) `:20-31`), so its structural property is "every query in the tx resolves under **the schema the caller named**" — not "the tenant the caller is authorised for". Injection is not a concern (`ValidateTenantID` and [bun_store.go](/apps/core/internal/booking/bun_store.go) `:305` both constrain the identifier first), but **authorisation-by-named-schema is exactly the shape a sweep exercises**. Therefore: **a sweep issues exactly one `WithSearchPath` per tenant, with the schema derived from the tenant row it is about to read — never from a value carried across tenants, never from a loop variable assembled elsewhere, and never from a parameter.** A sweep that batches two tenants into one transaction is forbidden, and D3 rule 3's `SET LOCAL` semantics forbid it structurally.
5. **Owner.** **`backend-lead`** (the sweep itself) with **`database-lead`** (the materialization precondition it depends on, and the `TKT-216` drift class), consistent with D7's treatment of the `BookingEvent`-outbox window.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| `public.notices` column-scoped + RLS (copying `public.invitations`) | Copies a migration-era artifact and adds a `tenant_id` column that the data-layer model test forbids on tenant models (`models_test.go:69-71`). Two isolation mechanisms doing one job is what produced the `email_lookup` incident class. |
| Platform-global `public.notices` with `tenant_id` | The recipient is a `(tenant, subject)` pair; a global table makes every read a cross-tenant filter, and the "one row, read by everyone with a tenant predicate" shape is the one R4 says already broke under collision. |
| Tenant-scoped **plus** an RLS policy as defence in depth | `000025` shows the schema already *is* the boundary and the policy was not added. Adding one is a third mechanism for a job two already do, and an RLS policy on a per-tenant schema is a no-op that reads like a control. |
| Reuse `public.invitations` to carry notice state | Invitations are a different class (`ADR-025:69`, email-only pre-identity rows) with a token lifecycle; notice state has a delivery lifecycle and a read flag. One table, two lifecycles, and a token column on a notice row is a credential on a read-marked record. |
| Per-tenant notification *schema*, not table | Rejected: the schema is the tenant, so a per-notification schema is a third isolation axis nobody has a model for. `models/tenant.go:244-249` composes exactly one schema per tenant. |
| A notice store keyed on `(tenant, email)` | R4, twice over — the collision class and PII-in-a-key. |

### D9 — Observability and the no-silent-loss rule

**Ruling.** Every notice is countable, and a notice nobody knows was lost is a defect of the subsystem, not an operational surprise. **Six named signals** — the five below plus one added in round 5 to carry the [tier refusal](#the-tier-due-window-requirement-r9-mirrors-it), which no attempt-level counter can carry — each on `kid` + scope labels only — never a rendered body, never an address, never a template-substituted string (`docs/architecture/signup-fields.md:147`).

| Signal | Shape | Answers |
| --- | --- | --- |
| `notification_attempt_total{channel, template_id, outcome}` | counter, `kid` label | how many sends happened, and how they ended |
| `notification_failure_total{channel, reason}` | counter, closed `reason` vocabulary | *why* they ended badly — the only way a burst is triaged |
| `notification_pending_gauge{channel}` | gauge | is a worker stuck? A backlog with no counter move is invisible otherwise |
| `notification_reconcile_gap_total` | counter | **the only signal that catches a purged bus message.** D4's reconciliation query finds a due, undispatched `(booking, template)`; if this counter is ever non-zero, the timer path lost something and the work is being recovered. Non-zero is an alert, not a curiosity |
| `notification_suppressed_total{reason}` | counter | consent-withdrawn and kill-switch-off sends are visible instead of silent |
| `notification_tier_unschedulable_total` | counter, `kid` + scope labels only, **no `reason` label** | **a tier the reconciler refuses to schedule** — a reminder-tier window that cannot close before `slot_start` for some booking ([the tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it)); **for a day-anchored tier the refused thing is the `(tier, booking)` pair, not the value**, because `slot_start` is the deciding input. Added in round 5: it counts a **configuration refusal** — the remedy is always a change to `reminder_tiers` — and a refusal produces **no attempt**, so none of the five signals above could carry it without either inventing an eleventh reason code outside D5's closed ten or falsifying an attempt-level counter's stated meaning (`backend-lead` round 5, **N6**). **Its increment frequency is stated once, in that requirement, and not restated here: at most once per `(kid, tier)` per reconciliation tick** (`backend-lead` round 6, **B7**). **Outside D5's reason-code vocabulary and outside the split's domain by construction**, and it is **operator-only** — see the [visibility row](#who-may-read-a-label-the-visibility-rule) |

**The rule, stated as one sentence:** *no attempt may terminate without incrementing at least one series of at least one of these signals.* That is the mechanical form of R6, and it is testable — an attempt record whose outcome is not represented in any counter is a defect. **"At least one series" rather than "exactly one counter", and the distinction is load-bearing for the visibility split below:** a `SUPPRESSED{recipient-unresolvable}` attempt increments `notification_suppressed_total{reason=recipient-unresolvable}`, which is a series of a signal in this table that is **operator-only**. It satisfies the rule; a builder who reads the rule as "the tenant's view must account for every attempt" will build the wrong thing, and the visibility rule — not this one — is what governs what a tenant sees.

#### Who may read a label: the visibility rule

The first revision put `notification_failure_total{channel, reason}` on `kid` + scope labels — i.e. **per tenant** — with a closed three-code `reason` vocabulary, and never said who reads it. **Two rounds of review have now landed on this section** — round 2 closed the direct oracle, round 3 closed the differencing route and made the split total — and the reading that matters for a builder is the **label sets**, not this history: they are stated as closed enumerations in the table below and every slug lands in exactly one of them. `security` change 8 is right that this is an **enumeration oracle**, and it is the sharpest remaining finding in D9: a tenant admin or tenant-scoped dashboard that can read a `reason` breakdown learns, **for a named subject**, whether their address is *absent*, *un-encrypted*, or *failing to decrypt*. That is an oracle over the shape of a person's identity row, built out of a control this ADR introduced for the opposite purpose. It is worse than a generic error rate because the codes are few, closed, and each maps to exactly one identity-row property.

**The rule, and it is two-sided so it is not over-applied:**

| Signal | Visibility | Why |
| --- | --- | --- |
| `notification_failure_total{channel, reason}` | **Partitioned, and the partition is TOTAL over D5's ten slugs — every slug lands in exactly one column of [the split table below](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs), and a test asserts totality so no future slug can land in neither.** Tenant-visible `reason` is **`{transient}` only**. Operator-visible `reason` is all ten. | An operator already holds anchor access and its residual ([ADR-025](/docs/adr/ADR-025-tenant-isolated-identity.md) `:75`); a tenant admin does not, and the fine-grained codes are a per-subject identity oracle. Note what the tenant-visible set **lost this round and why**: `{transient, suppressed}` is withdrawn because `reason=suppressed` is *all four* `SUPPRESSED` classes, which makes `failure_total` a second route to the total the closure argument depends on ([why](#why-the-tenant-visible-suppression-space-is-one-dimensional)) |
| `notification_attempt_total{channel, template_id, outcome}` | **Tenant-visible `outcome` is `{DELIVERED, FAILED}` — the suppression outcome is DROPPED from the tenant view, not renamed.** Operator-visible `outcome` is all four (`DELIVERED`, `FAILED`, `SUPPRESSED`). | `template_id` is a closed server-owned vocabulary and `outcome` is a delivery state — neither reveals anything about an identity row **except through subtraction**, which is [closed below](#why-the-tenant-visible-suppression-space-is-one-dimensional). Dropping rather than renaming is the change this round: `OTHER-SUPPRESSED` was a rename, and a rename preserves the quantity the attack needs |
| `notification_pending_gauge{channel}` | **Tenant-visible, and this is explicitly FINE** | Said so the rule is not over-applied: a backlog depth carries no per-subject information, it is the health signal a tenant needs |
| `notification_reconcile_gap_total` | **Operator-only** | Its value is a **property of the tenant's data completeness**, which is a platform-health fact, not a tenant-facing one; a tenant-visible non-zero would read as "the platform lost your notices" without saying which |
| `notification_suppressed_total{reason}` | **Partitioned**, over the four `SUPPRESSED` slugs in [D5's table](#every-reason-code-classified-exactly-once). `{consent-withdrawn, kill-switch-off}` are tenant-visible — they are about the tenant's own configuration, and keeping them is what lets D10's "suppression is visible, never silent" survive the closure. `{recipient-absent, recipient-unresolvable}` are **operator-only** | Consent state is the tenant's own record and it owns it; the identity-row shape is not the tenant's to see. **The pairing is the closure:** the two tenant-visible suppression values are visible *nowhere else*, and the total they belong to is visible *nowhere at all* — see [the argument](#why-the-tenant-visible-suppression-space-is-one-dimensional) |
| `notification_tier_unschedulable_total` | **Operator-only, and it adds NO tenant-readable series** | Its value is a fact about **the tenant's own reminder-tier configuration**, which is the same class as `reconcile_gap`'s "property of the tenant's data completeness" and not an identity-row fact — a tier is selected from a policy row, never derived from a person. It is listed here rather than left unruled because the visibility rule is two-sided: **a signal with no visibility ruling is an unclassified counter**, which is the defect this table was created to end. Because it contributes **no** tenant-readable vector, the [span test](#why-the-tenant-visible-suppression-space-is-one-dimensional) is unchanged by its existence — it is an input the test never reads |

#### The visibility split is a total partition of D5's ten slugs

**The first version of this split stated a rule and an enumeration that disagreed about exactly one code** (`security`'s round-3 change 3), and the disagreement was total: `decrypt-failed` is `RETRYABLE → FAILED_TERMINAL`, so "terminal-class reasons are operator-only" excluded it, and it is neither `transient` nor `suppressed`, so the enumeration excluded it too. **A control whose enforcement depends on which of two sentences in the same cell the implementer reads is not a control.** The split is therefore a **total partition**, stated once, over D5's canonical vocabulary:

| Visibility | Slugs | Rationale for the placement |
| --- | --- | --- |
| **Tenant-visible** | `transient`, `consent-withdrawn`, `kill-switch-off` | Each is a fact about the tenant's own traffic or its own configuration. `consent-withdrawn` is D10's own record and the tenant is its controller; `kill-switch-off` is the tenant's own platform posture |
| **Operator-only** | `cross-tenant`, `template-unknown`, `ciphertext-null`, `backpressure-exhausted`, **`decrypt-failed`**, `recipient-absent`, `recipient-unresolvable` | Each is a fact about **the shape of a person's identity row**, and that is the one thing the underlying rule forbids. The terminal four are deterministic state; `recipient-*` are identity-row existence; and **`decrypt-failed` is placed here by the reviewer's own reasoning, which this ADR adopts and does not soften: a per-subject count of a ciphertext that exists and did not unseal answers "did it decrypt?", which the rule below forbids outright, and it is a *different* identity-row property from `transient` (a ciphertext that failed, versus a transport that refused)** |

**And the partition is required to be total by a test, not asserted to be.** A test enumerates D5's ten slugs from its classification table and asserts each appears in exactly one row above, failing with the offending slug named; adding a slug to D5 without placing it here **fails the build**. That is the same construction standard as [D3's guards](#rule-2-as-a-construction-requirement-not-a-comment) applied to a table, and it is the fix for the defect class rather than for the instance — the round-2 fold fixed the instances and left the rule, and the round-3 instance was the rule showing.

#### Why the tenant-visible suppression space is one-dimensional

**`security`'s round-3 change 2 is accepted in full, and the reviewer's refutation of this ADR's own arithmetic is the reason this subsection is now a shape rather than a claim.** The first version folded the tenant-visible `outcome` set to `{DELIVERED, FAILED, OTHER-SUPPRESSED}` and then asserted that no combination of tenant-readable labels isolates an operator-only class. **The assertion was false and the ADR's own numbers refuted it:**

```
attempt_total{outcome=OTHER-SUPPRESSED}      = c1 + c2 + c3 + c4     (OTHER-SUPPRESSED is DEFINED as the sum)
  − suppressed_total{reason=consent-withdrawn} = c1                   (tenant-visible)
  − suppressed_total{reason=kill-switch-off}   = c2                   (tenant-visible)
= c3 + c4                                          = recipient-absent + recipient-unresolvable
```

`OTHER-SUPPRESSED` is the sum of *all* suppression classes, which is why the fold chose it — and preserving that arithmetic is exactly what keeps the subtraction well-formed. This ticket's own rejected-alternatives cell says the coarse bucket was preferred because it "preserves the arithmetic"; preserving the arithmetic **is** the leak. `failure_total{reason=suppressed}` is a **third** route to the same quantity (`backend-lead`'s N1), so the shape had two independent holes and closing one left the other open.

**Ruled, in the metric shape, and the shape is chosen so the closure is an invariance rather than a promise.** Three changes, together:

1. **`attempt_total`'s tenant-visible `outcome` is `{DELIVERED, FAILED}`.** The suppression outcome is **dropped**, not renamed. A rename preserves the quantity; a drop removes the quantity's only over-total route.
2. **`failure_total`'s tenant-visible `reason` is `{transient}`.** No `suppressed` value at all, which closes the second route.
3. **`suppressed_total`'s tenant-visible slugs stay `{consent-withdrawn, kill-switch-off}`.** This is the part worth defending, because it is the counter-intuitive half: keeping them is safe **only because** the total they belong to is now readable nowhere, and it is what preserves D10's own guarantee rather than trading it away.

Write `D = c1 + c2 + c3 + c4` for total suppressions and `T = c1 + c2` for the tenant-visible suppression pair. The tenant-readable values are exactly `d` (`DELIVERED`), `f` (`FAILED`, over **`transient` + the four `TERMINAL` slugs + `decrypt-failed` — six slugs**, being the complement of the four `SUPPRESSED` slugs in D5's ten), `transient`, `c1`, `c2`, and `pending_gauge`. **The closure argument: hold the five suppression-relevant values (`d`, `f`, `transient`, `c1`, `c2`) fixed and vary `c3` and `c4` arbitrarily — every tenant-readable value is unchanged, so no function of the tenant-readable values can equal `c3`, `c4`, or `c3 + c4`.** `pending_gauge` is listed for completeness and is **excluded from the argument**: it carries no `reason` label and contributes to no combination, so it is neither held nor varied — counting it as a sixth held value is the wrong count, and so is dropping it from the enumeration without saying why. `D` is not readable either, because no tenant-readable series equals it: `attempt_total` has no suppression outcome, `failure_total` has no `suppressed` reason, and `suppressed_total` is split rather than aggregated. So the subtraction a tenant can form out of the suppression pair is `c1` or `c2` or their sum, and nothing more. **This is the reviewer's own test** ("the second makes the subtraction `S − S = 0` and is the only form that survives a test") — **and there is no `S` in this shape.** The reviewer's framing described the *other* option, where `S` is a tenant-readable total equal to `D`; here no such series exists, so the subtraction is not `S − S = 0`, it is **undefined**. The distinction is kept rather than smoothed over because "the subtraction is zero" is the weaker claim and the one this argument would silently regress to on a future edit.

**Why this form rather than the reviewer's other option.** Security offered two: drop the suppression bucket from the tenant-visible `outcome` set, **or** expose `suppressed_total` to tenants as one undifferentiated bucket with no `reason` label. **This is the first, carried to both counters** — because the second would also close the oracle, and it would do so by deleting `{consent-withdrawn, kill-switch-off}` from the tenant's view. That would contradict D9's own stated reason for splitting them ("Consent state is the tenant's own record and it owns it") and D10's "suppression is visible, never silent", both of which the first form keeps. **The first form is therefore chosen because it is the one that needs no new sentence explaining a capability the tenant loses.**

**Cost, stated rather than absorbed.** A tenant admin can no longer compute "attempts minus delivered minus failed", because the suppression outcome is not in its `attempt_total` view — the tenant-visible series is a **partial** view by design, and the reconciliation between it and the operator view is the operator's. Under Phase A this is the sharpest version of the cost: the tenant sees no suppression count at all from `attempt_total`, because the steady-state class (`recipient-unresolvable`) is operator-only by this section's own rule. **A tenant whose notices all suppress cannot see that they all suppress.** That is a real operational loss and it is the honest price of an oracle-free shape; the alternative — letting the tenant see the total — hands back the subtraction. Recorded here rather than netted out.

**The underlying rule, so a future signal does not have to be re-litigated:** *a metric label may expose a fact about **the tenant's own configuration or queue health**; it may never expose a fact about **the shape of a person's identity row**.* A label that answers "is this address present?" or "did it decrypt?" fails regardless of who reads it — **and so does a set of labels whose linear combination answers it**, which is the form the differencing attack takes and the reason this subsection exists. **Applied as a test rather than as a sentence:** the same guard suite that polices D3's shapes carries a D9 case that takes the tenant-visible label sets above as input and asserts the invariance — that `c3`, `c4`, `c3+c4`, and `D` are absent from the integer span of the tenant-readable vectors — failing with the offending combination printed. A sentence forbidding subtraction is unenforceable, because the exporter will emit both series to the same dashboard and `TARGETS.md`-style dashboard conventions do not carry "and do not combine these"; **a span test is checkable, and a span test is what this subsection now specifies.**

**The posture inherited, and the one rejected.** Alert names follow the saga's existing outward-channel vocabulary (`event-sink-failed`, `event-sink-unavailable`; `saga.go:1191,1195`) with notice-scoped names. `journey/service.go:768`'s stderr write is **not** observability: it is unstructured, uncounted, uncorrelated to a notice identity, and absent from every dashboard. D5 already rules it out as a posture; D9 records why it cannot be the observability story either.

**On retention of the observability surface.** Counters are the durable record; the dispatch row is the per-notice record (D1). Neither carries PII, so neither participates in R4's collision class. What *is* recorded as a cost: `notification_reconcile_gap_total` is the load-bearing signal of the whole design (D4), and it is a **query-side** observation — if the reconciliation job is the thing that breaks, the counter that reports the break is downstream of the break. That asymmetry is why the job's own liveness is also on the pending gauge rather than trusted to its own query.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Structured logs only, no counters | Log volume is not a control. "Can an operator see that 40 notices were suppressed last hour" needs a counter, not grep. |
| Alert on every failure attempt | Every transient blip becomes an alert, and alert fatigue is how the one real cross-tenant abort gets missed. Counters carry volume; alerts carry the classes that are terminal (D5) and a non-zero reconcile gap. |
| No `reconcile_gap` counter because "the timer works" | The timer is the one component whose failure the system is designed to absorb (D4), which is exactly why its failure must be visible. A counter that only fires when things work is not an observability signal. |
| Reuse the saga's `EventPending` as the signal | In-memory, per-process, dies with the crash it would report on (D5). |
| Metrics labelled by template id and tenant | `template_id` is safe (a closed server-owned vocabulary). Tenant via `kid` is safe (a scope label). Anything finer is an enumeration surface, and the repo's rule is `kid` + scope only. |

### D10 — Consent and basis: consent gates the promotional class only

**Ruling.** Two classes, and the distinction is not a convenience — it is the repo's own already-ratified position:

| Class | Examples | Basis | Consent gate |
| --- | --- | --- | --- |
| **Transactional / operational** | booking confirmation, reminder, expiry, cancellation, refund notice | **contract, by necessity** — the notice is about an operation the subject initiated | **none**, and a notice in this class that is suppressed for lack of consent is a *bug*, not a policy |
| **Promotional / non-transactional** | anything the tenant sends that is not about a specific operation the subject took | **consent, per recipient** | **required**, per tenant and per purpose, recorded and queryable |

**The authority for the first row is tracked, and it is the repo's own words.** `docs/architecture/tenancy-data.md:89`: "Opt-in storage applies to L1 artifacts (recordings, transcripts, AI prompts, confidential docs) with owner-set scope and retention under L2 envelope once consented; **L2 operational PII (bookings, directories) is stored by necessity under tenant keys, NOT by opt-in.**" A booking notice is an L2 operational artifact about a booking the subject already created, so it is stored and sent by necessity, on contract — and it is **not** consent-gated. Two further tracked sources say the same thing in the same register: `docs/architecture/rating-and-reviews.md:273` classifies an opinion record as "stored by necessity and not by opt-in", and `docs/architecture/content-moderation.md:983` states that "basis attaches to the processing, not the readability" and that contract basis is "Already settled and **must not be reopened** as a consent question" for accounts and bookings. **What these three are, so no reader mistakes them** (`security` round 2, change 8 — accepted): they are **internal architecture documents, not compliance authority.** All three are tracked, all three resolve, all three say what is claimed; they establish the repository's *own already-ratified internal* position and its consistency with the L2 operational-PII classification, and **none of them is a regulatory analysis.** `security` confirmed the re-grounding is adequate on that basis and recorded its assessment as unchanged. So: **this section establishes internal consistency and consent-readiness, not compliance.** The gap that leaves is the one already disclosed below — an uncitable external compliance claim — and closing it is R5's job, not this section's.

#### R5's evidence-status caution, answered by construction

`TKT-229` R5 records that `docs/research/compliance-readiness.md` is cited for launch-blocking email-notification consent rules but is **untracked**. Verified in this pass, and it is a real disclosure, not a formality:

```
$ git ls-files --error-unmatch docs/research/compliance-readiness.md
error: pathspec 'docs/research/compliance-readiness.md' did not match any file(s) known to git
$ git ls-files docs/research/
docs/research/session-durations.md
```

So: **no ruling in this ADR rests on that document.** D10's binding rule comes from `tenancy-data.md:89`, `rating-and-reviews.md:273`, and `content-moderation.md:983` — all tracked — and the untracked document's "launch-blocking" framing is recorded as **unverified input**, not as authority. `ADR-001:206` already discloses the same three-file untracked set including this one, so this is a known debt, not a new discovery. **Owed:** track it, or re-cite its consent content from a tracked home. **Owner: PM**, the same debt `ADR-001:206` names.

The right response to an uncitable compliance claim is not to drop the concern and not to lean on it. It is to make the design **consent-ready** while the classification question is open: the consent record for the promotional class is a first-class artifact of the tenant schema (D8), and every template **declares its purpose**, because a template with no declared purpose cannot be classified into either row of the table above.

#### The gate itself

- **Every template declares a purpose**; a template with no declared purpose is **refused at registration** — the same refuse-unknown discipline as D6, applied to the classification instead of the id. A template whose purpose is not one of the closed vocabulary is refused at send time (`TKT-151:23`'s discipline, D5's terminal class).
- **Promotional sends require a per-`(tenant, subject)` consent record**, stored in the tenant schema, tenant-scoped so a tenant can never see or set another tenant's consent state (D8). The tenant admin is the controller for promotional sends to their own tenant's subjects.
- **Transactional sends carry no consent requirement** — and the practical consequence is recorded, because it is the thing a reviewer will otherwise assume is missing: a booking notice cannot be suppressed by a "do not email me" preference without breaking a payment and refund path. If product wants transactional notices suppressible, that is a **product** decision with a cost (a suppressed cancellation notice is a support incident), and it needs its own ruling. **Not decided here.**
- **Suppression is visible, never silent** (D9): `notification_suppressed_total{reason}` exists precisely so a promotional suppression is a countable fact rather than a mystery.

Rejected:

| Alternative | Why rejected |
| --- | --- |
| Gate ALL notifications on consent | Contradicts a tracked, already-ratified posture (`tenancy-data.md:89`; `content-moderation.md:983` calls it settled and "must not be reopened"), and it would make a refund notice suppressible — a support and liability outcome, not a privacy improvement. |
| Gate none of them, "email is not personal data processing" | A tenant's promotional mail to a named subject is processing about a person, and the tracked sources treat contract basis as a real basis rather than as an exemption. The refusal to gate transactional notices rests on their classification, not on a claim that consent is irrelevant. |
| Lean on `compliance-readiness.md` as launch-blocking authority | It is untracked (`git ls-files --error-unmatch` fails; `git ls-files docs/research/` returns only `session-durations.md`). `ADR-001:206` records the same disclosure. Citing it as authority would put a load-bearing claim on non-committed state. |
| Consent as a boolean on the user row | One boolean cannot express per-purpose, per-tenant state, and it would need a `tenant_id`-bearing consent table — which is exactly the column D8 and R4 rule out for a shared table. |
| Let the tenant set consent for its own subjects by default-on | A default-on consent record is not consent. `content-moderation.md:576` rejects the per-tenant-flag version of exactly this ("a per-tenant flag makes 'your recording is private' a setting, and the claim unverifiable per tenant") and the reasoning transfers unchanged. |

### D11 — Explicit deferrals, their owners, and the meta-fact that nothing runs

#### The meta-fact, stated first

**No consumer of `BookingEvent` exists anywhere in this repository, no Temporal worker is deployed, and [serve.go](/apps/core/cmd/core/serve.go) is 12 lines.** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" apps/core` returns exactly four hits — `apps/core/internal/booking/timer_test.go:113,117` and the doc comment at `apps/core/internal/booking/workflow.go:76-78`. Every ruling in this ADR is therefore a **contract for code that does not exist**, and none of them may be read as describing a running pipeline. Two consequences the build tickets inherit:

- **The dispatch record, the `notify.` stream, and the reconciliation query must be landed and *running* together.** A partial landing has no correctness property: without the reconciliation query the level-triggered design (D4) degrades to edge-triggered, which is the fragility this ADR exists to avoid.
- **Timer- and e2e-dependent evidence stays backend-gated until then**, on `TKT-155d:74`'s own disposition ("may require explicit backend-gated skip with follow-up, per TKT-108 precedent"). This ADR does not unblock that; it removes the *architectural* blocker that `TKT-155d:74` was waiting on.

#### R1 — ADR-022 is `draft`, so the realtime plane is not an available dependency

**Ruling: arrival is polled, not pushed.** If and when the in-app channel is built (Q2), new notices reach the client by **polling the notice store over the existing authenticated API** — not over Socket.IO, not over `EventSource`.

Two reasons, and the second one is the useful finding:

1. Socket.IO on the Rust signal runtime exists (`docs/architecture/webrtc-sfu.md:134-137`) but **ADR-022 is `draft`** (`docs/adr/README.md:42`), so it is not an accepted dependency. Ruling for socket delivery would mean ruling against a draft ADR, and this ADR will not do that. `docs/architecture/chat-messaging.md:181` already records the repo's own position on the same question: "No push. A chat client would poll."
2. **`TKT-155d:61`'s "live-region for new arrivals" is an a11y affordance, not a transport.** A live region is satisfied by any re-render that moves a new notice into the DOM — which a poll does. So `TKT-155d`'s a11y AC does **not** create a dependency on a realtime plane, and `frontend-dev` does not need to wait for ADR-022 to satisfy it. Recorded because the natural reading of "live-region" implies push, and that reading would stall a ticket on an ADR that has nothing to do with a11y.

**Owner if this ever changes:** ADR-022's author, then `architect` to amend D11. **Trigger:** ADR-022 reaching `accepted`.

#### R9 — `reminder_tiers` has zero readers, and the verified state is stronger than "reserved"

`TKT-229` R9 describes the key as "already reserved with zero readers". Re-verified, and the state is **worse than reserved**: it is a **writable, allowlisted key with no consumer**. It is in the `org_booking_policies` writable set (`apps/core/internal/bookingconfig/allowlist.go:38`), it is named in the S3 surface comment (`apps/core/internal/bookingconfig/config.go:63`), and `rg -n 'reminder_tiers' --glob '*.go' apps/core` returns **only those two lines plus two test fixtures** — nothing reads the value. So a tenant admin can today write a `reminder_tiers` value that is accepted (200), persisted, and then **silently ignored by every reminder path**.

**Owner assignment (values remain out of scope, per `TKT-144:34` and `TKT-151:27`):**

| | |
| --- | --- |
| **DRI (owns the vocabulary and the values)** | `product` — the tiers a vertical needs is a product judgement, and ADR-007 §8.4's tier table (`ADR-007:721-737`) is a proposal, not a decision |
| **Acceptor** | `architect` (structure and its relation to D1's identity and D4's level-triggering) |
| **Implementer** | `backend-lead` |
| **Evidence required before the vocabulary is pinned** | at least one vertical's actual reminder needs, and the reconciliation query's read of the key (D4) — not a guess |
| **Requirement the vocabulary MUST satisfy — `product`'s, `architect`'s to accept, `backend-lead`'s to enforce** | **Every tier's due window closes strictly before `slot_start`, or the tier is not schedulable.** For an offset tier the window is `[slot_start − Δ, slot_start − Δ + lead)`, so the property holds iff `lead < Δ`; for a day-anchored tier the opening edge is `min(<its wall-clock fire time on the booking's local date>, slot_start − 1s)` and the closing edge is that plus `lead`. **One disposition, stated once: a tier that fails the test is refused — counted on `notification_tier_unschedulable_total` (operator-only, `kid`-labelled, **not** a D5 reason code, because a refusal produces no attempt; **at most once per `(kid, tier)` per reconciliation tick**, stated once in [the tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it)) and alerted — never dropped, and never clamped into a firing, since a window opened at `slot_start − 1s` closes at or after `slot_start` for every `lead ≥ 1s`.** Full statement and the booking that proves it: [D4's tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it). **This is the mirror `backend-lead` round-3 B2′ asked for and it is deliberately a constraint on the vocabulary rather than a ruling about it** — the values stay `product`'s, and ADR-007 §8.4 stays a proposal; what changes is that a proposal is now checked against a property instead of trusted to satisfy one. **And the check runs wherever the deciding input lives — at load for an offset tier, per booking for a day-anchored one** (`backend-lead` round 6, **B7**; this cell previously read "evaluated once when the reconciler loads `reminder_tiers`", which is true only of the offset class) — **which is what makes it implementable with no §1 migration change either way**: `reminder_tiers` is an existing allowlisted `JSONB` key with no reader today ([`bookingconfig/allowlist.go:38`](/apps/core/internal/bookingconfig/allowlist.go)), so carrying an instant in its value is a value-shape decision owned by `product`, not a chain item |
| **Rule** | the key's meaning is derived from what the reminder *is*, never the reverse; a value shape is accepted only once D4's reconciliation query can consume it, because a shape nothing consumes is exactly today's defect |

#### R10 — `public.pending_admin_invites` has no consumed-state columns

`apps/core/migrations/000026_pending_admin_invites.up.sql:49-50`: "NO `accepted_at` / `accepted_by`: the row is DESTROYED at accept, so there is no consumed-state column to keep in sync." A notification about such an invite therefore has **no durable anchor row** to de-duplicate against, and none to reconcile against.

**Ruling.** A notice about a platform-global, pre-identity invite is **out of ADR-030's scope**, and it is the one case that **cannot** use D4's level-triggering: there is no row to re-derive it from, because the row is destroyed on accept. It is therefore a one-shot at issuance and must carry its **own** durable dispatch row — which is D1's attempt record doing the job the anchor row cannot.

**Owner:** the invite lane that owns `pending_admin_invites` (not this ADR's), with `architect` consulted on the dispatch-row shape because D1's identity tuple is what it must use. **Trigger for revisiting:** if Q2 promotes in-app and a notice must survive the invite's destruction, the notice store's anchor has to change — a larger question than this ADR answers.

#### Remaining deferrals, with owners

| # | Deferred | Owner | Trigger / note |
| --- | --- | --- | --- |
| R2 | The six audit-matrix gaps (`HELD → CANCELLED`, system `PENDING → CANCELLED`; `audit_seam.go:66-77`) | `backend-lead` + `architect` (matrix/ADR lane) | **Not deferred by this ADR — designed around.** D1 keys notifications off `BookingEvent`, so the gap cannot cause a missed notice. Closing the *audit* gap is separate work this ADR does not own |
| R3 | The `public.invitations` vs `tenant_template.invitations` convergence | `database-lead` | D8 applies its own rule to notice state and takes no position on theirs |
| R4 | An index on `bookings` to make D4's reconciliation query cheap | `database-lead` | Already recorded as an open residual in `ADR-028` D8; this ADR makes it load-bearing for notifications |
| R5 | Tracking `docs/research/compliance-readiness.md` (or re-citing its consent content) | `PM` | Same debt `ADR-001:206` names; D10 does not depend on it |
| R7 | The **value** for the `notify.` stream's `MaxAge` (constrained, not free: `longest retry horizon < MaxAge ≤ D6's 30-day purge bound`) | `devops-lead` | The **inequality** is this ADR's and is not tunable — the upper half is D1's dedup invariant ([D7](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted)); the number inside the band is configuration |
| R8 | `apps/signal` declares `async-nats = { version = "0.50.0", features = ["jetstream"] }` (`apps/signal/Cargo.toml:36`) and never imports it | `devops-lead` + `security` | Recorded so no one assumes a Rust-side consumer exists. If a later slice wires the Rust runtime to the bus it becomes a second publisher with no contract to conform to — it must conform to D7's root, not invent one |
| — | An outbox row for `BookingEvent` in the booking transaction | `backend-lead` | D7 names the bounded window; closing it is ADR-009's pattern applied to the saga |
| — | The `EmailSender` widening + the test that enumerates every decrypt site and fails on a third | `backend-lead` | Named in Consequences; it is the mechanical check on D3's "one boundary" claim |
| — | `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` landing | `backend-lead` | **A precondition, not a nice-to-have**: until it exists and defaults off, the notification path is not permitted to decrypt (Consequences, Negative) |
| — | MVP channel-set membership (Q2) | `product` | One-line amendment to D2's table; no D-ruling changes either way |
| — | Whether transactional notices are suppressible by preference | `product` | D10 declines to decide; a suppressed cancellation notice is a support incident, not a privacy win |
| — | `TKT-144` / `TKT-151` / `TKT-155d` re-cut or close | `backend-lead` / `frontend-dev` | **Not this ticket's** (`TKT-229` Out of scope). Recorded as handoffs below |
| R11 | **A sealed address on `tenant_{tid}.users`** — D3's Phase B. No MVP notice to an enrolled recipient resolves until it lands | `database-lead`, under `TKT-125` Phase 0 — **for the column only** | **The single most load-bearing precondition in this ADR.** Without it the notification channel ships dark (D3 Phase A). The schema gate is [saga.go](/apps/core/internal/booking/saga.go) `:527-528`'s own "Phase-0 PII column names are TBD and owned by the TKT-125 Phase-0 builder". **Scope, corrected in round 2:** under the [key ruling](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver) this is a **column plus a model field** and nothing else — the column is sealed under the platform-global L3 `pii-email` key that already exists, so a `database-lead` ticket is sufficient to make Phase B function. **It does not include, and must not be re-scoped to include, the key** |
| **R11b** | **Tenant-scoped confidentiality for stored email** — a per-tenant email DEK, so a Phase-B ciphertext is unreadable outside its tenant | **`security`** (not `database-lead`) — **deferred, not deferred-by-omission** | **Added in round 2, and it is `security`'s finding: R11 assigned the column to `database-lead` and assigned the key to nobody.** Phase B deliberately does **not** deliver this: under L3 `pii-email` the Phase-B ciphertext has the *same* confidentiality profile as the `public.users` ciphertext it was chosen over, and the ADR no longer claims otherwise. Delivering it needs three artifacts that exist nowhere in the tree — a new L2 **purpose** (L2's are "fixed and few (identity, storage, audit, booking)", [crypto-layers.md](/docs/architecture/crypto-layers.md) `:44`); a **DEK-based encrypt/decrypt helper** ([kek.go](/apps/core/internal/openbao/kek.go) wraps and unwraps a DEK but never encrypts data with one, and the tenant-TRK `Encrypt` at [transit.go](/apps/core/internal/openbao/transit.go) `:314` is **forbidden as a data path** by [crypto-layers.md](/docs/architecture/crypto-layers.md) `:46-47`); and a **new enrollment write path** (the only producer of a sealed address today is [enrollment_bun.go](/apps/core/internal/authz/enrollment_bun.go) `:217`, writing `public.users`). Plus a `TKT-125` prerequisite and a place in `docs/architecture/key-hierarchy-lifecycle.md`. **Trigger for revisiting:** any requirement that a stored address be unreadable outside its tenant — e.g. a `B1`-operator-readable-PII commitment, or a regulator asking. **Not a Phase-B blocker** |
| R12 | **Transport selection** — no mail transport exists anywhere in this repo | `backend-lead` | **Precondition**, not a deferral (D5, `backend-lead` B4): `DELIVERED` has no producer until this lands, so the first-deploy state is `SUPPRESSED`/`FAILED_TERMINAL` only. A vendor is an adoption decision with a license check ([license-policy.md](/docs/architecture/license-policy.md)), so it cannot be pre-empted here |
| R13 | **Tenant-schema materialization for pre-existing tenants** | `database-lead` (`TKT-216`) | **Precondition of D4's "late, never absent"**, not a nice-to-have: enumerate `public.tenants` and run `EnsureTenantSchema` per tenant before the worker or the reconciler starts. Unreferenced before this round |
| R14 | **Per-tenant notice rate limiting and queue bounds** | `backend-lead`, in ADR-028's vocabulary | Added in review — absent entirely from the first revision. See [rate limiting and backpressure](#rate-limiting-and-backpressure-what-the-first-revision-omitted) |
| R15 | `Replicas: 3` in prod for the `notify.` stream, plus its `MaxBytes` alert | `devops-lead` | D7's parameter table; a value the deploy profile carries, not a code default |

#### Rate limiting and backpressure: what the first revision omitted

`backend-lead`'s standing question caught this and it was a genuine omission: a per-tenant notice volume is **tenant-controlled input**, and the repository already has a rate-limit architecture with a port and a documented key grammar. Putting notice fan-out outside that vocabulary would have created a second, ungoverned limiter.

**Rules, stated in ADR-028's vocabulary rather than a new one:**

| # | Rule | Detail |
| --- | --- | --- |
| 1 | **Dispatch is charged to the `Counter` port, per tenant** | `CounterKey` carries semantics only, never key material ([ADR-028](/docs/adr/ADR-028-rate-limit-counter-dimensions.md) D1, `CounterKey` at `:66`); the `kid` is the tenant tier. One `Incr` call, one Valkey round trip, the port's closed op set unchanged — **no widening of the `Counter` port is requested by this ADR**, and if a notice dimension turns out to need one that is a `TKT-206b`-class amendment, not a notice decision. **That prohibition is what makes rule 2's pinned `Subject` load-bearing rather than cosmetic, and it is correct and stays**: the per-tenant bucket is expressible through the un-widened port, so no amendment is warranted — but only because the caller-facing field is given a named value. Leaving it zero-valued would have made the prohibition unsatisfiable rather than merely unnecessary |
| 2 | **The bound is a rate, and it is stated** | ≤ **20 notice dispatches per tenant per minute**, charged as **one** `Incr` with all three `CounterKey` fields named — `CounterKey{Tenant: kid, Subject: "notice-dispatch", Target: ""}` on `Window{Name: "", TTL: time.Minute}` ([ADR-028](/docs/adr/ADR-028-rate-limit-counter-dimensions.md) `:66`, `:77-82`). **All three fields are named because all three are load-bearing, and the third one is a hard error if it is not** (`backend-lead` round 5, **B5′** — accepted in full; the previous version of this cell named two and left `Subject` zero-valued): `cache/counter.go:56-58` and `availability/counter.go:186-188` both reject an empty `Subject` before touching the wire, `availability/counter_test.go:111-112` pins that as an error, and the port's own contract ([`availability/counter.go:49-51`](/apps/core/internal/availability/counter.go)) turns **any** error into **deny** — so the un-widened literal denied **100 % of notice dispatch**, and `Target`'s half of the first version was correct only by accident. Same failure mode and same port as `ADR-028:636`'s own B1. **The `Subject` value is a pinned per-tenant constant, and `Subject` is what carries the per-tenant reading:** the notice dispatch path has no human caller — the caller *is* the tenant — so the constant names the tenant-as-caller, and because `Tenant` is the tenant id on both this charge and availability's, the bucket is `IdentityHash(kid, "notice-dispatch")`, a **different bucket from availability's `IdentityHash(kid, userID)`** (`counter.go:59`) and therefore not a shared ceiling with the existing caller tier. **Per-tenant and not per-`(tenant, subject)`**, because rule 3 below is a fairness property about tenants and a per-subject charge would silently change its meaning. **The value is pinned here rather than left to the builder**, it is segment-safe under the charset ADR-028 already applies to `Window.Name` (`counter.go:105`, `^[a-z0-9-]{1,32}$`) so it survives even a future tightening of `Subject` validation, and it is **not** `Target` smuggled into `Subject` — which ADR-028 D1 forbids and which this shape respects, since `Target: ""` is kept on its own field where it means the caller tier. **One residual, stated:** a collision with an availability bucket would need an identity provider to issue the literal string `notice-dispatch` as a `sub` (`authz/context.go`'s "stable opaque subject"), and the consequence would be one subject's availability traffic sharing one bucket **within a single tenant** — never cross-tenant, because `Tenant` is the tenant id in both charges. The window **name and TTL are part of the bound**, not decoration — `Window.Name` is part of the key, `""` *is* the sustained caller window and `Target: ""` *is* the caller tier, so both halves must be written down or the limit is not expressible through the un-widened `Incr`. Above the bound the attempt is **queued, not dropped** — the queue depth is D9's `notification_pending_gauge{channel}`, so backpressure is visible rather than silent |
| 3 | **A tenant cannot starve another** | The limit is per-tenant, so a tenant's own write volume can never consume another's dispatch capacity. There is **no global cap** that one tenant can exhaust |
| 4 | **Retry consumes rate, and the retry horizon is below the horizon D7's retention must exceed** | ≤3 attempts ([the classification table](#every-reason-code-classified-exactly-once)), exponential backoff. **The retention requirement is therefore expressible as an inequality, not a value:** `longest retry horizon < MaxAge ≤ D6's 30-day purge bound`. The first revision stated only the **lower** half (`MaxAge` > 30 days), which is the wrong direction — [D7's parameter table](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted) carries the correction and the reasoning. **The number stays `devops-lead`'s (R7)**; the inequality is this ADR's |
| 5 | **Queue depth is bounded, and overflow is a counted state** | An in-memory backlog of **10,000 pending attempts per tenant**; at the ceiling, the attempt is `FAILED_TERMINAL` with reason `backpressure-exhausted` — **never dropped silently**. An unbounded queue is the alternative D5 already rejected. **This section holds itself to the opposite standard twice** — rule 4 above and D5's "bounded retry without a bound is not a decision" — so an asserted depth with no number in it is the defect this rule exists to prevent, not a formatting gap. 10,000 is this ADR's ruling on the grounds that it must sit clear of a minute of dispatch at rule 2's ceiling (20 × 60 = 1,200) and far below anything that threatens worker memory; **the number may be tuned, its existence may not**. **The arithmetic is stated rather than characterised** (`backend-lead`'s N3, accepted: the first version said "an order of magnitude", and 10,000 / 1,200 ≈ **8.3×**): **at the ceiling rate the backlog reaches its ceiling in about 83 minutes**, so the bound is a *buffer measured in hours, not seconds*, and a tenant on that path gets ~83 minutes of queueing before `backpressure-exhausted` starts alerting — which is why rule 4's retry leg is what makes a long queue survivable rather than the depth being large in the abstract |
| 6 | **What the limiter does *not* cover, stated** | It does not rate-limit **reconciliation**. The reconciler is a platform operator action, not tenant-triggered traffic; if its sweep is throttled, `notification_reconcile_gap_total` is the signal that the sweep is behind, and that is the correct place for the evidence |

#### Recorded relationship to the three `draft` tickets — handoffs, not edits

| Ticket | Owner | Status | Relationship to ADR-030 |
| --- | --- | --- | --- |
| `TKT-144-booking-notification-channel.md` | `backend-lead` | `draft`, not modified by this slice | **Survives in substance; RE-CUT REQUIRED.** `backend-lead`'s own per-ticket determination (recorded in its [review block](#review-verdicts), and it is the owner's determination rather than this ADR's) is that **none of it is superseded** and its five in-scope bullets are adopted unchanged: transport pin (`:28`), template allowlist (`:29`), per-tenant sender identity (`:30`), fail-closed semantics (`:31`), and its fail-open rejection at `:48`, which is adopted as D5's governing asymmetry. **What dies is its build surface**, because `:28` scopes the ticket to "the one sanctioned sender implementation behind the TKT-099 interface" and **both** the interface (D3 rule 2) and the implementation (D5/R12 — no transport exists) are invalidated by this ADR. The re-cut must also add the two fields the ticket currently lacks — `- **Priority:**` and `- **Agents (lifecycle):**` — which `AGENTS.md` requires and whose absence would put `TKT-144` in the doc-integrity gate's REGRESSION class the moment it entered the gated window. **Not edited here:** `TKT-229`'s AC6 forbids it and re-cutting is a separate slice under `backend-lead`'s ownership. |
| `TKT-151-notification-transport-build.md` | `backend-lead` | `draft`, not modified by this slice | **Survives in substance; RE-CUT REQUIRED, and currently UNBUILDABLE from ADR-030 alone.** Its goal (`:13`) and four scope bullets (`:21-25`) are the right build and none is wrong — but **every one of its four ACs is an implementation AC against a sender that does not exist (D5/R12) and a port shape this ADR has now fixed (D3 rule 2)**, so none can be discharged as written. One AC is worse than unsatisfiable: `:44`'s "Exactly one send path; grep shows no second SMTP site for booking mail" is **already trivially true today** (no SMTP site exists anywhere — `rg '"net/smtp"'` returns no matches) **and stays trivially true after the build, because adopting a transport creates the first SMTP site.** The mechanical check with real content is this ADR's: **exactly one *decrypt* site**, enumerated, failing on a third (D3 rule 2 (a)). **Not edited here**, same reason as `TKT-144`. |
| `TKT-155d-notifications-e2e.md` | `frontend-dev` | `draft`, not modified by this slice | **No re-cut required by this ADR** (`backend-lead` concurs). **Named, and its server half is now specified rather than unowned.** Its channel-bound rendering (`:26`) and per-tenant sender display (`:51`) are satisfied by D2's per-channel contract; its read/unread states (`:26`) and live-region (`:61`) depend on the in-app channel, which D2 defers — so its ACs stay unimplementable until Q2 is answered, and **nothing about its a11y AC requires a realtime plane** (R1). **Handoff: `frontend-dev` + `product`** — the ACs stay as written; they become buildable when Q2 is ruled. |

## Consequences

**Positive**

- The P1 contradiction is closed with a supersession that names the stale line, and the supersession is narrow: booking-saga lifecycle timers are untouched, so no landed code is invalidated ([D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)).
- The channel mechanism is channel-agnostic, so the Q2 product answer changes scope and nothing else.
- The design keys off `BookingEvent`, so it cannot miss a paid cancellation (D1), and it is **level-triggered**, so a lost timer or a purged message degrades to *late*, never to *absent* (D4).
- The PII boundary stays exactly one boundary with its own kill switch, and the blast radius of each rollback is separable (D3).
- Every non-delivered notice is countable and alertable, and the landed silent-sender posture is ruled out rather than inherited (D5).
- The P4 collision is resolved **without** widening the decrypt surface: one boundary, one function, an opaque handle instead of an address, and a switch an incident responder can pull on the notification path alone (D3).
- **The unresolved recipient is named rather than papered over** (P5, D3 Phase A/B): a build lane is told on day one that nothing mails to an enrolled subject until a sealed tenant-scoped address exists, so the counter that says so is the evidence — instead of the anchor read that would have made the one-boundary claim true by quietly creating a second holder of anchor access.
- **Phase B buys routing, not confidentiality, and the document now says so where the claim used to live** ([key ruling](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver)). A `database-lead` ticket adds the column and it works; what it does **not** deliver is a ciphertext unreadable outside its tenant, because the repo has exactly one email-sealing key and it is platform-global with no tenant AAD. That is **not worse than the anchor read it was chosen over** — it has the same confidentiality profile — and the unlinkability property Phase B actually rests on is the *absence of a join*, which no key affects. The cost of the honest version is that a reader expecting key separation must now look at R11b, which is where that work and its `security` owner live.
- **The non-retention property is now guarded, not merely designed** (D3 rule 2): a decrypt-site enumeration guard, a delivery-path shape guard covering the widened port and its named `notify.Recipient` type, a no-plaintext-storage guard, a **no-anchor-read guard** that makes the Phase-A prohibition mechanical rather than documentary, and a blindness/mutation check on each — the standard [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:109,135-143` already sets for a PII-adjacent invariant.
- Reminder correctness does not depend on the bus being reliable. A lost timer or a purged message becomes *late*, not *absent* (D4), which is why the P1 ruling is cheap and reversible.

**Negative / accepted cost**

- Two durable records and a **rewritten** `EmailSender` interface land before any mail is sent. The widening is a breaking change to both implementors ([email.go](/apps/core/internal/journey/email.go) `:68,83`) and to the one call site ([service.go](/apps/core/internal/journey/service.go) `:767`), and it is **not a signature widening — it is a semantic one**: `Send(ctx, to, subject, body string) error` ceases to be legal, because D3 rule 2 forbids an exported signature carrying a plaintext address as a `string`. `NoopEmailSender.Send`, which **prints the address to stdout** ([email.go](/apps/core/internal/journey/email.go) `:71-75`), cannot survive it unchanged, and the seam moves to `internal/notify` (D7) while `TKT-099:51`'s co-location is reversed. Owned by the build ticket, named here so it is not discovered late.
- Level-triggered reconciliation adds a periodic query over due reminders, against the missing `bookings` index already recorded in `ADR-028` D8's residual ("no provider-leading index"; `apps/core/internal/models/tenant.go:89-108` declares no index on `Booking` (`:59-75` is the `SessionID` nullability comment block, not the struct)). Accepted: the query is bounded by the tenant's own CONFIRMED bookings, and it is the price of not depending on the bus for correctness.
- D8's isolation rule means any notice state is a `TenantModels()` member, which excludes the `public.*` + RLS route some readers will expect from the two existing invitation tables. Justified per-channel in [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) and recorded as a disagreement the ADR does not settle repo-wide.
- Deferring in-app leaves `TKT-155d`'s display ACs unimplementable until Q2 is answered. That is the deferral's honest cost and it is recorded rather than absorbed.
- **The notification path must ship its own kill switch before it ships.** Until `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` exists and defaults off in prod, D3's boundary is a code convention rather than an operable control, and the honest reading is that the notification worker is **not yet permitted to decrypt**. Recorded as a precondition on the build ticket, not a nice-to-have.
- **A guard suite lands with the code, not after it.** D3's non-retention property rests on **four** build-failing guards plus their mutation checks, so the subsystem ships with a maintenance obligation the first revision did not name: the guards must keep passing as the delivery path changes, and each guard's own blindness must stay proven. "Guarded, not type-enforced" is the honest description.
- **The MVP channel ships dark, twice over, and both causes are recorded.** Phase A (`recipient-unresolvable`) and the kill switch's default-off-in-prod are independent, and each is the reason a prod deployment sends no notice to an enrolled subject. A deployment that flips the switch and still sends nothing has found R11, not a bug.
- **`notify-relay` is a separate deployment unit with its own credential**, so notice delivery has its own lifecycle, scaling story, ACLs, and dashboards rather than sharing `serve`'s. That is a real operational surface this ADR creates.
- **A second email capability now exists alongside the invitation one.** Today there is exactly one `Send` call site and no second SMTP client; D3 requires a second decrypt site. **Both are behind the same L3 `pii-email` key, and that is now stated as the ceiling on what the one-boundary claim buys** — one decrypt boundary is a claim about *plaintext handling*, not about key separation, and this ADR does not claim the latter ([the key ruling](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver)). "One decrypt boundary" is a claim a reviewer must be able to check by grep, and after the build it is a claim about two code paths — so the build ticket owes a test that enumerates them and fails if a third appears.
- **Failure semantics change the shape of every downstream question.** A durable `FAILED_TERMINAL` row is a new artifact an operator must be able to replay from and a support surface `TKT-155d`'s display contract does not yet model. Accepted: it is the price of D5, and it is the first thing the build ticket's admin surface should cover.
- **A `notify.` root means a new subject namespace, so every bus-scoped grant, ACL, and dashboard that currently assumes `audit.>` is the whole bus must be revisited.** This is `devops-lead` work the ADR creates and names rather than hides — the root is the point (D7's rejected-alternatives table is the reasoning for why sharing the root was not cheaper).
- **D8's rule forecloses `public.*` + RLS for notice state**, which is the shape a reader arriving from `public.invitations` will expect. That friction is the ruling working as intended — one isolation mechanism, test-enforced — and the two-invitation-table convergence it implies is handed to `database-lead` rather than absorbed here.

## Appendix A — alternatives rejected, indexed by ruling

Every ruling carries its own rejected-alternatives table inline at the point of the decision, because a rejected alternative separated from its ruling is a rejected alternative nobody re-reads. This appendix is the index and the cross-cutting set.

| Ruling | Alternatives rejected, summarised | Where the full table is |
| --- | --- | --- |
| **D1** domain model | state-less bus consumer · audit-keyed · inbox-from-day-one · email-keyed | [D1](#d1--what-a-notification-is) |
| **D2** channel set | the union of all six · email-only as final · unstated · generic `channel` string + JSON blob | [D2](#d2--the-channel-set) |
| **D2 / Q2** MVP membership | invent the answer · leave the table undecided · ask the user inside the ticket | [D2](#d2--the-channel-set) |
| **D3** PII boundary (Q1) | no second boundary at all · decrypt in the saga / widen `BookingEvent` · broad decrypt into the notice record · inherit the SMTP switch · decrypt once and pass the address up | [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) |
| **D3** recipient identity | global `sub` · email-derived anchor · notice carries a token · `sub` with no tenant | [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) |
| **D4** timer home | Temporal for everything · JetStream read literally · defer until a worker exists · saga child workflow · in-process ticker · "store the instant and read it" (that **is** level-triggering) | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) |
| **D5** failure semantics | ADR-007 fail-open · saga posture unchanged · stderr-only · `SilentEmailSender` as prod default · fail closed at the domain · retry everything · queue indefinitely | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) |
| **D5** terminal classes | retry mis-delivery · fail-open template fallback | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) |
| **D6** templates | inline ternary · client-side rendering · per-tenant authorable templates · one generic slot-mapped template · default-template fallback | [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary) |
| **D7** transport | `audit.` on `AUDIT` · `audit.<tenant>.` · no bus, direct send · Temporal transport · at-most-once · reuse `AUDIT` with tuned retention | [D7](#d7--transport-a-notify-root-and-its-own-stream-never-audit) |
| **D8** tenant isolation | `public.*` + RLS · platform-global + `tenant_id` · tenant-scoped plus RLS · reuse `public.invitations` · per-notification schema · `(tenant, email)` key | [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) |
| **D8** the two invitation tables | rule `public.invitations` must migrate · rule RLS is the general strategy · leave it silent | [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls) |
| **D9** observability | logs only · alert on every attempt · no reconcile-gap counter · `EventPending` as the signal · fine-grained metric labels | [D9](#d9--observability-and-the-no-silent-loss-rule) |
| **D10** consent/basis | consent-gate everything · consent-gate nothing · lean on the untracked compliance document · boolean on the user row · per-tenant default-on | [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only) |

### Cross-cutting alternatives — the ones that would have avoided writing this ADR

| Alternative | Why rejected |
| --- | --- |
| Amend ADR-007 §3.5 in place and leave the timer contradiction to TKT-188 | ADR-007's body is byte-frozen and cited by line from five places; editing it breaks every one of those citations. The append-only amendment method is the repo's recorded precedent (`docs/adr/README.md:53,55` — the ADR-028→ADR-023 note at `:53` and the ADR-007 note at `:55`). |
| Ship email first and design the notification subsystem after something breaks | No live consumer and no live sender path exist, so nothing is "broken" — but the P4 decrypt question would then be decided by whichever component happened to be written first, which is the inversion `TKT-229`'s third decision-log row exists to prevent. |
| Key notifications off the audit pipeline to reuse ADR-009 + ADR-024 | Ruled out on evidence: two of six emission sites emit no audit record (`audit_seam.go:66-77`). |
| Treat the P4 question as an implementation detail of TKT-151 | It is a security-posture decision with tenant-isolation and unlinkability consequences — the class ADR-024/ADR-025 exist to govern. Deferring it makes the code the de-facto decision. |
| One ADR per channel, so each can be accepted independently | Rejected after weighing it: it re-creates the P3 ambiguity (a reader of one channel ADR cannot see the identity, isolation, or boundary rules the others depend on), and it multiplies the supersession surface across byte-frozen ADRs. The channel mechanism here is stated per-channel precisely so a channel ADR can be cut later without re-opening D1, D3, D5, D6, D7, D8, or D9. |
| Make this a `docs/architecture/` document instead of an ADR | An architecture doc "authorize[s] nothing by existing" (`docs/adr/README.md:15`) and carries no acceptance gate. P1 is a contradiction between two `accepted` ADRs; only an ADR can amend one, by reference. |

## Supersedes and Amends

Append-only and by reference. **Neither `docs/adr/ADR-007-booking-scheduling-engine.md` nor `docs/adr/ADR-002-temporal-workflows.md` is edited**; both are byte-frozen and cited by line across the corpus (`TKT-188b:93`, `TKT-142`, `TKT-143`, `docs/architecture/crypto-layers.md:345`, `docs/architecture/rating-and-reviews.md:79,111`). A reader of a stale line discovers the supersession through three paths: this section, the note appended to `docs/adr/README.md`, and the index row's status.

### Supersedes — `ADR-007:405-407`

| Stale line | Stale because | Replaced by |
| --- | --- | --- |
| `ADR-007:405` — "Reminders are scheduled as separate workflow runs triggered by Temporal timers." | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) rules the reminder timer home to NATS JetStream | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)'s class test + JetStream delayed delivery |
| `ADR-007:407` — "**Workflow ID:** `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`" | Superseded, **and** internally inconsistent with its own appendix: `ADR-007:812` requires "the opaque `tid`, never the tenant slug", so `{tenant_id}` in a workflow-ID key is already the slug ADR-007's A6 forbids | D1's reminder arm — `reminder:{booking_id}:{template_id}` inside `(TenantScope, TriggerRef, Channel, TemplateID)` — resolved inside the tenant scope; no workflow ID, no slug, no PII in any key |
| `ADR-007:412-435` — the whole §3.5 sketch | Its body construction ([D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary)) is an inline ternary (`:428`) and its failure path is `log.Error` → `return nil` (`:430-435`), i.e. fail-open | [D5](#d5--failure-semantics-fail-closed-at-the-notice-fail-open-at-the-domain) + [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary) |

The Go sketch in `ADR-007:412-435` stays in the file as the historical record of what was believed on 2026-09-xx; it authorizes nothing after this ADR reaches `reviewed`.

### Amends — `ADR-002:22`

| Line | Disposition | Why |
| --- | --- | --- |
| `ADR-002:22` "Lightweight delayed actions (**reminder pings**, slot-hold expiry, retry backoff) use NATS JetStream — Temporal is not used for these" | **UPHELD for reminder pings.** This ADR adopts it rather than superseding it | [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers) finds this the correct rule on the merits; the cheaper fact that ADR-002 got it right does not enter the argument |
| the same line's **`slot-hold expiry`** example | **ANNOTATED as stale — by landed code, not by this ADR.** `TKT-188b:93` built Timer-A and Timer-B on Temporal's in-process test environment, conditioned on "the Temporal-vs-NATS timer-home ruling is outstanding … §3's design (Temporal) governs **until an architect rules**" | Timer-A/Timer-B fire **transitions with money** (`HELD → EXPIRED` refunds via the payment port; `cancel.go:285-298` shares that idempotency key), so [D4](#d4--timer-home-nats-jetstream-for-reminders-temporal-stays-for-saga-step-timers)'s class test puts them in Temporal. This ADR **declines to overturn landed, tested code** for a rule with no security or correctness gain, and records the residual disagreement instead |
| the same line's `retry backoff` example | **READ, not superseded** — read as backoff *inside* a saga step, where Temporal's SDK retry is native. Backoff outside a saga is unclassified and remains open | avoids superseding more of an accepted line than the evidence requires |

### Does not touch

`ADR-007 §4` and its 2026-10-04 amendment (single-winner slot booking, `ADR-007:831`); ADR-007's §8.4 tiered-reminder **values** (`ADR-007:721-737`, out of scope per `TKT-144:34` and `TKT-151:27`); ADR-009's outbox **tables** (this ADR reuses the *pattern*, per `TKT-229`'s own constraint); `docs/architecture/*`, which "authorize nothing by existing" (`docs/adr/README.md:15`).

## Reviewers summoned by these tags

`docs/adr/README.md:10` routes `security`/`crypto` to `security`, structural decisions to `architect`, and a domain's own decisions to that domain's lead. This ADR's tags are `architecture`, `security`, `backend`, which summons:

- **`security`** — required. Owns the interrogation of [D3](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1) (Q1), [D8](#d8--tenant-isolation-schema-scoped-not-column-scoped-not-rls), [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only), and the log/trace hygiene in [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary). Verdict recorded as `security: ACCEPT (YYYY-MM-DD)`.
- **`backend-lead`** — required. Owns buildability against the live surface: the six emission sites, the widened `EmailSender`, the two-invitation-table disagreement, [D7](#d7--transport-a-notify-root-and-its-own-stream-never-audit)'s stream, and the fact that **no consumer is deployed anywhere**. Verdict recorded as `backend-lead: ACCEPT (YYYY-MM-DD)`.
- **`architect`** (this author) — structural review performed by the author per explicit user ruling recorded in `ADR-028:3`, so the author is **not** the sole reviewer of this ADR.

No agent sets `accepted` (`docs/adr/README.md:13`); the user does, out of band.

### Verdict of record — both summoned reviewers returned plain, unconditional ACCEPT

`reviewed` is earned, not asserted. It is promoted here, by the author, on the two blocks below and
on nothing else (`docs/adr/README.md:12-13`: step 4 of the review loop is *"On ACCEPT, promote the ADR
to `reviewed` and record the reviewer verdicts with their date in the ADR"*; `accepted` remains the
user's decision alone, and **no reviewer and no author may set it**).

| Reviewer | Summoned by | Verdict | Date | Round | Recorded at | Conditional? |
| --- | --- | --- | --- | --- | --- | --- |
| `security` | the `security` tag (`docs/adr/README.md:10`) — D3 (Q1), D8, D10, D6 log hygiene | **`ACCEPT`** — "plain and unconditional, on the security surface I own … I found **no blocking finding**" | 2026-10-06 | **5** (rounds 1–4 each returned `CHANGES-REQUESTED`; all five round-3 items closed on substance) | [round-5 `ACCEPT` block](#security--round-5--2026-10-06--accept) at `:3893`, verdict line `:3899` | **No** — zero blocking findings; eight non-blocking observations recorded |
| `backend-lead` | the `backend` tag — buildability against the live surface | **`ACCEPT`** — "plain and unconditional, on the whole document and not conditional on a further fold … **Zero blocking findings**" | 2026-10-06 | **7** (rounds 1–6 each returned `CHANGES-REQUESTED`, B1–B9, F1–F4, B2′, B3, B5′, B6′, B7 all dispositioned) | [round-7 `ACCEPT` block](#backend-lead--round-7--2026-10-06--accept) at `:4541`, verdict line `:4547` | **No** — zero blocking findings; four non-blocking observations (N12–N15) recorded |

Neither reviewer is the author: `- **Author:** architect` (`:6`), and both blocks say so in their own
words (`security` `:3895-3897`; `backend-lead` `:4543-4544`). **Ten reviewer blocks** are appended in
total and **all ten are byte-untouched** by this promotion — verified by hashing the whole
`## Review verdicts` region (`## Review verdicts` `:1552` → EOF) against the pre-edit blob: identical.
The author edited the status line and this summary only, and recorded the earlier acceptance of
`security` in this file's `## Response to review` sections rather than in any reviewer block.
**Line numbers in this table are as of this promotion**; the heading anchors do not drift, the bare
numbers do, which is N11's lesson applied to this row rather than restated.

**Two present-tense status paragraphs below are superseded at their lines, without editing them.**
`:1496` (round-4 fold) and `:1551` (round-5 fold) each end with *"**`ACCEPT` from `backend-lead` has
not been returned, so the status line stays `draft` and AC9 and AC10 stay unchecked** … Promoting on a
conditional would be the one way to make this document's own central claim false, so it is not done
here."* **Both were true when written** — they are the record of what was known on 2026-10-06, before
round 7 returned, and they are the reason this promotion is not a promotion on a conditional. They are
left standing for the same reason a decision-log row is: rewriting them would destroy the only record
that the author held the line at the time. The condition they name has since been met **without
condition**, by [`:4547`](#backend-lead--round-7--2026-10-06--accept).

## Evidence and references

Every load-bearing claim in this ADR resolves to a `path:line` or an accepted-ADR line. The load-bearing set:

**Notification source of truth and its emissions**

| Claim | Citation |
| --- | --- |
| `BookingEvent` carries no PII by design | `apps/core/internal/booking/saga.go:524-529` |
| `TenantScope` must be applied by consumers | `apps/core/internal/booking/saga.go:537-539` |
| `EventID` is the consumer's dedup key; delivery is at-least-once | `apps/core/internal/booking/saga.go:531-535` |
| The sink is a port; notification fan-out is TKT-144/TKT-151 and owned by neither | `apps/core/internal/booking/saga.go:553-560` |
| Sink errors are alerted and swallowed, and nil is survivable | `apps/core/internal/booking/saga.go:1189-1199` (`event-sink-unavailable` `:1191`, `event-sink-failed` `:1195`) |
| `cancelFromHeld` is `HELD → CANCELLED`, refunds, and emits with no audit row | `apps/core/internal/booking/cancel.go:285-298` |
| The two unmapped audit edges are named in the code itself | `apps/core/internal/booking/audit_seam.go:66-77` |
| `confirm` explicitly defers the reminders to TKT-144/TKT-151 | `apps/core/internal/booking/service.go:643-646` |
| No consumer is deployed anywhere | `apps/core/internal/booking/timer_test.go:113,117`; `apps/core/internal/booking/workflow.go:76-78` (doc comment) |

**PII boundary and recipient identity**

| Claim | Citation |
| --- | --- |
| Decrypt at the SMTP boundary only; never cached or logged — quoted **verbatim** at [D3](#what-the-invariant-actually-protects-read-rather-than-assumed) | `apps/core/internal/journey/service.go:129-130` (`:128` is a **blank line**; the word *decrypt* is on `:129`. Two corrections, both recorded because both were *reviewed and confirmed*: the first revision cited `:129-130` and paraphrased it inside quotation marks, which `backend-lead` N2 / `security` change 9 caught; and the fold then "corrected" it to `:128-130` with the word on `:128`, which `backend-lead`'s round-3 N2 caught — **the one citation two reviewers had called verbatim-confirmed was off by one**, and the fold inherited it) |
| The one landed `Send` call site and its fail-closed decrypt dance | `apps/core/internal/journey/service.go:767` (body `:746-750`, stderr-only failure `:768`) |
| `SilentEmailSender.Send` returns nil unconditionally | `apps/core/internal/journey/email.go:83` |
| The prod profile selects the silent sender | `apps/core/internal/journey/email.go:92` |
| `EmailSender`'s four-positional-string shape | `apps/core/internal/journey/email.go:53-54`; its two implementors at `:68,83` |
| The SMTP decrypt kill switch and its documented blast radius | `docs/architecture/prod-hardening-full-stack.md:361-362` |
| The fail-closed reasoning over skip and over `inv.Email` fallback | `docs/architecture/prod-hardening-full-stack.md:271-273` |
| `kid` + scope labels only; never plaintext PII in logs/metrics/traces | `docs/architecture/signup-fields.md:147` — **plus two tracked restatements**, so the rule never rests on the untracked one: `docs/architecture/crypto-layers.md:86-87`, `docs/architecture/tenancy-data.md:103-104` |
| `sub` is stable and never reassigned or recycled | `docs/adr/ADR-017-auth-constructions.md:49,69` |
| Email-link reset is rejected as account-takeover-by-email | `docs/adr/ADR-017-auth-constructions.md:64` |
| Invitations are a separately settled tenant-bound class | `docs/adr/ADR-025-tenant-isolated-identity.md:69` |
| **No tenant-scoped table carries a sealed address for an enrolled identity** (P5, D3 Phase A/B) | `apps/core/internal/models/tenant_identity.go:113-121`; rendered DDL `apps/core/migrations/000025_tenant_identity.up.sql:77-83` |
| **"No stored anchor↔tenant join exists by design"** — the absence of the link IS the unlinkability property | `apps/core/migrations/000025_tenant_identity.up.sql:41-44`; restated `apps/core/internal/models/tenant_identity.go:43-51` |
| A tenant-local `sub` is fresh per enrollment; the legacy global `sub` is "the shape forbidden here" | `apps/core/internal/models/tenant_identity.go:77-86` |
| `public.opaque_records` is **demoted** — operator/B1 verifiers only; C-side reads `tenant_{id}.ident` | `apps/core/internal/models/opaque_record.go:57` |
| `public.users.EncryptedEmail` — the only anchor address, and it is platform-global | `apps/core/internal/models/membership.go:97`; RLS on `app.current_tenant` at `apps/core/internal/db/rls.go:91` |
| The anchor is pinned to 5 columns by a **build-failing** guard, with its **own mutation check** beside it | `apps/core/internal/models/anchor_test.go:37-43,109-126`; `:135-143` |
| **A tenant-scoped sealed address is already accepted schema** — `tenant_template.invitations.encrypted_email` | `apps/core/migrations/000025_tenant_identity.up.sql:121`; `apps/core/internal/models/tenant_identity.go:173` |
| …and is **unpopulated** — precedent for the *column shape*, not for sealing behaviour, and not for a key | `apps/core/internal/models/tenant_identity.go:166` ("No code populates this table yet — model + table only"); no `INSERT` into any tenant `invitations` table exists — the only invitation-address writer is `apps/core/internal/authz/bun_repo.go:290`, and it writes `public.invitations` |
| **The only email-sealing key is a single platform-global L3 Transit key** — mount `pii`, name `pii-email`, path `pii/keys/pii-email` | `apps/core/internal/openbao/email_encrypt.go:14-15,21-23`; the port's doc comment `apps/core/internal/authz/pii.go:81-83`; `apps/core/cmd/admin/b1.go:187-188`; and a migration's own classification `apps/core/migrations/000026_pending_admin_invites.up.sql:45-47` ("ciphertext = the **L3 `pii-email` payload**") |
| **It sends no `context`, so there is no tenant AAD binding** — contrast the paths that bind one | `apps/core/internal/openbao/email_encrypt.go:59-75` (`EncryptEmail`, `{"plaintext": …}` only) vs `apps/core/internal/openbao/transit.go:200-208` (`WrapDEK(…, context)`) and `apps/core/internal/openbao/kek.go:99,136` (both pass `kid.String()`) |
| **A per-tenant DEK would need three artifacts that do not exist** | L2 purposes are "fixed and few (identity, storage, audit, booking)" — `docs/architecture/crypto-layers.md:44`; KEKs "wrap DEKs and never wrap data directly" — `docs/architecture/crypto-layers.md:46-47`, which is what rules out `apps/core/internal/openbao/transit.go:314` `Encrypt(slug, …)` as a data path (no production caller; only `apps/core/internal/openbao/openbao_test.go:330,337`); the DEK API surface is only wrap/unwrap/metadata — `apps/core/internal/openbao/kek.go:89,126,171`; the per-tenant kid grammar exists but is unused — `apps/core/internal/openbao/kid.go:45,207` (`DeriveDEKWrappingKey` has no production caller) |
| **L2 and L3 are mutually exclusive by definition** — "the tenant's own L3 key" is not a thing | `docs/architecture/crypto-layers.md:26-27` |
| The recipient must cross the port as a **named type**, not a `string` (guard (b)'s satisfiability) | `apps/core/internal/journey/email.go:53-54` (four `string`s in one parameter list); the guard standard being matched is `apps/core/internal/models/anchor_test.go:37-43,109-126` |
| **Rule 5's anchor-read prohibition is now mechanical** (guard (d)) | `apps/core/internal/models/models_test.go:69-71` is the idiom; the rule it guards is `docs/tickets/TKT-144-booking-notification-channel.md:48` |
| `subject-ref` is excluded from logs by the corpus's own correlator rules | `docs/adr/ADR-026-recording-key-hierarchy.md:109` (`{kref}` is random "precisely so the kid carries **no per-person correlator**"); `docs/adr/ADR-025-tenant-isolated-identity.md:89` (`signer_kid` is "routing-only, never an identity correlator") |
| `consumers` has no address, no `sub`, and no link to `users` | `apps/core/internal/models/tenant.go:162-170` |
| `bookings.created_by` is a **tenant-local** `sub`, never a global-sub join | `apps/core/internal/models/tenant.go:89-108`; `apps/core/internal/booking/authz.go:45-47` |
| Anchor reads are "exact-match reads, no listing or enumeration surface"; the operator-trust residual | `docs/adr/ADR-025-tenant-isolated-identity.md:75` (§6, heading at `:73`) |
| Guard standard — `forbid(unsafe_code)` as a compile error | `apps/signal/src/lib.rs:18` |
| Guard standard — a build-failing `reflect` structural test on tenant models | `apps/core/internal/models/models_test.go:69-71` |
| The only decrypt seam today is a **string-returning** injectable func — the shape D3 rule 2 forbids | `apps/core/internal/journey/service.go:126`; the helper `:135-154`; the per-call Transit client `:139-145` |
| The shipped `NoopEmailSender.Send` **prints the address to stdout** | `apps/core/internal/journey/email.go:71-75` |
| `CSPRNG_EMAIL_NOOP_FORCE=1` — an overridable redaction switch, and why no `_FORCE` is permitted here | `apps/core/internal/journey/email.go:12-14,92` |
| "SMS channel" is named as this seam's own explicit follow-up | `apps/core/internal/journey/email.go:24` |
| No plaintext/AAD PII in envelope headers | `docs/adr/ADR-001-e2ee-key-hierarchy.md:134,168` (the cited lines are the *next* line after "unwrap failures are generic (no oracle)") |
| Session metadata is outside E2EE — the server sees it | `docs/adr/ADR-001-e2ee-key-hierarchy.md:18,20,24` (the heading is `:18`, the item `:20`, the "the server sees it" clause `:24`; the first revision cited `:20` alone) |

**Timer home**

| Claim | Citation |
| --- | --- |
| Lightweight delayed actions (reminder pings, …) use JetStream | `docs/adr/ADR-002-temporal-workflows.md:22` |
| Temporal is reserved for saga-with-compensation | `docs/adr/ADR-002-temporal-workflows.md:18` |
| Histories must never contain plaintext PII or session content | `docs/adr/ADR-002-temporal-workflows.md:26` |
| Only opaque envelopes in workflow arguments/results | `docs/adr/ADR-002-temporal-workflows.md:30` |
| Reminders as Temporal timer workflow runs — the superseded line | `docs/adr/ADR-007-booking-scheduling-engine.md:405` |
| The superseded workflow-ID key, and its slug/`tid` inconsistency | `docs/adr/ADR-007-booking-scheduling-engine.md:407` vs `:812` |
| Human-readable keys embedding emails/user-ids are rejected | `docs/adr/ADR-007-booking-scheduling-engine.md:813` |
| ADR-007 records the timer-home conflict as unruled | `docs/adr/ADR-007-booking-scheduling-engine.md:825` |
| Build lanes are blocked on the ruling | `docs/tickets/TKT-188-booking-crud-saga.md:40`; `docs/tickets/TKT-155d-notifications-e2e.md:74` |
| TKT-188b's landed Temporal timers, conditioned on the ruling | `docs/tickets/TKT-188b-creation-saga-timers.md:93` |

**Transport, tenant isolation, consent**

| Claim | Citation |
| --- | --- |
| `AUDIT` stream config: 7d `MaxAge`, 5GB, `DiscardOld`, 2m dedup, `audit.>` | `apps/core/internal/audit/relay/stream.go:11,15,23-38` |
| `audit.` and `audit.platform.` are the only subject roots | `apps/core/internal/audit/relay/nats.go:95,102` |
| NATS carries events and signals, not domain data | `docs/architecture/architecture.md:130` |
| Tenant isolation is by schema, not a `tenant_id` column | `apps/core/internal/models/doc.go:5-9` |
| `SchemaName` composes `tenant_{tid}` | `apps/core/internal/models/tenant.go:244-249` |
| Tenant-scoped tables must not carry `tenant_id` (enforced by test) | `apps/core/internal/models/models_test.go:69-71` |
| `public.invitations` is column-scoped, retrofitted with RLS | `apps/core/migrations/000003_rbac_membership.up.sql:275`; `apps/core/migrations/000011_rls_enforcement.up.sql:94-95` |
| `tenant_template.invitations` is schema-scoped with **no** policy by design | `apps/core/migrations/000025_tenant_identity.up.sql:15-16,117` |
| Nothing populates the tenant invitations table yet | `apps/core/internal/models/tenant_identity.go:166` |
| `email_lookup` collided once and was re-shaped | `apps/core/migrations/000013_invitation_email_lookup_per_tenant.up.sql:1-21` |
| `pending_admin_invites` is destroyed at accept — no consumed-state columns | `apps/core/migrations/000026_pending_admin_invites.up.sql:49-50` |
| L2 operational PII is stored by necessity, **not by opt-in** | `docs/architecture/tenancy-data.md:89` |
| Precedent: an opinion record is "stored by necessity and not by opt-in" | `docs/architecture/rating-and-reviews.md:273` |
| Basis attaches to the processing, not the readability | `docs/architecture/content-moderation.md:983` |
| The channel restraint this ADR follows | `docs/architecture/chat-messaging.md:181`; `docs/architecture/mfa.md:50-51` (a **second-factor** statement — see the SMS row's correction) |
| ADR-022 is `draft`, so the realtime plane is not a dependency | `docs/adr/README.md:42`; `docs/architecture/webrtc-sfu.md:134-137` |

**Governance**

| Claim | Citation |
| --- | --- |
| `accepted` is user-only; no agent may set it | `docs/adr/README.md:13` |
| Architecture docs authorize nothing by existing | `docs/adr/README.md:15` |
| The review loop and who reviews which tag | `docs/adr/README.md:10` |
| The append-only amendment precedent for ADR-007 and ADR-023 | `docs/adr/README.md:53,55` |
| Hand-written dev SQL is forbidden; Go-first + `migrate diff` | `docs/architecture/migration-policy.md:9,24` |
| TKT-155d disclaims the server half it presupposes | `docs/tickets/TKT-155d-notifications-e2e.md:26,33,51,61` |
| TKT-144's fail-closed ruling and its reasoning | `docs/tickets/TKT-144-booking-notification-channel.md:29,31,48` |
| TKT-151's send-time allowlist refusal | `docs/tickets/TKT-151-notification-transport-build.md:23` |
| ADR-030 is the next free ADR number | `docs/adr/README.md:21-49` (`001`–`029` taken) |
| The append-only review-verdict convention both reviewers honoured | `docs/adr/README.md:12-13` |

**Identity, delivery-path mechanism, and the missing runtime**

| Claim | Citation |
| --- | --- |
| `EventID` converges per (booking, terminal state), **not** per trigger — it is a replay key | `apps/core/internal/booking/service.go:618-623`; `apps/core/internal/booking/saga.go:74-76`; both call sites of each event id (`saga.go:489,1131,1302`; `cancel.go:204,286`) |
| `Reason` is the discriminator the producer already publishes | `apps/core/internal/booking/saga.go:88-90` |
| …**except for the two consumer cancellations, where `Reason` is documented *not* to discriminate** — the origin state is | `apps/core/internal/booking/settlement.go:60-61` ("The money effect depends on the **ORIGIN state, not on this code**" — `:58-60` opened at `const (` and would have been in range while starting one line early, which is the weaker failure `backend-lead`'s N2 names); the alias that collapses the two is `apps/core/internal/booking/settlement.go:82` (`ReasonCancelByConsumer = ReasonConsumerCancel`, `:62`); the two sites are `apps/core/internal/booking/cancel.go:203-217` (no refund) and `:285-298` (full refund + `RefundID`) |
| One-winner-per-booking is enforced on the **write**, by a conditional `UPDATE … WHERE id = ? AND status = ?` — **not** by the earlier read | `apps/core/internal/booking/bun_store.go:199-206`; its own comment at `:188-189`. (`apps/core/internal/booking/saga.go:1176-1182` is `expirySkip`, a read-back idempotency check on the expiry path only — this ADR cited it for the property in round 1 and round 2, which was imprecise) |
| Six emission **sites** emit **seven** events — `confirmAction` and `rejectAction` share one body | `apps/core/internal/booking/service.go:848-861`; the two action literals at `:703-708` and `:709-715` |
| **Three of the four reminder tiers are pre-booking offsets; the fourth (`morning_of`) is a calendar-day anchor, so `slot_start >= now()` is a complete scope term only *conditional on* a requirement it does not itself enforce** (`backend-lead` round-3 **B2′**, blocking). **Corrected in round 5** — this row previously read "**Every reminder tier is a pre-booking lead**, which is what makes `slot_start >= now()` a complete scope term", i.e. the very claim B2′ refuted, sitting in the table beside a citation that contains the counter-example. Three rounds did not catch it because the *proof step* at `:419` was fixed and this row, one page away, was not — the identical shape to N5 | `docs/adr/ADR-007-booking-scheduling-engine.md:721-737` (tiers `24h`, `1h`, `15min`, `morning_of`); offsets at `:727`; the day-anchor rationale at `:709`; `DefaultReminderTiers` `:729-735`; the requirement that closes the gap is [D4's tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it) |
| The notification path's rate limit needs its **window name and TTL** written down to be expressible | `docs/adr/ADR-028-rate-limit-counter-dimensions.md:66` (`CounterKey`), `:77-82` (`Window` — `Name` is part of the key and `""` *is* the sustained caller window), `:90-91` (`Incr`) |
| Only one of a converging pair transitions today — a **store** property, not a contract | `apps/core/internal/booking/saga.go:1176-1182`; `apps/core/internal/booking/audit_seam.go:57-59` |
| `SET LOCAL search_path` is the **first** statement of every tenant transaction (contract-tested) | `apps/core/internal/db/setters.go:25-34` (the source's own wording, "as the **FIRST** statement of every transaction"); `apps/core/internal/db/db_test.go:54-59` (the two assertions that pin it). **Stated precisely, because the test restates the source rather than repeating it: `BEGIN` is `got[0]` and `SET LOCAL search_path` is `got[1]`** — so the guarantee is *first user statement*, not *first statement on the wire*, and `:53-58` was the previous revision's range (`:53` is the preceding `}` and it cut the final assertion). D3 rule 3's reliance is on the ordering, which is what the test checks |
| `WithSearchPath` takes a **caller-supplied** schema string — "the schema the caller named" | `apps/core/internal/db/doc.go:20-31` |
| `EnsureTenantSchema` materialises `TenantModels()` at **tenant birth only** | `apps/core/internal/models/tenant.go:399-407`; non-test callers `apps/core/internal/provision/provisioner.go:503`, `apps/core/internal/seed/store.go:151` |
| Tenant tables are created **on demand**; never by iterating AutoMigrate across tenants | `docs/architecture/migration-policy.md` §1 |
| `public.tenants` carries `schema_name` and `deleted_at` — the sweep's enumeration source | `apps/core/internal/models/public.go:57-74` (`:64` `schema_name`, `:73` `deleted_at`) |
| The worker's runtime precedent: a separate cobra binary | `apps/core/cmd/audit-relay/main.go:26,76,99` |
| `AUDIT` is configured with `Replicas: 1` — "single replica for dev; 3 for prod" | `apps/core/internal/audit/relay/stream.go:37` |
| The invitation path's real constraint — no idempotency outcome stored yet | `apps/core/internal/journey/service.go:736-743` |
| The `CounterKey`/`Counter` port this ADR charges, with **no port widening** requested | `docs/adr/ADR-028-rate-limit-counter-dimensions.md:66,90` |
| `TKT-099:51`'s placement decision **and its own extraction trigger** | [TKT-099](/docs/tickets/TKT-099-noop-email-sender.md) `:51` (decision-log row) |

**Round-3 evidence — the S-a bypass chain, and the B2′ tier anchor**

| Claim | Citation |
| --- | --- |
| **The bypass's tag producer**: `BlindIndexEmailLookup` takes a **plaintext** address and its own doc comment says it serves "the `public.users` / `public.invitations` `email_lookup` columns" | `apps/core/internal/authz/pii.go:62-66` (interface), `:63-64` (the doc comment) |
| **The bypass's plaintext source**: `tenant_template.invitations.email` is `TEXT NOT NULL` — plaintext, inside the tenant's own schema | `apps/core/migrations/000025_tenant_identity.up.sql:119` (and it has no writer: `apps/core/internal/models/tenant_identity.go:166`) |
| The anchor's routing column, and the `sub` correlator the guard must also exclude | `apps/core/internal/models/membership.go:96` (`email_lookup`); `apps/core/migrations/000009_pii_blind_indexes.up.sql:63` (`sub_lookup TEXT` on `public.bootstrap_sessions`) |
| `WithSearchPath` takes a caller-supplied schema string — the seam form 2 polices | `apps/core/internal/db/doc.go:20-31` |
| **Guard (d)'s implementability** — an import-discipline AST walk already exists | `apps/core/internal/availability/counter_test.go:5` (`go/parser`), `:138-139` (`parser.ParseFile(…, parser.ImportsOnly)`) |
| …an `ast.Inspect` package walk already exists | `apps/core/internal/cache/contract_test.go:4-5` (`go/ast`, `go/parser`), `:76-81` |
| …the `reflect`-over-`TenantModels()` precedent | `apps/core/internal/models/models_test.go:68-80` |
| …and the "widening is ADR-level, not a code tweak" precedent guard (d) inherits | `apps/core/internal/models/anchor_test.go:33-36`; the mutation-check shape at `:128-143` |
| **`morning_of` is a calendar-day anchor, not an offset** | value shape `docs/adr/ADR-007-booking-scheduling-engine.md:727`; `DefaultReminderTiers` `:729-735`; the rationale that names it a *morning* reminder `:709` |
| …and its firing instant is **defined nowhere** — ADR-007 §3.5 spells offsets only | `docs/adr/ADR-007-booking-scheduling-engine.md:297`, `:410` (`rg -i morning` over ADR-007 returns only `:709`, `:727`, `:730`, `:731`, `:733`) |
| …and a 07:30 booking is reachable, so the failure is real rather than theoretical | `min_booking_notice_minutes` default 60 — `docs/adr/ADR-007-booking-scheduling-engine.md:747` (rationale `:706`) |
| The invitation path's best-effort posture: stderr at `:768`, the **201 at `:773-774`** | `apps/core/internal/journey/service.go:768,773-774` |
| `SET LOCAL search_path` ordering, stated the way the test states it (`BEGIN` is `got[0]`, the `SET` is `got[1]`) | `apps/core/internal/db/setters.go:25-34`; the assertions at `apps/core/internal/db/db_test.go:54-59` |

**Evidence-status disclosure — one cited source is untracked.** `docs/research/compliance-readiness.md` exists in this working tree but is **not committed**: `git ls-files --error-unmatch docs/research/compliance-readiness.md` → "did not match any file(s) known to git", and `git ls-files docs/research/` returns only `session-durations.md`. `ADR-001:206` already records the same three-file disclosure, including this one. [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only) therefore rests its binding rule on **tracked** sources (`tenancy-data.md:89`, `rating-and-reviews.md:273`, `content-moderation.md:983`) and does not rest any ruling on the untracked document's claims. **Owed:** track it, or re-cite its consent content from a tracked home. Owner: PM — the same debt `ADR-001:206` names.


**Evidence-status disclosure — two more cited sources are untracked, found by extending the citation sweep to bare-filename forms.** The `path:line` sweep is clean (**0 out of range, in both populations** — the architect's own prose and the file as a whole; see the count note immediately below), but it tests only that form, which is why it missed this and why it also missed `backend-lead`'s N1. Re-running it over **bare-basename** references surfaced two cited documents that exist on disk and are **not committed**:

```
$ git ls-files --error-unmatch docs/architecture/mfa.md
error: pathspec 'docs/architecture/mfa.md' did not match any file(s) known to git
$ git ls-files --error-unmatch docs/architecture/signup-fields.md
error: pathspec 'docs/architecture/signup-fields.md' did not match any file(s) known to git
$ git ls-files --others --exclude-standard docs/architecture/ | wc -l
2
```

Both are cited by this ADR, so the treatment is R5's, applied per-source rather than globally:

- **`signup-fields.md:147`** carries the `kid` + scope-labels-only rule that [D6](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary)'s log/trace hygiene rule and [D9](#who-may-read-a-label-the-visibility-rule)'s label rule restate. **No ruling rests on it alone**: the identical clause is tracked at `crypto-layers.md:86-87` and `tenancy-data.md:103-104`, and both are now cited alongside it. The rule survives the disclosure; the citation is re-grounded, not dropped.
- **`mfa.md:50-51`** was the SMS row's basis in the first revision and is **superseded anyway** — [D2's SMS row](#d2--the-channel-set) now rests on [email.go](/apps/core/internal/journey/email.go) `:24`, a tracked source, and `mfa.md` survives only inside the correction note that records the category error. **Nothing rests on it.**
- No other untracked document is cited by this ADR: the other 40 files under `docs/architecture/` are all tracked, so this is a two-file debt, not a directory-wide one.

**Owed:** track both, or re-cite their content from a tracked home. **Owner: PM**, alongside the `ADR-001:206` debt — and note the pattern: three of the four untracked documents this repo's ADRs lean on are cited by *this* ADR, which suggests the debt is systemic rather than per-document. **Method note, recorded because it will recur:** a `path:line` sweep is necessary and not sufficient; the bare-basename pass is what found this, and it is cheap, so it belongs in the next round's AC.

**Sweep counts, restated because the previous figure went stale — a finding of my own round-3 audit, not a reviewer's.** The first revision recorded "155 `path:line` citations … 0 out of range". That number was measured on the architect's prose **before the four reviewer blocks were appended**, and it silently stopped describing the file. Counts are now stated as **two populations**, both re-run after every edit in round 3:

| Population | Locator occurrences | Distinct `path:line` pairs | Out of range | Cited but untracked | Unresolved |
| --- | --- | --- | --- | --- | --- |
| **Architect's prose** (everything above the first reviewer block, `### backend-lead — 2026-10-06`) | **378** | **242** | **0** | 2 (`signup-fields.md`, `mfa.md` — disclosed above) | 4 — all **bare-basename forms matching more than one tracked file** (`bun_store.go`, `counter.go`, `counter_test.go`, `service.go`), each resolved by hand against the package its sentence names |
| **Whole file** (including all **nine** append-only reviewer blocks, which contribute **229** distinct pairs of their own) | **884** | **471** | **0** | 2 (same two) | 9 — the same four plus `config.go`, `doc.go`, `lib.rs`, `membership.go`, `tenant_identity.go`; **every one is a bare-basename form, and none is the architect's claim** — they appear only inside reviewer blocks |
| **Internal anchors** (every in-document `#`-fragment target) | — | **174 headings, 172 link occurrences, 43 distinct targets** | **0 broken** | — | **0** |

Three populations, because the third is what caught the round-4 self-audit's dead link. **The figures above are re-run after every edit — and this fold is where that claim stopped being decorative and started being a defect report:** rounds 4 and 5 did **not** re-run them, so the table sat on its round-3 measurements (prose 353/195, whole file 714/288, "**all six** append-only reviewer blocks", 124 headings / 148 links) against a file that now carries **nine** blocks and 4,508 lines, and `:1195`'s assertion that the counts are never restated from memory was itself the stale figure. **A self-report about verification is the one number in this document nobody re-reads**, which is N5's class and `:1133`'s class aimed at the disclosure that exists to catch them (`backend-lead` round 6 did not raise it; the round-5 self-audit did). **The method is now recorded so the numbers are reproducible rather than trustworthy:** a locator is `[A-Za-z0-9_./-]+\.(md|go|ts|tsx|sql|mjs|rs|cs|yaml|yml|json|sh|css|html|proto|toml):N[-M]`; *occurrences* are regex matches, *distinct pairs* are `(file, start, end)` triples; *out of range* means `start < 1` or `end >` the resolved file's line count; *cited but untracked* means the path resolves on disk and `git ls-files --error-unmatch` fails; *unresolved* means a bare basename matching more than one tracked file, which is **reported rather than guessed**. **One disclosure the restatement forces, and it is the honest consequence of writing the method down:** the earlier figures were produced by a sweep whose pattern was never recorded, so they are **not comparable** to these — run against `c287b868`'s own blob, the method above returns 359/227 and 756/401 where the table said 353/195 and 714/288. **A count whose method is unrecorded is a claim about a pass, not evidence about the file** — the same shape as the untracked probe `security` round-5 observation 8 named, and the reason this fold records the pattern instead of only the totals.

**A fourth sweep was extended in round 3 for the same reason the third was: a resolver that cannot resolve a thing is not evidence that the thing is absent.** The bare-basename pass had a **prefix list** that predated `internal/availability/` and `internal/cache/`, so when round 3 cited an AST-walk precedent in those two packages by bare filename the sweep reported **unresolved** — on a citation that resolves perfectly well by hand. Two readings of that report are possible and the sweep could not distinguish them: a real defect, or a gap in the tool. **It was a gap in the tool**, and the honest response was to widen the resolver rather than to change the citations, because this document uses bare basenames deliberately and consistently (`saga.go:1189-1199`, `bun_store.go:199-206`, `anchor_test.go:37-43`) and a citation style that only resolves when a prefix list happens to contain the package is not a style. Both new directories are now in the resolver's prefix list and the prose population reports **0 unresolved**. **A negative result from a tool is a claim about the world only if the tool could have found the thing.**

**A third sweep pass was added in round 3, and it is the one that found the defects — a range check is necessary and not sufficient twice over.** The table above answers "is the line in range". It cannot answer "does the cited line carry the claim", and that second question is where every locator defect of the last three rounds lived. So a **content pass** now runs over the Evidence table: for each `path:line`, print the resolved text of the target line and read it against the claim beside it. **170 locators, 155 distinct, 0 out of range, 0 unresolved (besides the two disclosed untracked sources)** — and it found **two defects in my own prose that three reviewers had not caught**, both now fixed: (1) the evidence-table row for the sweep's enumeration source still carried the **pre-round-2** `public.go:57-75` / `:63` / `:74` locators, because the round-2 correction was applied to D8's prose and never to the table; (2) `journey/service.go:768-770` was cited for "send failure writes stderr **and the 201 is still returned**", but `:769-770` are two closing braces and the 201 is `:773-774`. A third, smaller one: `db_test.go:53-58` began on a `}` and cut the final assertion. **The class is worth naming: a correction applied to prose and not to the table beside it is a stale claim in the place a reader looks last.** That is now the reason this pass exists, and it belongs in the next round's AC for the same reason the bare-basename pass did.

Both populations are reported because a single file-wide number hides whether the *author's own* claims are clean, and because the reviewer blocks are not the architect's text to be swept. **This pass also caught a filename I had guessed wrong** — `ADR-026-ephemeral-session-credentials.md` is in fact `docs/adr/ADR-026-recording-key-hierarchy.md` — which is the same locator-precision class `backend-lead` raised as F4 and the reason the resolver checks for *unresolved* references separately from out-of-range ones. **An out-of-range-only sweep is necessary and not sufficient**, which is now the second time that sentence belongs in this document.

## Response to review — round 1 (2026-10-06)

Both summoned reviewers returned **`CHANGES-REQUESTED`** on 2026-10-06: `backend-lead` with 9 blocking items (B1–B9) and 4 observations (N1–N4), `security` with 9 changes plus a citation audit. Their blocks are in [Review verdicts](#review-verdicts) and are **append-only and unedited**. This section is the author's response: what moved, what was rejected and why, and the two places where a reviewer was right about the finding and wrong about the fix.

### The one that changed direction: D3's resolution leg

**`security` change 1 and `backend-lead` B1 are the same defect, found independently.** Both verified here before being accepted — every schema claim re-derived from source this pass.

> **D3 as first drafted asserted a resolution leg the accepted schema does not permit. It does not: no tenant-scoped table carries a sealed address, and the absence of a stored anchor↔tenant join is a recorded design decision, not a gap. **No MVP notification has a resolvable recipient until `tenant_{tid}.users` carries a sealed address.**

**Did D3's direction change? Yes, in its mechanism; no, in its answer.** The answer to Q1 is unchanged and `security` ruled the recorded branch **PERMITTED** — the worker may decrypt, Q2 is not forced to in-app-only, and email is not deferred. What changed is that D3 is now explicitly **two-phase**, and the honest answer is recorded rather than engineered around:

| | First revision | Now |
| --- | --- | --- |
| Where the ciphertext comes from | "`encrypted_email` *inside the tenant scope*" — **false against the schema** | Phase A: **nowhere** — no recipient, notice is `SUPPRESSED{recipient-unresolvable}`. Phase B: a sealed column on `tenant_{tid}.users`, read inside the tenant's own schema |
| Is "the worker is not a second boundary" true? | Asserted, on a premise the schema contradicts | **Trivially true in Phase A** (nothing decrypts) and **true by construction in Phase B** (a tenant-schema read). Never true via an anchor read — which is rejected as unreachable first and inadvisable second |
| Who may read `public.users` | unstated | **The worker may not.** D3 rule 5 makes an anchor read a terminal tenant-boundary violation, so the phase transition cannot be quietly faked |

**Why this is a direction change and not a wording fix:** the first revision's one-boundary argument was *about* a read that did not exist. The only way to make it exist was a `public.users` read — which `backend-lead` called "a cross-tenant join" and `security` called reachable-by-blind-index. **Neither is right, and the truth is stronger than both: it is unreachable.** The anchor routes on `email_lookup`, and a blind index cannot be computed from a `sub`. So the route would have required the plaintext address the design had forbidden itself from carrying, and the fix would have converted a *missing capability* into a *new holder of anchor access* (`ADR-025:75`'s residual). Shipping dark costs a counter; shipping via the anchor costs the unlinkability property the schema was designed to hold.

### Two reviewer corrections, on evidence

| Reviewer claim | Verdict | Why |
| --- | --- | --- |
| `security` (change 1): the fix is blocked "until `tenant_{tid}.users` carries a sealed address, **which the guard currently forbids**" | **Half right** | The guard that forbids it is `anchor_test.go`, and it guards **`public.users`** — the 5-column allowlist at `:37-43` is the columns of [membership.go](/apps/core/internal/models/membership.go) `:92-100`. It does **not** block a tenant-scoped sealed column. What [000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:41-44` forbids on the tenant table is specifically **`email_lookup`**, and its reason — a byte-identical HMAC tag replicated across N schemas is a correlator at rest — **does not transfer to a ciphertext sealed under the tenant's own key**. And the accepted schema **already licenses the pattern**: `tenant_template.invitations.encrypted_email` ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:121`) is exactly a tenant-scoped sealed address. The honest gap is narrower and more fixable than the review stated: the pattern was accepted for the pre-identity row and never built for the enrolled one. |
| `backend-lead` (B1): the reachable chain is `bookings.created_by` → `public.opaque_records.sub` → `public.users.encrypted_email` | **Rejected — it does not exist** | A tenant-local `sub` is fresh per enrollment and never ported: [tenant_identity.go](/apps/core/internal/models/tenant_identity.go) `:77-86` — "The legacy global `sub TEXT PRIMARY KEY` on `public.opaque_records` is **the shape forbidden here**". And `public.opaque_records` was **demoted** — it "serves operator/B1 verifiers only; C-side reads `tenant_{id}.ident`" ([opaque_record.go](/apps/core/internal/models/opaque_record.go) `:57`). This matters beyond pedantry: `backend-lead` called the chain "implementable, and it is defensible", and that is the only argument that ever existed for taking it. It is not implementable. |
| `security` (change 6): the day-one consequence of default-off is "the channel is inert in prod on launch" | **Accepted and extended** | Correct, and it does not stop there: default-off-in-prod implies **default-on elsewhere**, which makes the *production* posture the **untested** one — the inverse of TKT-215 AC6's lesson. [D3](#why-the-switch-is-its-own-and-not-inherited) now requires the switch-off path to be tested explicitly and **forbids** a `…_FORCE` override, since [email.go](/apps/core/internal/journey/email.go) `:12-14,92` shows why that escape hatch is not a control. |

### Disposition

| Item | Disposition | Where addressed |
| --- | --- | --- |
| B1 + S1 | **Addressed — direction changed** | [D3 Phase A/B](#the-ruling-that-changed-in-review-there-is-no-resolvable-recipient-today); D11 R11 |
| B2 | **Addressed** | [D1's closed `TriggerRef` union](#identity--one-closed-union-rewritten-in-review); D4 reason 4 now derives from it; D4's competing tuple deleted; `Supersedes and Amends` row updated |
| B3 | **Addressed** | [D4's materialization precondition](#the-materialization-precondition-a-new-notice-table-does-not-exist-in-any-existing-tenant); D11 R13 |
| B4 | **Addressed** | [D5's `DELIVERED`-has-no-producer paragraph](#every-reason-code-classified-exactly-once); D11 R12 |
| B5 | **Addressed** | [D3 rule 2 is now normative on the port](#the-shape-that-keeps-it-one-boundary); the resolver's home and the per-call Transit-client cost are named in [D3's rejected alternatives](#the-shape-that-keeps-it-one-boundary); `service.go:767` is no longer cited as the precedent for the *shape* |
| B6 | **Addressed** | [D3 rule 3](#the-shape-that-keeps-it-one-boundary) |
| B7 | **Addressed** | [D7's placement ruling](#the-workers-runtime-and-the-seams-placement) — reverses `TKT-099:51` |
| B8 | **Addressed** | [D7's parameter table](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted); D11 R15 |
| B9 | **Addressed** | [D7's runtime ruling](#the-workers-runtime-and-the-seams-placement) |
| N1 / S9 | **Addressed** | Every `cmd/core/serve.go` bare form now resolves; `README.md:53,55`; `ADR-001:134,168`; `mfa.md:50-51`; `ADR-001:18,20,24` |
| N2 | **Addressed** | The invariant is now quoted **verbatim** with the right line |
| N3 | **Addressed** | [D4 limit 1](#what-late-never-absent-does-not-cover--three-honest-limits) |
| N4 | **Addressed** | [D5's reconciling table](#reconciling-the-two-landed-postures) — `EventPending` unchanged, stated explicitly |
| S2 | **Addressed** | [D3's switch section](#why-the-switch-is-its-own-and-not-inherited) — three consequences |
| S3 | **Addressed** | [D8's sweeping-actor rule](#the-sweeping-actor--not-ruled-before-review) — enumeration table, role limit, one-`WithSearchPath`-per-tenant invariant, owner |
| S5 | **Addressed** | [D2's SMS row](#d2--the-channel-set) — basis corrected to [email.go](/apps/core/internal/journey/email.go) `:24`; "stable under either answer" explicitly bounded, with the second-kill-switch consequence recorded |
| S7 | **Addressed** | [D6's fact-map section](#the-fact-map-closed-enumerated-field-level-no-pii-and-bounded) — closed schema, no-PII field rule, 30-day bound, D7 reconciliation |
| S8 | **Addressed** | [D9's visibility rule](#who-may-read-a-label-the-visibility-rule) — two-sided, with `notification_pending_gauge` explicitly fine |
| S7's D6-rule-3 contradiction | **Addressed** | Same section, part 1 — the ban is on *rendered prose*, the payload is *enumerated and machine-valued* |
| S9's citation audit | **Addressed** | All three off-by-one locators fixed |
| Missing: rate limiting, queue bounds, two failure contracts | **Addressed** | [Rate limiting and backpressure](#rate-limiting-and-backpressure-what-the-first-revision-omitted); [D5's one-interface-two-contracts ruling](#every-reason-code-classified-exactly-once); D11 R14 |
| **Nothing rejected outright** | — | Two reviewer claims are **corrected above** on evidence; no finding was dismissed |

**Still not decided, and who owns it:** Q2's MVP channel set (`product`); D3 Phase B's schema (`database-lead` under `TKT-125` Phase 0); transport selection (`backend-lead`); `reminder_tiers` vocabulary (`product` DRI / `architect` acceptor / `backend-lead` implementer); the `public.invitations` convergence (`database-lead`); and the `TKT-144`/`TKT-151` re-cuts (`backend-lead`, not this slice). **The ADR stays `draft`; `reviewed` is earned only when both reviewers return plain `ACCEPT` on this folded text.**

## Response to review — round 2 (2026-10-06)

Both summoned reviewers again returned **`CHANGES-REQUESTED`** on 2026-10-06, and this round **both conceded the round-1 corrections outright** — `backend-lead` withdrew its B1 join chain ("Implementable, and it is defensible was wrong twice") and `security` withdrew "which the guard currently forbids" ("I named the wrong guard"). Neither overturns any ruling's direction; the D3 invert-branch stays **PERMITTED**. Both blocks are in [Review verdicts](#review-verdicts), **append-only and byte-untouched**.

**The one finding that mattered, and it was the same defect found twice.** `backend-lead` B1′ (blocking) and `security` change 1 (blocking) independently discovered that **Phase B's key class was wrong and the document contradicted itself on it in four places**. Both are right, and my ruling is the L3 reading: the benefit claim at the adoption row is deleted, and the key is re-owned away from `database-lead`. Full reasoning, verification, and the ownership correction are at [Phase B's key class](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver); the deferral is [R11b](#d11--explicit-deferrals-their-owners-and-the-meta-fact-that-nothing-runs).

### Disposition of every round-2 item

| # | Item | Disposition | Where it is now | What changed |
| --- | --- | --- | --- | --- |
| **S1 / B1′** | Phase B's key class is self-contradictory; the "not readable outside its tenant" differentiator is false | **ACCEPTED IN FULL — ruling changed** | [Key ruling](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver); D3 Phase B; the adoption row; `:720`'s Consequences bullet; [R11b](#d11--explicit-deferrals-their-owners-and-the-meta-fact-that-nothing-runs) | **Phase B is L3 `pii-email`** — a single platform-global key with **no `context`**, therefore no tenant AAD binding. The L2 reading is not merely unbuilt, it is **unavailable** (three missing artifacts, enumerated). The justification is rewritten to *tenant-scoped routing with no stored anchor↔tenant join*, and the confidentiality upgrade is **re-owned to `security` as R11b**, not `database-lead` |
| **S2** | Guard (b) is **unsatisfiable** — Go reflection cannot both flag and not flag `string` params in one list | **ACCEPTED IN FULL** | [D3 rule 2](#the-shape-that-keeps-it-one-boundary); [guard (b)](#rule-2-as-a-construction-requirement-not-a-comment) | The recipient crosses as **`notify.Recipient`** — unexported fields, no `String()` — which turns guard (b) into a **type-identity allowlist** (`anchor_test.go:37-43`'s shape) instead of a parameter-name heuristic, and makes the blindness check satisfiable |
| **S3** | Rule 5's anchor-read prohibition must become a **build-failing guard** (reviewer's own ruling) | **ACCEPTED — ruled, not just noted** | [Guard (d)](#rule-2-as-a-construction-requirement-not-a-comment); rule 5; the Phase-A cost paragraph | **New fourth guard** with its own blindness check. The reviewer is right that a counter which fires when *nothing* resolves and stays silent when a builder resolves the *wrong* thing successfully is not a control; the counter is now the second line, not the only one |
| **S4** | `:243` says the kill switch's off-state is `FAILED`; `:247`/`:345` say `SUPPRESSED{kill-switch-off}` | **ACCEPTED — one word, and it was a real fail-open** | [Why the switch is its own](#why-the-switch-is-its-own-and-not-inherited) | All three sites read `SUPPRESSED{kill-switch-off}`. The reviewer's reasoning is adopted: `FAILED` is **retried** under D5's own table, so a PII switch generating retry traffic after an operator disabled the decrypt is a small fail-open |
| **S5** | `subject-ref` is uncovered by the log/trace hygiene rule | **ACCEPTED IN FULL** | [D6's hygiene rule](#d6--template-and-rendering-ownership-server-owned-closed-vocabulary) | The rule now names `subject-ref`, **the operator replay path**, and D4's reconciliation query. A `(tenant, subject-ref)` tuple is a stable per-person correlator; replay identifies a notice by D1's opaque four-part tuple instead |
| **S6** | D8's sweep derives `search_path` from an unvalidated stored `schema_name` | **ACCEPTED IN FULL** | [D8 item 2](#the-sweeping-actor--not-ruled-before-review) | The sweep **MUST assert `schema_name == SchemaName(tid)` and refuse the row**. Recorded as defence-in-depth, not a live exploit — the reviewer was right that it is not one, and right that rule 5's own standard makes it a defect anyway |
| **S7** | D9's oracle re-opens by **differencing** two counters | **ACCEPTED IN FULL** | ~~[The two counters are not independently readable]~~ — the heading this row linked to was **removed in round 3**; see [Why the tenant-visible suppression space is one-dimensional](#why-the-tenant-visible-suppression-space-is-one-dimensional) | Ruled **in the metric shape, not the prose** — which was the right instinct and the wrong shape. **SUPERSEDED IN PART by round 3, and the supersession is recorded here rather than left as a stale claim**, because this row is what a reader checking the round-2 fix would find: the coarse bucket `{DELIVERED, FAILED, OTHER-SUPPRESSED}` is **replaced** by `{DELIVERED, FAILED}` plus `{transient}`-only on `failure_total`, and `security` round 3 refuted the closure claim with this ADR's own arithmetic. The reasoning survives — a sentence is not enforceable and a shape is — and so does the choice of *what* to protect: `security`'s first option, carried to both counters, so the tenant keeps its own-configuration visibility |
| **S8** | Two off-by-one citations + one D10 framing clause | **ACCEPTED IN FULL** | [D8 item 1](#the-sweeping-actor--not-ruled-before-review); [D10](#d10--consent-and-basis-consent-gates-the-promotional-class-only) | `schema_name` `:63`→`:64`, `deleted_at` `:74`→`:73`, range tightened `:57-75`→`:57-74`. D10 now says **in the text** that its three sources are internal architecture documents, **not compliance authority** |
| **B1′** | Same as S1 — recorded once, not twice | **ACCEPTED** | Same as S1 | See above |
| **F1** | The `TriggerRef` union is **not injective** — `ReasonCancelByConsumer` aliases `ReasonConsumerCancel` | **ACCEPTED IN FULL — blocking** | [D1's identity](#identity--one-closed-union-rewritten-in-review) | **`{from}` joins `{reason}`** in all four booking arms, which is the fix the *producer's own comment* prescribes (`settlement.go:60-61`: the money effect depends on the ORIGIN state, not on this code). Injective over all seven emissions, table included. Also corrected the **one-winner locator** to `bun_store.go:199-206` — a real finding of my own |
| **F2** | D6's 30-day purge inverts D4's "no dispatch row" predicate; D7's `MaxAge` > 30 days has the same hole | **ACCEPTED IN FULL** | [D4's predicate](#level-triggered-reminders-the-source-of-truth-is-a-query-not-a-message); [D6 part 3](#the-fact-map-closed-enumerated-field-level-no-pii-and-bounded); [D7's table](#delivery-guarantees--every-parameter-named-including-the-one-the-first-revision-omitted); R7 | Two halves. **Reconciler:** predicate scoped to **`slot_start >= now()`** — sound because every tier is a pre-booking lead, which makes the purge bound and the query horizon provably disjoint. **Bus:** `MaxAge` **inverted** to `≤ ` the purge bound, so a redeliverable message always finds its dedup row. Cost of the corrected direction stated, not absorbed |
| **F3** | Rate-limit rule 5 asserts a "stated maximum depth" and states none; rule 2's window is unnamed | **ACCEPTED IN FULL** | [Rate limiting rules 2, 4, 5](#rate-limiting-and-backpressure-what-the-first-revision-omitted) | Rule 5: **10,000 pending attempts per tenant**, with the reasoning (an order of magnitude above a minute at rule 2's ceiling). Rule 2: `CounterKey{Tenant: kid, Target: ""}` with **`Window{Name: "", TTL: time.Minute}`** — **corrected in round 5** (`backend-lead` **B5′**) to **`CounterKey{Tenant: kid, Subject: "notice-dispatch", Target: ""}`**, because the two-field literal left `Subject` zero-valued and an empty `Subject` is a hard error in both landed `Counter` implementations, which the port's contract turns into a deny. The round-2 fix verified `Window.Name` and `Target` and did not check `Subject`; the row is corrected rather than left describing a literal the port rejects |
| **F4** | Two locators name the wrong line for the claim | **ACCEPTED** | D3 rule 4; D5's `ciphertext-null` row | `:756-759`/`:757-759` → **`:756-760`** in both places, with the reason stated (`:760` is the stderr write, `:757-759` is comment-only, `:756` opens the branch). The reviewer is right that "in range" is weaker than "the cited line says what the claim says" |

### My own round-3 findings — recorded, because a clean list would be less useful than an honest one

Three defects survived two review rounds, and **one of them is the same class a reviewer already found**, which makes it worth naming rather than quietly repairing.

1. **D5 claimed to be the authoritative classification of every closed reason code, and it was not** ([the table](#every-reason-code-classified-exactly-once)). It named three rows in prose where D9 named the same three by different slugs — `cross-tenant`, `template-unknown`, `transient` — so no builder could implement `notification_failure_total{reason}` from D5 and D9 together without inventing a translation. And it **omitted three codes the rest of this ADR names**: `consent-withdrawn` and `kill-switch-off` (named in D5's own prose and in D9's `suppressed_total`) and **`backpressure-exhausted`**, which **I introduced in round 1** via D11 rule 5, classified it in that rule, and never entered it anywhere. That is `security`'s round-1 change 3 one level up: the fold fixed the *instances* and left the *rule*. Fixed by pinning ten canonical slugs in one table, adding the three missing rows, defining the difference between `recipient-absent` (anchor gone) and `recipient-unresolvable` (schema gate — a builder had no way to choose), and updating D9's enumerations to match. **This is the defect I would most expect round 3 to have found, and neither reviewer did.**
2. **The one-winner locator was wrong in my own text** (`saga.go:1176-1182` → `bun_store.go:199-206`). `saga.go:1176-1182` is `expirySkip`, a **read-back** idempotency check on the expiry path; the property is enforced on the **write**, by a conditional `UPDATE … WHERE id = ? AND status = ?`. `backend-lead`'s round-2 severity reasoning is nonetheless **correct** — and now better founded, because the write-side guard is a stronger property than the read-side one they cited. This is also the **second round running in which a locator was right about the file and wrong about the line**, so it is recorded as a pattern, not a slip.
3. **The citation sweep's own count was stale** ([the disclosure](#evidence-and-references)). `:917` asserted "155 `path:line` citations … 0 out of range", measured before the reviewer blocks were appended — the four blocks contribute ~84 distinct pairs of their own. The number is now stated as **two populations** (architect's prose vs whole file), both 0 out of range, with the reason the two differ. A self-measurement that has silently gone stale is the same class as an unstated bound.

**Out of scope, found and not fixed, so it is not lost:** `docs/architecture/crypto-layers.md:48` gives the L2 KEK `kid` grammar as `tenant/{tid}/kek/{purpose}/v{n}`, while `apps/core/internal/openbao/kid.go:44` gives it as `tenant/{tid}/kek/v{n}` (with the purpose carried in the Vault key *name* instead — `kek.go:15-17`, `PerPurposeKeyName` → `<slug>-<purpose>`). ADR-030 names no KEK `kid` grammar and rests no ruling on one, so this is **not** an ADR-030 defect; it is a live inconsistency between an architecture doc and code, in two files this slice does not own, and it is recorded here rather than fixed under a review round's cover.

### Locator remap for round 3 — every line number both reviewers cited has moved

Both round-2 blocks cite architect-prose **line numbers** (`:202`, `:243`, `:419`, `:456`, `:668`, `:720`, `:505`, `:545`, …). Round 3 inserted roughly 190 lines of architect prose above them, so **every one of those locators is now stale and none of them indicates an error.** They are recorded here so the next reviewer can verify against a list instead of re-deriving a mapping — and so that nobody mistakes a shifted number for a changed claim. **The claims are unchanged except where the disposition table above says otherwise.**

| Cited by the reviewers as | Now at | What it says now |
| --- | --- | --- |
| `:192` (Phase B key class) | **:219** | a **new** subsection, [Phase B's key class](#phase-bs-key-class-l3-pii-email-and-what-it-does-not-deliver) — the ruling, the four contradicting records, the three missing L2 artifacts, and the ownership correction |
| `:187` (the false DEK clause) | **:212** | the DEK clause is **deleted** and the correction stated inline, with the surviving correlator argument noted as not needing it |
| `:198` (the adoption row) | **:257** | differentiator rewritten to *row locality inside the tenant boundary with no stored join*; confidentiality claim removed |
| `:202` (Phase-A cost) | **:261** | points at [guard (d)](#rule-2-as-a-construction-requirement-not-a-comment) and states why the counter alone is not a control |
| `:243` (kill switch) | **:309** | `FAILED` → **`SUPPRESSED{kill-switch-off}`**, with the fail-open reasoning |
| `:224` (the `service.go` locator, rule 4) | **:283** | now **`:756-760`**, with why that range |
| `:357` (the same locator, D5 row) | **:430** | now **`:756-760`** in the classification table too |
| `:231` (the guard standard) | **:292**–**:305** | the guard table now has **four** rows; guard (b)'s satisfiability note at `:299`; guard (d)'s recorded ruling at `:303` |
| `:225` (rule 5) | **:284** | now names guard (d) as the mechanism that makes the rule mechanical |
| `:419` (30-day bound) | **:506**–**:516** | bound retained; the backwards mitigation replaced by the two-consumer obligation table (`:508`) and a named 30-day replay window |
| `:299` (D4's predicate) | **:367** | predicate now carries `slot_start >= now()`, with the disjointness argument |
| `:456` (D7 `MaxAge`) | **:552**, cost at **:560** | inequality **inverted** to `retry horizon < MaxAge ≤ purge bound`; the cost stated separately |
| `:505` (the sweep's enumeration) | **:603** | `schema_name` `:64`, `deleted_at` `:73`, range `:57-74`; **new** assertion-and-refuse requirement added here |
| `:508` (the sweep's invariant) | **:606** | unchanged, and now backed by item 2's validation rule |
| `:411` (D6 hygiene) | **:493**–**:498** | `subject-ref`, operator replay (`:495`), and the reconciliation query (`:496`) now named |
| `:545` (D9 `attempt_total`) | **:643** | tenant-visible `outcome` folded to a closed set; subtraction de-fanged |
| `:550` (D9's underlying rule) | **:648**–**:656** | new subsection on the differencing attack, and the rule extended to linear combinations |
| `:575` (D10's three sources) | **:687** | now says **in the text** that they are internal architecture documents, not compliance authority |
| `:668` (R11) | **:779** | scoped to the **column**; **R11b** added at **:780** for the key, owned by `security` |
| `:684` / `:685` (rate-limit rules 4 / 5) | **:797** / **:798** | depth **10,000**; the `MaxAge` inequality corrected |
| `:682` (rate-limit rule 2) | **:795** | window **named and given a TTL**: `Window{Name: "", TTL: time.Minute}` |
| `:720` (Consequences, same L3 key) | **:834** | unchanged in direction, strengthened to state the ceiling explicitly |
| `:917` (sweep result) | **:1063** | restated as two populations, both 0 out of range |
| `:936`–`:991` (round-1 response) | **:1072**–`:1127` | **byte-untouched** — nothing in this round edits it |
| `:688`/`:693` (the TKT-144/151 handoff rows) | **:805**/`:806` | byte-untouched; neither ticket was edited |

The four reviewer blocks are **byte-identical to their pre-round-3 content** — verified with `git diff`, which shows no hunk inside any of them. **Their line numbers are deliberately not given here**, and that omission is a decision rather than an omission: this response section sits *above* them, so any edit here shifts them, and a self-invalidating number is worse than a stable heading. Find them by heading, which does not move:

- `### backend-lead — 2026-10-06 — CHANGES-REQUESTED`
- `### security — 2026-10-06 — CHANGES-REQUESTED`
- `### backend-lead — round 2 — 2026-10-06 — CHANGES-REQUESTED`
- `### security — round 2 — 2026-10-06 — CHANGES-REQUESTED`

**This is the third time in three rounds that a line-number citation into a document under revision has caused confusion**, and the generalisation is worth recording once: **inside a document that is still being revised, cite a heading, not a line.** The `path:line` form is right for every *other* file in this corpus — those are not changing underneath us — and it is only citations into this ADR's own mutable prose that need the discipline.

### What is still not decided, and who owns it

Q2's MVP channel set (`product`) · transport selection (`backend-lead`, R12) · `reminder_tiers` vocabulary (`product` DRI / `architect` acceptor / `backend-lead` implementer) · the `public.invitations` convergence (`database-lead`, R3) · tenant-scoped confidentiality for stored email (`security`, **R11b**, new this round) · the `TKT-144`/`TKT-151` re-cuts (`backend-lead`, not this slice). **The ADR stays `draft`; `reviewed` is earned only when both reviewers return plain `ACCEPT` on this folded text.**

## Response to review — round 3 (2026-10-06)

Both summoned reviewers returned **`CHANGES-REQUESTED`** for the third time, and **defect counts went 18 → 13 → 5 → 0 targeted**. That trajectory is worth naming precisely, because it is also the shape of the defect: **three of the five were in text I wrote *in response to* round 2**, which is exactly the test `security` set in its round-2 preamble and applied to itself again this round. The character of the remaining findings has changed too — they are no longer *omissions*, they are **assertions that a builder could satisfy by reading them**. A guard that enumerates four forbidden spellings is satisfiable by writing a fifth. A proof step that states a property of a value this ADR defers to another owner is satisfiable by believing it. A closure claim is satisfiable by not doing the subtraction. **The single standard I am applying to this fold is the reviewer's own: require the property, do not assert it.** All six reviewer blocks are in [Review verdicts](#review-verdicts), **append-only and byte-untouched** — verified byte-for-byte against `HEAD`, 194,358 bytes on each side.

### Disposition of every round-3 item

| # | Item | Disposition | Where it is now | What changed, and *how* it is now required rather than asserted |
| --- | --- | --- | --- | --- |
| **S-a** | **Guard (d) has a reachable bypass.** `WithSearchPath(ctx, "public")` + `SELECT encrypted_email FROM users WHERE email_lookup = $1` names none of the four forbidden forms, and `BlindIndexEmailLookup` takes a **plaintext** address, which `tenant_template.invitations.email` supplies inside a *permitted* tenant read | **ACCEPTED IN FULL — blocking, and the reviewer's framing ("a clean-looking list" is not enforcement) is adopted as the section's premise** | [Guard (d)'s closed enumeration](#guard-ds-fail-condition-is-a-closed-enumeration-not-a-list-of-forms); [the chain fixture](#the-bypass-chain-as-the-blindness-check); the guard table row; rule 5; the Phase-A cost paragraph | **Four forms became five, and the fifth is the enabler.** The FAIL condition is a **closed enumeration of five forms over two surfaces**, and the two omissions are named: **form 2** a non-`tenant_*` schema string passed to `WithSearchPath`/`SET search_path`, and **form 4** the blind-index tag producer (`authz.BlindIndexer`) — the function the first version left out because its doc comment says "computes HMAC-SHA256(email)" rather than "reads the anchor". Forms 3 and 5 close the residue (anchor-routing columns in unqualified statements; unqualified anchor table names). **Surface is two, not one:** declared port interfaces **plus** `internal/notify`'s exported surface (`backend-lead`'s N1). **And the blindness fixture is now the bypass chain itself**, because a fixture containing one anchor reference cannot catch an attack that contains none |
| **S-b** | **D9's oracle closure is refuted by its own arithmetic.** `OTHER-SUPPRESSED` is *defined* as the sum of all suppression classes, so `attempt_total{OTHER-SUPPRESSED} − suppressed_total{cw} − suppressed_total{ks}` is still well-formed | **ACCEPTED IN FULL — and the reviewer's own arithmetic is now printed in this ADR as the refutation, because deleting it would have hidden the error** | [Why the tenant-visible suppression space is one-dimensional](#why-the-tenant-visible-suppression-space-is-one-dimensional); the visibility table; the round-2 disposition row | **The metric shape is rebuilt, not re-described.** `attempt_total`'s tenant-visible `outcome` becomes **`{DELIVERED, FAILED}` — the suppression outcome is *dropped*, not renamed**, because a rename preserves the quantity the attack needs; `failure_total`'s tenant-visible `reason` becomes **`{transient}`**, closing the *second* route `backend-lead`'s N1 found; and `suppressed_total` **keeps** `{consent-withdrawn, kill-switch-off}` — safe *only because* the total they belong to is now readable nowhere. The closure argument is now an **invariance**: hold the five tenant-readable values fixed and vary `c3`/`c4`; nothing a tenant can read changes. Specified as a **span test that fails the build**, not a sentence |
| **S-c** | **`decrypt-failed` is unassigned.** It is `RETRYABLE`, so "terminal-class → operator-only" excludes it, and it is neither `transient` nor `suppressed` | **ACCEPTED IN FULL — operator-only, on the reviewer's reasoning, which I adopt without softening** | [The visibility split is a total partition of D5's ten slugs](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs) | Assigned **operator-only**, because a per-subject count of "a ciphertext that exists and did not unseal" answers "did it decrypt?" — which the underlying rule forbids outright — and is a *different* identity-row property from `transient`. **And the split is made total by a required test**, not by an enumeration that happens to be complete: a test reads D5's ten slugs and asserts each lands in exactly one column, failing with the offending slug named. That fixes the *class* — the round-2 fold fixed the instances and left the rule |
| **S-d** | **Three locators name lines that exist and say something else.** `ADR-025:63` (×8), `tenant.go:59-75`, `service.go:128-130` | **ACCEPTED IN FULL.** **The reviewer owns its own disclosure and I make no recusal judgement** — it propagated `ADR-025:63` for two rounds without reading the target line, checked three versions in git history, found the claim itself true at `ADR-025:75`, and asked for the correction in its ticket row. The correction is a find-and-replace; that is exactly where it belongs | All three corrected in prose; the evidence table re-swept | `ADR-025:63` → **`:75`** in all **seven** prose occurrences (the six inside reviewer blocks are byte-untouched by rule); `tenant.go:59-75` → **`:89-108`** (`:59-75` is the `SessionID` nullability comment; the note now says so); `service.go:128-130` → **`:129-130`** with the word *decrypt* corrected to `:129` and the two-stage provenance recorded — **the first revision's `:129-130` + paraphrase was caught in round 2, and the fold then "corrected" it to `:128`, so the one citation two reviewers called verbatim-confirmed was off by one and I inherited it** |
| **B2′** | **One `ADR-007` reminder tier is not a pre-booking lead**, which breaks D4's reconciliation predicate. `morning_of` is a calendar-day anchor whose firing instant is defined nowhere, so a 07:30 booking's `morning_of` fires *after* `slot_start` and is **absent, silently** | **ACCEPTED IN FULL — blocking.** **The property is now REQUIRED on the vocabulary, not asserted about it**, and mirrored in R9's owner table exactly as asked | [The tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it); D4's disjointness bullet; D4's "late, never absent"; D6's obligation table; R9's owner table | **Every tier's due window MUST close strictly before `slot_start`.** A day-anchored tier's window is **`min(<its wall-clock fire time on the booking's local date>, slot_start − 1s)`**; a tier whose window cannot close before `slot_start` is **not schedulable** — refused, counted and alerted, **not clamped and not silently dropped**. The disjointness argument now reads "right *conditional on* the requirement", and the headline guarantee says so. R9's table carries it as **a constraint on `product`'s vocabulary, not a ruling about it** — the values stay `product`'s, ADR-007 §8.4 stays a proposal, and a proposal is now *checked against a property* instead of trusted to satisfy one |
| **N1** | `failure_total{reason=suppressed}` is a second route to the same quantity | **ACCEPTED — folded into S-b** | [Why the tenant-visible suppression space is one-dimensional](#why-the-tenant-visible-suppression-space-is-one-dimensional) | `{transient}` only, tenant-visible. This was the route the round-2 fold missed because it fixed `attempt_total` and not the second counter |
| **N2** | `settlement.go:58-60` should be `:60-61` | **ACCEPTED** | D1's evidence row; the round-2 disposition table | Corrected, with the note that `:58-60` opened at `const (` — in range and starting one line early, the weaker failure mode |
| **N3** | Rule 5's arithmetic is loose: 10,000 / 1,200 ≈ 8.3×, not an order of magnitude | **ACCEPTED** | D11 rule 5 | **The arithmetic is stated rather than characterised: at the ceiling rate the backlog reaches its ceiling in about 83 minutes**, and that number is what makes the depth a buffer measured in hours rather than a large-looking integer |
| **N4** | D6 part 3 bounds retention at 30 days but names no purge owner or mechanism | **ACCEPTED** | D6 part 3; the owner sits with R14/R15 | **Owner `backend-lead`**, with the direction of each failure named: a **late** purge is safe (the dedup row outliving its bound still dedups), an **absent** purge is the dangerous direction, because D7's inequality is stated *against* this bound |

### What the reviewers independently confirmed — recorded so a reader sees what was *verified*, not only what was *fixed*

Neither reviewer re-derived any of these from my disposition tables, and both said so. They are recorded because a response section that lists only defects makes a converged document indistinguishable from an unexamined one.

| Claim independently re-derived | Result | By |
| --- | --- | --- |
| **D1's `{from}` fix is injective** | **7/7 distinct with `{from}`; 6/7 without it.** The single collision without it is exactly `cancelFromPending` (`cancel.go:81`, `refunds: false`) against `cancelFromHeld` (`cancel.go:83`, `refunds: true`). Six construction sites emit seven events (`rg "BookingEvent{"` → six; `providerAction{` → two values), so six-sites/seven-events is structural, not asserted | `backend-lead`, third round, enumerating the **producers**, not my table |
| **`RefundID` is carried and correctly *excluded* from the dedup key** | Confirmed — `cancel.go:295-296`, `saga.go:498-499`. The exclusion rests on the **producer's own contract**: `settlement.go:60-61` documents the money effect as a function of the **ORIGIN state**, so `{from}` is *lossless* for `RefundID` on that pair, and a mutable payment identifier in a durable dedup key would be the worse design. The counter-case was checked too: `cancelFromHeld` reads `out.Refund.Refunded`, which *could* be false, and it still cannot collide because no other emission is `HELD → CANCELLED` | `backend-lead` |
| **D7's inverted `MaxAge` is sufficient, not merely tolerable** | Re-derived from the two clocks independently: the purge clock starts at terminal attempt state, which cannot begin before the first delivery attempt, which cannot precede publish. So `retry horizon < MaxAge ≤ purge bound` is **sufficient and conservatively so** — the terminal-state clock starts strictly later than the publish clock, so the bound holds with margin and does not even depend on the retry horizon being inside it. The first revision's `> 30 days` guaranteed the duplicate-mail case | `backend-lead` (and `security`, separately, checking the direction deliberately) |
| **D4's scope term is sound for offset tiers** | Confirmed arithmetically: a reminder dispatched at `slot_start − 24h` reaches terminal immediately and purges 30 days later, by which point `slot_start` is ~29 days past. **This is also what made B2′ findable** — the reviewer confirmed the leg and then tested the one input it depended on | both reviewers |
| **Both security-owned guards are buildable** | Guard (b) via the frozen type-identity allowlist (`anchor_test.go:37-43`'s shape) with the blindness check's two halves **simultaneously** satisfiable — which was impossible under the string-parameter version. Guard (d): **two of its three sources need an AST walk, so it is not literally the repo's existing idiom** — but the idiom exists in two files (`counter_test.go:5,138-139`; `contract_test.go:4-5,76-81`), so the argument that "a guard that is easy to write and omitted is worse than one that is hard to write and demanded" holds with **more** force than `security` claimed | `backend-lead` |
| **Phase B's key class is L3, and the deleted claim was false** | Ratified on four independent records plus an *unavailable*-not-merely-unbuilt L2 reading (three artifacts each verified **absent**, not merely unwired). "The deleted confidentiality claim was FALSE, so deleting it is correct rather than an escape: unlinkability rests on the **absence of a stored anchor↔tenant join**, which is independent of key separation, so Phase B still delivers tenant-scoped **routing** and the document no longer claims more" | `security`, explicitly declining to reopen it |
| **`TKT-144` / `TKT-151` both SURVIVE** | **Third consecutive confirmation.** Both *survive in substance, re-cut required*; `TKT-151` is additionally unbuildable from ADR-030 alone. Phase A ships no mail to an enrolled subject, so it discharges **none** of either ticket's ACs — it builds the machinery they wait on | `backend-lead`, third round, with `git status --porcelain` and `git diff --stat` on both → empty |
| **D9's differencing defence, D8's `schema_name` assertion, the `subject-ref` rule, the `SUPPRESSED{kill-switch-off}` correction** | All four discharged in full, the last verified by grepping the prose — the only surviving occurrences of the old `FAILED` reading are inside append-only reviewer blocks quoting the defect | `security`, checklist rebuilt from its own block |

### My own round-4 findings — eight, and finding 3 is the one that would have cost a build

1. **The evidence table still carried the pre-round-2 `public.go` locators.** Round 2 corrected `schema_name` `:63`→`:64`, `deleted_at` `:74`→`:73`, and the range `:57-75`→`:57-74` — **in D8's prose only**. The Evidence table row still read `public.go:57-75` (`:63` `schema_name`, `:74` `deleted_at`). Three reviewers passed it because it is in a table and the prose beside it says the right thing. **A correction applied to prose and not to the table beside it is a stale claim in the place a reader looks last** — the identical defect to the round-2 self-audit finding about a stale sweep count, one layer down.
2. **`journey/service.go:768-770` was cited for a two-part claim, and the range carried one part.** The stderr write is `:768`; `:769-770` are two closing braces; **the 201 is `:773-774`** (`storeOutcome(..., 201, out)` / `return out, 201, nil`). Fixed to `:768,773-774`. A third, smaller: `db_test.go:53-58` began on a `}` and cut the final assertion — `:54-59` — and the claim is now stated the way the test states it (**`BEGIN` is `got[0]`, the `SET` is `got[1]`**, so the guarantee is *first user statement*, not *first statement on the wire*).

3. **The enumeration I wrote in response to S-a contradicted its own second half — twice.** This is the finding the brief's own test predicted, and I nearly shipped it. Form 3 listed **`encrypted_email`** as a forbidden column, and form 5 listed **`users`** as a forbidden unqualified table. **Both names appear in the sanctioned Phase-B resolution**: Phase B reads `encrypted_email` out of `tenant_{tid}.users`, and it does so under a **tenant** search path. So as first written the guard would have **failed its own "this legitimate read must not be flagged" half on the very first Phase-B build** — a guard that blocks the one resolution the design mandates. Three further facts made the original scoping wrong rather than merely incomplete: `tenant_template.invitations` **does** carry `email_lookup` ([000025](/apps/core/migrations/000025_tenant_identity.up.sql) `:120`), so "forbid `email_lookup` in unqualified statements" forbids a tenant-schema read; and **every tenant-scoped query in this repo is unqualified** (`bun_store.go:144,151,179` are `FROM bookings` / `UPDATE bookings`), so the carve-out I had written — "not qualified with the tenant's own `tenant_{tid}.` prefix" — protected a qualification the codebase never uses. **Fixed by scoping forms 3 and 5 by *what the names mean*, not by *how they are written***: form 3 is now **routing columns only** (`email_lookup`, `sub_lookup`), **unconditionally**, because the notification path has no legitimate use for a routing column at all; form 5 is now **anchor-only tables only** (`pending_admin_invites`, `opaque_records`, `bootstrap_sessions`, plus `invitations` because R10 puts notices about invites out of scope), with `users` explicitly excluded and the reason stated. The must-not-flag half is now written as **code**, so a builder can check the guard against it. **Two probe assertions were added for this** — that form 3 excludes `encrypted_email`, that form 5 excludes `users` — because a defect that a probe would catch should not have survived the fold that introduced it.
4. **A dead internal link that was already dead at `HEAD`, and four rounds did not catch it.** `D7`'s paragraph "The saga's direct sink call is acknowledged as a bounded gap" was a **bold lead-in**, not a heading — so the cross-reference to it from the `MaxAge` cost paragraph had **no target and has never had one**. It resolved on no rendering, in any round. Verified present at `HEAD` before my edits, so it is not something this fold introduced. **Fixed by promoting the lead-in to a real `####` heading**, which is the minimal change that makes the existing link resolve; an anchor-resolver pass now reports **124 headings, 148 internal links, 0 broken**, where the same pass against `HEAD` reports 1 broken. **This is the same class as findings 1 and 2, and it is the one I am least able to excuse:** a link is a *claim that a thing exists*, and I had been reading claims of existence only in the form `path:line`, where a sweep could check them.

5. **A wrong count inside the S-b invariance argument.** The argument enumerates the tenant-readable series and then says "hold **all five** fixed" after listing six. The gauge is in the list but carries no weight in the argument, so the text now names the **five suppression-relevant** values (`d`, `f`, `transient`, `c1`, `c2`) and says why the gauge is excluded rather than leaving it to be counted.
6. **A loose claim, and the direction it was loose in matters.** The argument ended by calling `D` "the `S`" — borrowing the reviewer's framing for the *other* option. **There is no `S` in this shape**: no tenant-readable series equals `D`, so the subtraction is not zero, it is **undefined**. The text now says so, and says why the distinction is worth keeping: "the subtraction is zero" is the weaker claim and the one this would regress to.
7. **A factual error about D5's own table.** The `FAILED` aggregate was described as "`transient` + **both** terminal classes + `decrypt-failed`". D5's table has **four** `TERMINAL` rows, so `FAILED` is six slugs — the complement of `DELIVERED` and the four `SUPPRESSED` slugs in D5's ten. Corrected, with the arithmetic now stated so it can be checked against the table rather than trusted.
8. **"The sharpest remaining finding in D9"** — a live superlative on a finding this section has now had twice. Changed to "the sharpest finding this section has had — found in round 1, narrowed in round 2, and only actually closed in round 3", which is the same claim with a date on it.

**Findings 5 to 8 are the honest shape of this fold, and the reason is the same one as finding 3: they were found by reading my own new text against the source and against D5's own table — not by any pass.** A probe can check that `transient` appears in a partition; it cannot check that "both terminal classes" matches a table four rows down. **Findings 1, 2 and 4 came from new passes; findings 3 and 5 to 8 came from reading.** Both are necessary and neither substitutes for the other, and the second is the one that is easy to skip because it feels like what review is for.

**Findings 1 and 2 were found by a pass that did not previously exist, and that is the point.** The range sweep answers "is the line in range" and cannot answer "does the cited line carry the claim" — which is where every locator defect of the last three rounds lived. The new **content pass** prints the resolved target text of every Evidence-table locator for reading against its claim: **170 locators, 155 distinct, 0 out of range, 0 unresolved** besides the two disclosed untracked sources, **2 defects found in my own prose**. Finding 4 came from a third pass — an **anchor resolver** over every internal link — which is the same lesson one level up: **I was checking that the things I cited exist, and not checking that the things I pointed at exist.** Findings 1 and 4 came from new passes; **finding 3 came from reading my own new text against the source, and it is the finding I am least able to excuse, because it is the *third* instance of the round-3 pattern in a fold whose whole standard was "require the property".** All three passes now run on every edit — and the honest addition is that the passes did not catch finding 3 either. **A sweep checks that a thing says what you claim; only reading it against the code catches that your claim and its consequences disagree.**

### The internal-consistency probe, extended so it would have caught all five

**87/87 PASS.** The previous probe was 52 checks. Two of them were **replaced rather than added**, and that is the substantive change: **both asserted the properties they were checking.** One asserted that the four `ADR-007` tier names appear on `:727` and concluded the scope term was sound — which is precisely B2′: it verified the vocabulary *exists* and treated that as proof of a property of it. The other asserted the string `{DELIVERED, FAILED, OTHER-SUPPRESSED}` appeared and concluded the oracle was closed — which is precisely S-b: `security` refuted that string's closure with the ADR's own arithmetic. **A probe that greps for the shape of a fix cannot tell a working fix from a stated one.**

**What the extended probe now catches that it previously did not:**

| It now checks | By what method | Which finding it would have caught |
| --- | --- | --- |
| The guard (d) FAIL enumeration is **closed at five forms**, over **two surfaces**, and names the two the first version omitted | Counting the numbered form rows; asserting the `public`-search-path, anchor-routing-column, tag-producer and unqualified-table forms are each present | **S-a** — the old probe had no check on guard (d)'s predicate at all |
| The blindness fixture is **the whole chain** — `WithSearchPath(ctx,"public")` **and** `email_lookup = $1` **and** `BlindIndexEmailLookup` — with both halves stated as MUSTs | Asserting all three chain tokens appear in the fixture section | **S-a** — the old probe could not have distinguished a one-step fixture from a chain fixture |
| `morning_of` is a **day anchor with no defined instant**, *and* the ADR **requires** the property (`MUST`), *and* R9's owner table mirrors it | Reading `ADR-007:709/297/410` from source and asserting the requirement's wording in both D4 and R9 | **B2′** — the old probe asserted the tiers exist, which is the fallacy B2′ is |
| **The S-b arithmetic, re-run in the probe.** It builds the tenant-readable label vectors from the ADR's own stated sets and enumerates **2⁵ × 2⁵ sign-combinations**, asserting `c3`, `c4`, `c3+c4` and `D` are never reachable | Integer span enumeration over the five tenant series | **S-b** — the old probe's check was a regex for a label set, which passed on a label set that leaked |
| `decrypt-failed` is on the **operator-only** side, the partition is **3 tenant + 7 operator = 10 distinct**, no slug in both, and totality is **required by a failing build** | Parsing the split table and intersecting against D5's ten slugs | **S-c** — the old probe checked the pre-round-2 enumeration string. **Corrected in round 5** (`backend-lead` N8): the description said "7 tenant + 7 operator", which sums to 14, and the split is **3 + 7 = 10** — tenant-visible is `transient`, `consent-withdrawn`, `kill-switch-off`; the other seven are operator-only. The probe's *check* was total and the reviewer re-derived it by hand; only the description of what it asserts was wrong, which is the same class as N5 — a descriptive-layer claim the operative text does not carry |
| The four wrong locators are gone **and** the corrected line is what carries the claim — `ADR-025:75`, `tenant.go:89-108`, `service.go:129-130` (`:128` blank), `settlement.go:60-61` (`:58` is `const (`), plus the stale `public.go` table row | Reading each target line from source | **S-d** and **my own finding 1** |
| **20 new load-bearing citations** carry their claim on the cited line | `path:line` → resolve → substring/regex assert | the content class in general |

Two of the eight first-run failures were **bugs in the probe's own assertions**, not in the ADR — a mis-set line index and a regex that did not allow for column padding in a SQL literal. Both were fixed in the probe rather than by loosening it. Recorded because a probe whose failures are edited until they pass is not a probe.

### Locator hygiene, one more time, because it has now been wrong four rounds running

`ADR-025:63` was wrong in every version of `ADR-025` in git history and survived two rounds because nobody read line 63. `service.go:128-130` was wrong, was **corrected into a different wrongness** by the fold, and had already been called *verbatim confirmed*. `settlement.go:58-60` was in range and started one line early. `tenant.go:59-75` was a comment block cited for a struct. `public.go:57-75` survived in the table after being fixed in the prose. **Five rounds, six instances, one class.** The rule that would have caught all of them: **read the target line, and if the citation spans a range, read every line of it** — `:53-58` began on a `}`, `:768-770` was two braces, and both were in range. **An in-range citation is not a verified citation.** That sentence now appears in this document's own method notes for the second time in three rounds, which is a fair signal that prose alone is not holding it; the content pass is what holds it.

### What is still not decided, and who owns it

Q2's MVP channel set (`product`) · transport selection (`backend-lead`, R12) · `reminder_tiers` vocabulary (`product` DRI / `architect` acceptor / `backend-lead` implementer) — now **constrained** by the [tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it) rather than merely unconstrained · the `public.invitations` convergence (`database-lead`, R3) · tenant-scoped confidentiality for stored email (`security`, **R11b**) · the `TKT-144`/`TKT-151` re-cuts (`backend-lead`, not this slice) · **and now one new obligation on `product` that did not exist at the start of this round**: any day-anchored tier must state its firing instant, because the requirement is a property of the value and a value with no instant cannot satisfy one. **The ADR stays `draft`; `reviewed` is earned only when both reviewers return plain `ACCEPT` on this folded text.**

## Response to review — round 4 (2026-10-06)

**The two verdicts this fold answers arrived on the same surface and point in opposite directions, and both facts belong in the record.** `security` returned **`ACCEPT`** — plain, unconditional, on the security surface it owns — and **AC8 is satisfied on the ticket's own pass bar**. `backend-lead` returned **`CHANGES-REQUESTED`** with **two** blocking items and four non-blocking observations, and **AC9 stays unchecked** with it. So this fold is **not** the fold that promotes the status line; the status stays `draft` and no agent sets `accepted` (`docs/adr/README.md:12-13`).

**The shape of the round is worth naming before the dispositions, because it is the same shape as round 3 and it is now a measurement rather than an impression.** Both blocking items are in text **this fold's predecessors wrote in response to an earlier review**, and both are **defects of statement, not of architecture** — a normative struct literal the port rejects, and one predicate answered with two dispositions. Neither needs a new ruling, a new owner, or a changed direction. Round 3's standard was *require the property, do not assert it*; round 4's is narrower and is the one both reviewers' findings actually call for: **one sentence, one answer, and let the arithmetic decide.**

### Disposition of every round-5 item

| # | Item | Disposition | Where it is now | What changed, and why this disposition and not the other |
| --- | --- | --- | --- | --- |
| **B5′** | **The rate-limit `CounterKey` literal denies 100 % of notice dispatch.** `:881`'s `CounterKey{Tenant: kid, Target: ""}` leaves `Subject` zero-valued, and an empty `Subject` is a hard error in both landed `Counter` implementations (`cache/counter.go:56-58`, `availability/counter.go:186-188`), which the port's own contract turns into a **deny** (`availability/counter.go:49-51`). `:880` foreclosed the other repair | **ACCEPTED IN FULL — blocking, and the reviewer's own ownership of the error is recorded without softening.** It checked `Window.Name` and `Target` and generalised to the property from two of three fields; that is the exact fallacy [round 3's probe section](#the-internal-consistency-probe-extended-so-it-would-have-caught-all-five) names — "**A probe that greps for the shape of a fix cannot tell a working fix from a stated one**" — committed by the reviewer who kept naming it | Rate-limit rules 1 and 2; the round-2 disposition row for F3 | **All three `CounterKey` fields are now named, and `Subject` is pinned to a per-tenant constant `"notice-dispatch"`.** The port is **not** widened. The bucket is `IdentityHash(kid, "notice-dispatch")` — a *different* bucket from availability's `IdentityHash(kid, userID)` (`counter.go:59`), so the two limiters never share a ceiling. **Per-tenant, not per-`(tenant, subject)`**, because rule 3 is a fairness property about tenants and a per-subject charge would silently change its meaning. The value is pinned here rather than left to the builder, is segment-safe under the charset ADR-028 already applies to `Window.Name`, and is **not** `Target` smuggled into `Subject`. One residual is stated rather than argued away: a collision would require an IdP to issue that literal as a `sub`, and its consequence is confined to one tenant |
| **B6′** | **The tier requirement answers one predicate in two opposite dispositions, six lines apart.** `:423` said *not schedulable / the reconciler refuses / it is not clamped*; `:429` said *clamped to `slot_start − 1s`, its last schedulable moment* — and `:429` then refuted its own clamp, because a window opened at `slot_start − 1s` closes at or after `slot_start` for every `lead ≥ 1s` | **ACCEPTED IN FULL — blocking, and the disposition chosen is REFUSAL.** `security` independently confirmed the contradiction and declined to claim it; it is `backend-lead`'s item and it is recorded as theirs | [The tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it) — requirement block, implementation paragraph, and the "late, never absent" paragraph; R9's owner-table mirror | **The passage now states one disposition, and the arithmetic is what chose it.** `opening = min(<instant>, slot_start − 1s)`, `closing = opening + lead`, `schedulable ⟺ closing < slot_start` — one test, both branches, written as a block a builder can implement. **The `min()` is the OPENING edge; the requirement is about the CLOSING edge.** So when the `min()` fires, the window lands in the refusal branch of its own test, every time — which is the 07:30-booking case, not a corner case. `:435`'s guarantee is then amended at its **true width** and the weakening is named as one: unconditional for every schedulable tier, and for a non-schedulable one **loudly** absent (counted, alerted, the value named in the log) rather than silently absent |
| **N5** | **Three of round 4's own self-audit corrections are recorded as landed and are not in the text at `:741`** — "hold **all five**" after listing six, "**`D` is the `S`**" where this shape has no `S`, and "**both** terminal classes" where D5 has four `TERMINAL` rows | **ADOPTED IN FULL.** Both reviewers reported it independently and **concurred that none leaves a security property open**, because the operative control is the span test rather than the prose summary | [The invariance argument](#why-the-tenant-visible-suppression-space-is-one-dimensional) | **The three edits are applied, and round 3's rows are NOT rewritten.** Finding 5's row says "The text now names the five suppression-relevant values"; finding 7's says "Corrected". Both statements were false when written, and rewriting them would remove the only evidence that the self-audit asserts rather than verifies. They stand as written, and this row is the correction of record. Applied: the five values are named (`d`, `f`, `transient`, `c1`, `c2`) with `pending_gauge` explicitly **excluded and the reason given**; `f` is "the four `TERMINAL` slugs + `transient` + `decrypt-failed` — **six slugs**", stated as the complement of the four `SUPPRESSED` slugs so it can be checked against D5's table; and the paragraph now says **there is no `S` in this shape and the subtraction is undefined**, not zero, with the reason the distinction is worth keeping |
| **N6** | **The tier refusal has no carrier** — D5's vocabulary is closed at ten and a refusal produces no attempt; D9 named five signals and none is a configuration-defect counter; D6's label rule is `kid` + scope only, while the passage asked for the **tier id**, which is not a `template_id` | **ADOPTED IN FULL**, by naming the carrier rather than by leaving the obligation carrier-less. **One clause of this cell is SUPERSEDED in round 6 (`backend-lead` **B7**) and the correction is recorded here rather than by rewriting what the round-5 fold asserted** | [D9's signals](#who-may-read-a-label-the-visibility-rule) — the ruling sentence, one new row in each of the two tables; the tier requirement | **`notification_tier_unschedulable_total` — one counter, `kid` + scope labels only, no `reason` label, operator-only.** It is **outside D5's ten-slug vocabulary and outside the split's domain by construction**, because it counts a refusal and a refusal has no attempt to classify. **The tier id is not a label:** a tier is tenant configuration of tenant-controlled cardinality, which is the enumeration surface D9's own rejected-alternatives row rules out, so the counter is `kid`-only and *which* tier is offending is answered by the reconciler's structured log and the tenant's own `reminder_tiers` value. **This cell's last sentence — "It is evaluated when the reconciler loads the value, not per booking", so one bad value cannot produce a counter proportional to booking volume — is corrected in round 6: the conclusion holds for both classes and the mechanism is now stated, but the load-time premise was true only of an *offset* tier.** For a day-anchored tier the deciding input is the booking's `slot_start`, so no load-time verdict exists; the increment is instead **deduplicated at most once per `(kid, tier)` per reconciliation tick**, which keeps the alert-storm property the sentence was reaching for. Stated once, in [the tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it) |
| **N7** | **The D9 partition, independently re-derived: total, disjoint, 3 + 7** | **ADOPTED as a confirmation and recorded as one.** Nothing to change — that is the point of recording it | The [visibility split](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs) | **`backend-lead` derived it from the tables rather than from my disposition row: 4 `TERMINAL` + 2 `RETRYABLE → FAILED_TERMINAL` + 4 `SUPPRESSED` = 10; tenant-visible 3, operator-only 7; union all ten, intersection ∅.** `security` derived the same split by hand, separately, and additionally confirmed the **must-not-flag and must-flag halves are simultaneously satisfiable**. A partition two reviewers re-derived from the tables and agreed on is stronger evidence than either of their verdicts resting on it |
| **N8** | **The probe description at `:1381` asserts "7 tenant + 7 operator = 10 distinct"; 7 + 7 = 14.** The split is **3 + 7 = 10** | **ADOPTED IN FULL** | The probe table in round 3's response | Corrected to `3 tenant + 7 operator = 10 distinct`, with a note that the **check** was total and only the **description** of what it asserts was wrong — which is N5's class, and the fourth instance of it. `security` reported the same defect independently |

### Confirmations recorded, because a response section that lists only defects makes a converged document indistinguishable from an unexamined one

| Confirmed | Result | By |
| --- | --- | --- |
| **`security`: `ACCEPT`, plain and unconditional.** All five round-3 items closed **on substance**; the guard-(d) break attempt **held** (their chain trips forms 2, 3 and 4, and four separate escapes failed); the D9 invariance is **complete for the tenant-readable span**; **no defect in text written in response to their own findings** — the first round since round 2 where that is true, and they say so rather than leaving it implied | **AC8 satisfied** on the ticket's own pass bar (`TKT-229` AC8). Their one route outside the span — a tenant counting notices out of band, from its own bookings and from the gauge — is recorded by them as an **accepted, bounded residual**, not a request, and this fold does not re-open it | `security`, round 5 |
| **`TKT-144` / `TKT-151` both SURVIVE IN SUBSTANCE — re-cut required; `TKT-151` additionally unbuildable from ADR-030 alone. `TKT-155d`: no re-cut required.** **Fourth consecutive confirmation**, unchanged from rounds 1–3, and the fold re-cut none of them | `TKT-144`'s five in-scope bullets are adopted unchanged and `:48` is D5's governing asymmetry; what dies is its **build surface**, because both the TKT-099 interface (D3 rule 2) and the implementation (R12 — no transport exists) are invalidated. `TKT-151`'s four scope bullets are the right build and every AC is an implementation AC against a sender that does not exist. `rg '"net/smtp"'` returns no matches, so its `:44` AC is already trivially true and stays trivially true **because adopting a transport creates the first SMTP site** — the mechanical check with real content is **exactly one *decrypt* site** (D3 rule 2 (a)). **Phase A discharges none of either ticket's ACs**: it ships no mail to an enrolled subject, so it builds the machinery they wait on | `backend-lead`, round 5 — **the determination is theirs as owner**, and the handoff rows record it with that attribution |
| **D1–D11 implementability, one place per ruling** | **D4 is the only ruling that was blocked, and it is blocked on B6′ alone.** The other ten are buildable as folded — including the ordering question, which is answered: Phase A builds and tests under every attempt terminating `SUPPRESSED{recipient-unresolvable}` or `SUPPRESSED{kill-switch-off}`, `DELIVERED` being unproducible until R12 is *a counter that does not move*, not a build obstacle; the two ordering constraints that **do** bind (R13 before the worker or the reconciler starts; guard (d) as a Phase-B precondition) are both stated | `backend-lead`, round 5, adversarial pass |

### Guard (d) and the D9 span test are byte-identical to `HEAD`, and `security`'s `ACCEPT` rides on both

**This is stated prominently because the acceptor's verdict covers the text as it stood, and the cheapest way to invalidate it would have been to edit either of these two places.**

| Surface | Range | `sha256` before | `sha256` after | Result |
| --- | --- | --- | --- | --- |
| **Guard (d)** — the FAIL enumeration, the two surfaces, the five forms and their scoping, the must-not-flag code, the chain fixture, the frozen-set rule, the Phase-B precondition | `:305-355`, unmoved | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | **identical** |
| **The D9 span test** — "the same guard suite … asserts the invariance — that `c3`, `c4`, `c3+c4`, and `D` are absent from the integer span of the tenant-readable vectors" | `:747` at `HEAD`, `:767` now | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | **identical** |

**Two things this fold did touch inside D9, and why neither re-opens the security surface.** The signal **inventory** gained one row in each of the two tables (`notification_tier_unschedulable_total`, operator-only, N6) and the word "Five" became "Six". That counter contributes **no tenant-readable vector** — it is operator-only, carries no `reason`, and `kid` is a scope label that appears in every series already — so the span test's **input set is unchanged** and its behaviour is unchanged, which is why `:767` above is byte-identical rather than merely still-true. And the invariance paragraph `:761` changed: N5's three corrections make it say **what the span test already enforced**, replacing prose that asserted a weaker claim than the test it summarises. **The operative control is the test; the direction of the edit is toward it.** Both reviewers independently reported that the two places rewritten most in the last fold — guard (d) and this invariance — **held**, and the safest available edit was one that left both alone.
### My own round-5 self-audit — two new defects, both in the descriptive layer, and one of them three rounds old

The last self-audit found eight defects and **three of its own "corrected" rows did not land** (N5). So this pass audited the **descriptive layer around B5′ and B6′ specifically**, reading my own text against the source and against D5's and ADR-028's own tables rather than trusting a pass. Two defects, and the second is the older and the sharper.

1. **The Evidence table still asserted the claim B2′ refuted — for three rounds.** `:1133` read "**Every reminder tier is a pre-booking lead**, which is what makes `slot_start >= now()` a complete scope term for D4's query", citing `ADR-007:721-737` — a citation whose own list contains `morning_of`, the counter-example. **B2′ was fixed in the proof step at `:419` and never in the row beside it.** That is N5's exact shape one page out: a correction applied to prose and not to the table a reader looks last, and it survived three rounds because the proof step reads correctly and the table row is the kind of line nobody re-reads. **Corrected**, with the corrected claim and its correction date, and it is the reason this audit was run against the descriptive layer rather than against the rulings.
2. **The round-2 disposition row still printed a normative literal the port rejects.** F3's "Where it is now" cell carried `CounterKey{Tenant: kid, Target: ""}` — the B5′ defect, in a table, one page from the rule it describes. **Corrected** to the pinned three-field literal with B5′ named, and the same discipline applied: the round-2 *fix* was real, the row describing it was not, and both facts are now in the cell rather than one of them quietly replacing the other.

**What the audit checked and did not find, which is the useful half.** Every other occurrence of `lead`, `clamp`, "not schedulable", `CounterKey`, "five named signals", "the `S`", "both terminal classes" and "hold all five" in the architect's own text was read: the remaining hits are the ones this fold wrote, one quotation of the defect inside round 3's self-audit prose (which quotes "both terminal classes" *as the defect it was*), and the reviewer blocks, which are append-only. **No second stale literal, no second contradicted claim, and nothing in R9's mirror that disagrees with D4** — the mirror is the second place this fold's fixes had to land and it was rewritten in the same pass.

**On the probe, because both reviewers now distrust it and that distrust is correct.** `security` round-5 observation 8 records that the consistency probe is **not a tracked artefact** — `scripts/` holds no probe and `git ls-files` matches none — so a pass count from it is a claim about the world in the same shape as the defect it is used to catch. **That is why none of the four descriptive corrections above is verified by the probe.** Each was verified by reading the edited sentence against the source: the empty-`Subject` rejection against `cache/counter.go:56` and `availability/counter.go:186`, the split against D5's ten rows, the gauge's exclusion against the label sets in the two tables above. **The honest position is unchanged and worth restating: the passes find existence, reading finds agreement, and three of this document's last eight defects were only ever findable by the second.**

### What is still not decided, and who owns it

Q2's MVP channel set (`product`) · transport selection (`backend-lead`, R12) · **`reminder_tiers` values, now including the firing instant of any day-anchored tier** (`product` DRI / `architect` acceptor / `backend-lead` implementer) — constrained by the [tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it), and constrained in **value shape** rather than in schema: `reminder_tiers` is an existing allowlisted `JSONB` key with no reader today (`bookingconfig/allowlist.go:38`), so no §1 migration item arises · the `public.invitations` convergence (`database-lead`, R3) · tenant-scoped confidentiality for stored email (`security`, **R11b**) · the `TKT-144`/`TKT-151` re-cuts (`backend-lead`, not this slice).

**And the status, stated once so nobody has to infer it.** This fold answers `backend-lead`'s two blocking items and adopts N5–N8. **`ACCEPT` from `backend-lead` has not been returned, so the status line stays `draft` and AC9 and AC10 stay unchecked.** `reviewed` is earned only when every summoned reviewer has returned plain `ACCEPT` (`docs/adr/README.md:12`), and `accepted` is the user's act alone — no reviewer and no author may set it (`:13`). **Promoting on a conditional would be the one way to make this document's own central claim false**, so it is not done here.

## Response to review — round 5 (2026-10-06)

**`backend-lead` returned `CHANGES-REQUESTED` for the sixth time with exactly one blocking item and three non-blocking observations, and all six of round 5's items were discharged on the merits rather than argued away. The status line stays `draft`.** `security`'s `ACCEPT` from round 5 stands, plain and unconditional, and `AC8` stays satisfied on the ticket's own pass bar; `backend-lead` has not returned plain `ACCEPT`, so **AC9 and AC10 stay unchecked** and `reviewed` is not earned (`docs/adr/README.md:12`). Nothing in this fold touches the two surfaces that verdict rests on — proof below, digests recomputed from the blobs rather than trusted. Defect counts ran **18 → 13 → 5 → 2 → 1**.

**The shape of this round is a measurement now, not an impression, and it is worth stating because it names where the next defect will be.** B7 sits in the sentence **this fold's predecessor wrote to record the previous round's fix** — N6's carrier, three lines below the test the round before it made single — and it is one predicate answered by two sentences with no precedence, which is B6′′s own class and this ADR's own maxim at [the visibility split](#the-visibility-split-is-a-total-partition-of-d5s-ten-slugs): *a control whose enforcement depends on which of two sentences in the same cell the implementer reads is not a control.* My own round-4 and round-5 self-audits found the same class in the descriptive layer, one of them an Evidence-table row **three rounds stale**. So the descriptive layer is now the measured locus of this document's defects, and this fold's self-audit was run against it rather than against the rulings.

### Disposition of every round-6 item

| # | Item | Disposition | Where it is now | What changed, and why this disposition and not the other two the reviewer offered |
| --- | --- | --- | --- | --- |
| **B7** | **`:445`'s increment frequency is unsatisfiable together with the test at `:436-438` and the counting obligation at `:441`, for the one tier class the section exists for.** `:445` said the check "runs on the tier value, not per booking" and increments "once per load per tier and **never once per booking**"; for a **day-anchored** tier the deciding input is the booking's `slot_start`, so one `morning_of` value is schedulable against a 12:00 booking and not against a 07:30 booking, **no tenant-level verdict exists**, and the stated frequency has no load-time instant to be evaluated. The reviewer named three closures and declined to dictate one | **ACCEPTED IN FULL — blocking. Option (c), the explicit split, and the reviewer's own reasoning for preferring it is adopted: `:445` is *correct* for an offset tier and unsatisfiable for a day-anchored one, so splitting is the truthful reading rather than the convenient one.** Options (a) "state an increment key and its lifetime" and (b) "drop 'never once per booking' and state the bound" were both rejected, and the reason is the same for both: each leaves the sentence asserting that the **check** runs on the tier value, which is false for the class under discussion. Option (c) keeps one predicate and one disposition and separates the two questions the old sentence had merged | [The tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it) — the frequency paragraph, rewritten; D9's signal row `:712`; R9's owner-table mirror `:858`; this fold's N6 disposition row `:1428` | **Where, and how often, are now stated separately and each class gets the answer that is true of it.** *Where*: an **offset** tier's predicate reads `Δ` and `lead` — both configuration — so a **load-time verdict exists**; a **day-anchored** tier's deciding input is the booking's `slot_start`, so there is **no load-time verdict** and the verdict is reached **per booking**. The evaluation site is stated too, because a rate bound over a check that never runs is not a control: **the sweep evaluates the predicate for every CONFIRMED booking inside its own scope term, not only for those whose window has already opened** — which matters because a clamped day-anchored window opens at `slot_start − 1s` and the booking leaves scope at `slot_start`, a **one-second** due-and-in-scope window a coarser sweep would never observe. *How often*: **at most once per `(kid, tier)` per reconciliation tick**, for both classes, deduplicated by an **in-memory set of tier ids scoped to that tick** — a local variable, so no durable dedup row, no column, no §1 migration item, and R9's no-migration argument survives intact. **The bound is a bound:** `unschedulable tiers × ticks × reconciler replicas`, none of which is a function of booking volume, so 100,000 bookings and one bad `morning_of` yield **one** increment per tick per replica. What the counter counts is stated — `(tenant, tier)` pairs per tick, **not** refused bookings, which the reconciler's log already answers — and the alert posture is unchanged (non-zero is an alert). **"never once per booking" is withdrawn by name**, not quietly deleted, with the reason: for a day-anchored tier the check *does* run per booking; what stops the storm is the deduplication, not the absence of a per-booking evaluation |
| **N9** | **`TKT-229`'s own Verification table carries two malformed rows** — `:324` and `:325` each render four cells against a three-cell header, because the command contains an unescaped shell pipe inside an inline code span | **ADOPTED, as a defect recorded and a correcting row appended — the two existing rows are NOT rewritten.** They are pre-existing rows of committed evidence, and the append-only discipline that governs reviewer blocks and decision-log rows governs an evidence row for the same reason: a row that records what a command printed on a given date is a fact about that run, and silently re-rendering it destroys the only record that it was ever malformed | `docs/tickets/TKT-229-notification-subsystem-adr.md` — two correcting rows appended to `## Verification`, plus this fold's decision-log row naming the defect, the reason it is disclosed rather than repaired in place, and the fix (`\|` on the shell pipe) | The reviewer is right that this is a display defect in an evidence table that changes no ruling, and right that the architect's self-audit did not catch it. **The reason the self-audit missed it is the reason N10 names**: the gate's cell-count check is scoped to `## Decision log`, so `## Verification` has no equivalent — the same blind spot that let the `## Audit` row sit malformed until round 5. **Fixes the rendering for every row appended from here; cannot fix the two that exist, and does not pretend to** |
| **N10** | **The doc-integrity gate checks table shape inside `## Decision log` and nowhere else** — D1/D2/D3 are decision-log-scoped, so `## Audit`, `## Verification`, and every other table in the corpus have no equivalent check | **ADOPTED AS A NAMED FOLLOW-UP. Not fixed here, and deliberately: the reviewer classes it `devops-qa`'s scope and is right twice over.** It is not this ADR's blocker, and widening a blocking check across 262 tickets of history needs a **baseline decision** — exactly the adoption problem the gate already solved once with `GATE_ADOPTED_FROM`, and a surface-historical choice that is not the author's to make | This response section, and this fold's `TKT-229` decision-log row — recorded as **follow-up FU-1** below | **FU-1 — extend the gate's escape-aware table-shape check from `## Decision log` to `## Audit` and `## Verification`.** Owner **`devops-qa`**. Needs a baseline decision first, because widening a blocking check surfaces a large HISTORICAL-DISCLOSED set and the trade-off is the gate's own adoption precedent. D2's splitter is already escape-aware and already blocks, so the change is small on a check that is known to work. **N9 is the proof that the gap is real and not theoretical:** two malformed rows survive in `TKT-229` precisely because nothing outside the decision log is measured. **No ticket is cut by this fold** — ticket-cutting and `docs/tickets/README.md` are `PM`'s, and this slice does not own that index; the follow-up is recorded here and in the ticket's decision log so it is greppable and owned rather than an intention |
| **N11** | **A stale locator inside `backend-lead`'s own round-5 block** — it cites "AC9's pass bar (`TKT-229:303`)" where AC9 is at `TKT-229:310` | **NOTED, no action available and none taken.** Reviewer blocks are append-only and byte-untouched, and the reviewer disclosed its own prose rather than editing it — on the same terms this ADR applied to N5 | The reviewer's round-6 block, which corrects it by addition | **Recorded here so it is not mistaken for an unfixed architect defect, and because the instance is instructive**: a bare `path:line` pointer into an **append-only file** drifts every time a dated row is appended above it. That is the same fragility as the Evidence row corrected in round 5, in a different file, and it is why this ADR's own evidence rows cite the **claim** beside a locator rather than treating a bare line number as durable |

### Confirmations recorded, because a response section that lists only defects makes a converged document indistinguishable from an unexamined one

| Confirmed | Result | By |
| --- | --- | --- |
| **`security`: `ACCEPT`, plain, unconditional, settled.** Returned in round 5 on the security surface it owns, and **not re-opened by this fold** — which is the claim that needed evidence rather than assertion | **The two surfaces the verdict rides on are byte-identical**, digests recomputed below from the pre-fold blobs rather than trusted. Nothing in this fold touches a label set: the counter keeps `kid` + scope labels only, no `reason`, operator-only, and contributes **no tenant-readable vector**, so the span test's **input set** is unchanged and it is byte-identical rather than merely still-true. `backend-lead` independently reached the same conclusion in round 6 and said so explicitly | `security`, round 5; survival re-verified and re-asserted by `backend-lead` in round 6 |
| **`TKT-144` / `TKT-151` both SURVIVE IN SUBSTANCE — re-cut required; `TKT-151` additionally unbuildable from ADR-030 alone. `TKT-155d`: no re-cut required.** **Fifth consecutive confirmation**, unchanged from rounds 1–4, and this fold re-cut none of them | `TKT-144`'s five in-scope bullets are adopted unchanged and its `:48` fail-open rejection is D5's governing asymmetry; what dies is its **build surface**, because both the TKT-099 interface (D3 rule 2) and the sender implementation (R12 — no transport exists) are invalidated. `TKT-151`'s four scope bullets are the right build and every AC is an implementation AC against a sender that does not exist. `rg '"net/smtp"'` across all Go sources returns no matches, so its "exactly one send path" AC is trivially true today and stays trivially true **because adopting a transport creates the first SMTP site** — the mechanical check with real content is **exactly one *decrypt* site**. **Phase A discharges none of either ticket's ACs**: it ships no mail to an enrolled subject, so it builds the machinery they wait on | `backend-lead`, round 6 — **the determination is theirs as owner**, re-verified a fifth time against `git diff --stat` **and** `git status --porcelain` on all three files (both empty; re-run in this fold) |
| **`backend-lead` WITHDREW its own B6′ clamp recommendation, on arithmetic it re-derived itself** — and recorded the delivery regression that refusal costs rather than omitting it | **Adopted without softening, because it is the honest accounting.** A clamped window is `[slot_start − 1s, slot_start − 1s + lead)`, so `schedulable ⟺ lead < 1s`, which fails for every `lead ≥ 1s`; a clamp that fires would violate the MUST it exists to satisfy. **The cost of declining it is real and is named in the ADR, not hidden**: under refusal a tenant on a day-anchored tier receives **no** reminder for that tier until `product` changes the value, and `:453` says so — *absent, counted, alerted, named in the reconciler's log, so **loudly** absent rather than silently* — together with the remedy (a one-value change to `reminder_tiers`, owned by `product` under R9) and the fact that no operator action on a notice is required, because no notice was ever produced. `:423` frames refusal as *the only disposition **this ADR states***, not as the only correct one, which is a scope-scoped claim and is accurate. **One residual the reviewer recorded and this fold adopts:** a tenant on a day-anchored tier gets no reminder across the value's whole unschedulable range, and the ADR routes that to `product` rather than bounding it. That is a `product` acceptance-criteria item and R9's owner table is where it belongs | `backend-lead`, round 6 — the withdrawal and the recorded delivery regression are theirs; the fold that adopted them is this one |

### Guard (d) and the D9 span test are byte-identical, and both digests were recomputed rather than trusted

**Stated prominently because the acceptor's verdict covers the text as it stood, and the cheapest way to invalidate it would be to edit either of these two places.** This fold edited `:445`, `:712`, `:858` and `:1428` — every one **in place, at its existing line, with no line added or removed anywhere above the reviewer blocks**, so every `path:line` the nine reviewer blocks cite still resolves to the line it cited.

| Surface | Range | `sha256` before (from the blob) | `sha256` after | Result |
| --- | --- | --- | --- | --- |
| **Guard (d)** — the FAIL enumeration, the two surfaces, the five forms and their scoping, the must-not-flag code, the chain fixture, the frozen-set rule, the Phase-B precondition | `:305-355`, unmoved | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | **identical** |
| **The D9 span test** — "the same guard suite … asserts the invariance — that `c3`, `c4`, `c3+c4`, and `D` are absent from the integer span of the tenant-readable vectors" | `:767`, unmoved; `:747` at `c287b868` | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | **identical** |

The "before" side of the second row was recomputed from `47f33213^` — the **pre-fold blob**, not from a file that has since moved, which is the check that matters and the one both reviewers now insist on. The nine reviewer blocks were hashed whole and compared against `HEAD`: **9 of 9 identical**, line ranges unchanged.

**One thing this fold did touch inside D9, and why it does not move the surface.** The signal inventory's `notification_tier_unschedulable_total` row gained a clause naming the increment frequency and correcting "a tier **value**" to "a tier" — for a day-anchored tier the refused thing is the `(tier, booking)` pair, since `slot_start` is the deciding input. **The row's shape cell is byte-untouched**: `kid` + scope labels only, **no `reason` label**, operator-only. So it contributes **no tenant-readable vector**, the visibility row at `:729` is untouched, and the span test's **input set** is unchanged — which is why `:767` above is byte-identical rather than merely still-true. **The operative control is the test; the direction of every edit in this fold is toward it.**

### My own round-5 self-audit — three new defects, and the second is a self-report that had stopped being true

The last three self-audits each found real defects in the descriptive layer, including an Evidence-table row **three rounds stale**, so this pass audited the descriptive layer around B7 specifically — reading my own text against the source and against the two passages it describes, rather than trusting a pass. **Three defects, and the third is in this ticket rather than in the ADR.**

1. **R9's owner-table mirror carried the refuted premise, and the reviewer's mirror check did not cover it.** `:858` read "**it is a constraint on the *value*, evaluated once when the reconciler loads `reminder_tiers`**" — the load-time premise, verbatim, in the mirror. `backend-lead` round 6 compared the mirror against D4 on the MUST, the `min()`/`closing` formula, the single refusal and the `lead ≥ 1s` refutation, and reported they agree; **they do, and the agreement is why the defect survived** — a reviewer checking four things and finding four agreements is not looking for a fifth. **Corrected** to state that the check runs where the deciding input lives, keeping the clause's real purpose (the no-§1-migration argument, which is about the *value shape* in an existing allowlisted `JSONB` key and is untouched by where the check runs). This is the **fourth instance** in this document of a descriptive-layer claim the text does not carry, and the **second** found in a mirror rather than in a ruling.
2. **The citation-sweep disclosure had gone stale, and — worse — it asserted a discipline the folds had stopped following.** `:1191-1193` still reported the **round-3** measurements (prose 353/195, whole file 714/288, "**all six** append-only reviewer blocks", 124 headings / 148 links) against a file that now carries **nine** reviewer blocks and 4,455 lines, and `:1195` asserted "**All three are re-run after every edit rather than restated from a remembered number**" — a claim that stopped being true at round 4 and was never noticed, because a self-report about verification is the one figure in this document that nobody re-reads. **This is N5's and `:1133`'s class exactly, aimed at the disclosure that exists to catch them.** Re-run and restated this pass, and the *method* is now recorded so the next reader can reproduce the numbers instead of trusting them.

3. **This ticket's own `## Audit` table still said both reviewers were `_(pending)_` — five and two rounds stale respectively, and neither reviewer has ever been pending.** `TKT-229:292` and `:293` read `_(pending)_` while `backend-lead` had returned **six** verdicts and `security` had returned five, the last of them a plain `ACCEPT` that satisfies AC8's pass bar. The defect is the same shape as findings 1 and 2 and it is the **third instance of the pattern the reviewers keep naming**: nothing in the review loop reads the *ticket* once a verdict is recorded in the *ADR*, so the two artefacts drifted apart silently and the gate cannot see it — an Audit row is outside D2's scope, which is **N10's own gap, discovered from the other end**. **Corrected in place**, and the correction carries its reasoning rather than a bare edit: **a `_(pending)_` placeholder is a live status statement, not a historical record**, so it is the one kind of row that *must* be rewritten when it becomes false — the opposite of a decision-log row, which records what was known on a date and must never be re-rendered. That distinction is the reason N9's rows were appended rather than repaired and these two were edited, and stating it is the point: **the same table shape carries two opposite disciplines depending on what the row asserts**, which is precisely why a blanket rule ("never rewrite ticket rows") would have been wrong here. **No AC box is ticked by this slice** — QA and the closer own AC verdicts, and the rows record verdicts, not ACs.

**What the audit checked and did not find, which is the useful half.** Every occurrence of `once per load`, `per booking`, `never once per booking`, `loads the value`, `configuration defect`, `configuration refusal`, `six named signals`, `the \`S\``, `both terminal classes` and `CounterKey` in the architect's own text was read. The remaining hits are the fold's own new text, the withdrawn clauses quoted by name inside `:445` and `:1428` as the defects they are, and the reviewer blocks, which are append-only. **No second stale literal, no second contradicted claim, and nothing in R9's mirror that now disagrees with D4** — the mirror was rewritten in the same pass that fixed B7, which is the second time in two rounds that the mirror has been the place a fix failed to land.

**On the probe, because both reviewers now distrust it and that distrust is correct.** `security` round-5 observation 8 records that the consistency probe is **not a tracked artefact** — `scripts/` holds no probe and `git ls-files` matches none — so a pass count from it is a claim about the world in the same shape as the defect it is used to catch. **That is why none of the descriptive corrections in this fold is verified by the probe.** Each was verified by reading the edited sentence against the source: the offset predicate against `lead < Δ`, the day-anchored one against the reviewer's own 12:00/07:30 pair, the due-window width against `:423`'s definition of *due* and `:416`'s scope term, and the bound against `:459`'s per-tenant tick. **The honest position is unchanged and worth restating: the passes find existence, reading finds agreement, and four of this document's last ten defects were only ever findable by the second.**

### What is still not decided, and who owns it

Q2's MVP channel set (`product`) · transport selection (`backend-lead`, R12) · **`reminder_tiers` values, now including the firing instant of any day-anchored tier** (`product` DRI / `architect` acceptor / `backend-lead` implementer) — constrained by the [tier due-window requirement](#the-tier-due-window-requirement-r9-mirrors-it), and constrained in **value shape** rather than in schema: `reminder_tiers` is an existing allowlisted `JSONB` key with no reader today (`bookingconfig/allowlist.go:38`), so no §1 migration item arises · the reconciler's **tick cadence and replica count** (a deployment value; B7's bound is independence from booking volume and holds for any value of either) · the `public.invitations` convergence (`database-lead`, R3) · tenant-scoped confidentiality for stored email (`security`, **R11b**) · the `TKT-144`/`TKT-151` re-cuts (`backend-lead`, not this slice) · **FU-1** (gate table-shape coverage, `devops-qa`).

**And the status, stated once so nobody has to infer it.** This fold answers `backend-lead`'s one blocking item, adopts N9 and N10, and records N11. **`ACCEPT` from `backend-lead` has not been returned, so the status line stays `draft` and AC9 and AC10 stay unchecked.** `reviewed` is earned only when every summoned reviewer has returned plain `ACCEPT` (`docs/adr/README.md:12`), and `accepted` is the user's act alone — no reviewer and no author may set it (`:13`). **Promoting on a conditional would be the one way to make this document's own central claim false**, so it is not done here.
## Review verdicts

Append-only. No line above this heading was read-and-rewritten by any reviewer; each block is
appended, and no earlier row is reformatted, reordered, or deleted. A reviewer block records the
**reviewer's** verdict and never the author's, and no reviewer flips the status line — per
`docs/adr/README.md:12-13`, `accepted` is user-only and `reviewed` is earned only after every
summoned reviewer returns plain `ACCEPT`.

### backend-lead — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `backend-lead` (buildability against the live surface). Not the author
  (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06T00:13:02+08:00`, the exact system clock at the moment of writing. The
  delegation brief's template placeholder read `2026-10-05`; the clock read `2026-10-06`, and
  `AGENTS.md` forbids backdating a log stamp, so the clock wins. This block crossed local
  midnight, so per `AGENTS.md` it is recorded under the date it completes.
- **Verdict:** **`backend-lead: CHANGES-REQUESTED`** — 9 numbered items, B1–B9 below, plus 4
  non-blocking observations N1–N4. **No condition overturns D2, D6, D8, D10, or D11**, and none
  requires a change of direction; B1, B2, B3 and B5 are defects of *implementability* inside
  rulings I otherwise uphold, and B4 is a missing precondition the design must name rather than
  leave to the builder. **This review does not flip the status line** — the ADR stays `draft`.
- **Scope of verification:** read directly — `apps/core/internal/booking/{saga.go,cancel.go,service.go,authz.go,audit_seam.go,workflow.go,timer_test.go,audit_adapter.go,bun_store.go}`,
  `apps/core/internal/journey/{service.go,email.go}`, `apps/core/internal/models/{tenant.go,tenant_identity.go,membership.go,public.go,doc.go,pending_admin_invite.go,models_test.go}`,
  `apps/core/internal/db/{setters.go,rls.go,db_test.go}`, `apps/core/internal/audit/relay/{stream.go,nats.go}`,
  `apps/core/cmd/{core/serve.go,audit-relay/main.go}`, `apps/core/migrations/{000003,000011,000013,000025,000026}`,
  `apps/core/go.mod`, ADR-002/007/017/025/028, `TKT-099`, `TKT-144`, `TKT-151`, `TKT-155d`, `TKT-188{,b}`, `TKT-216`,
  `docs/architecture/migration-policy.md`. No Go source, no migration, no ticket other than
  `TKT-229`, and no status line was modified by this review.
- **Evidence run (read-only):** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" --include='*.go' apps/core` → exactly 4 hits
  (`booking/timer_test.go:113,117`; `booking/workflow.go:76-78`, a doc comment) — the meta-fact holds.
  `wc -l apps/core/cmd/core/serve.go` → 12. `rg -n 'smtp\|mail\|gomail\|sendgrid\|ses\|postmark' apps/core/go.mod` and the same
  across every `go.mod` → **no matches**; `rg -n '"net/smtp"'` → **no matches**. `node scripts/gate-doc-integrity.mjs` →
  `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`.
  An independent sweep of this ADR's backticked `path:line` citations (120 distinct, 78 resolving
  with the cited lines in range, 0 out of range, 42 basename-shorthand forms resolved by hand) found
  **one citation that does not resolve at all** — see N1.

#### What I checked and confirmed

Recorded so the next reviewer does not re-derive it. Each line is a claim the ADR makes that I
re-derived from source and found correct.

1. **The meta-fact is true, and the ADR states it first.** Exactly four `worker.New` /
   `RegisterWorkflow` / `RegisterActivity` hits, all in `timer_test.go` or a comment;
   `apps/core/cmd/core/serve.go` is 12 lines. D11's "assumes nothing runs" is the right posture and
   its two consequences (land-and-run-together; timer/e2e evidence stays backend-gated on
   `TKT-155d:74`'s own disposition, which I re-read at `TKT-155d:74` and which says exactly that) are correct.
2. **All six emission sites are where the ADR says, and each really emits.**
   `saga.go:488-501` (Timer-B, `HELD → EXPIRED`, `ReasonHoldExpiry`, carries `Refunded`),
   `saga.go:1130-1142` (Timer-A, `PENDING → EXPIRED`, `ReasonPendingExpiry`, `Refunded` deliberately false),
   `saga.go:1301-1312` (compensation, `PENDING → CANCELLED`, `ReasonSlotLost`),
   `cancel.go:203-217` (`cancelFromPending`, `ReasonCancelByConsumer`),
   `cancel.go:285-298` (`cancelFromHeld`, `ReasonConsumerCancel`, `Refunded`/`RefundID` carried),
   `service.go:848-861` (provider confirm/reject via `transitionEventID`). Every one is
   `s.emit(...)` / `s.emitLifecycle(...)` immediately after the state write, and every one is
   guarded by a terminal CAS — which is what makes B2 latent rather than live, and it is a property
   of the store, not a contract the notification layer may rely on.
3. **D1's "key off the saga's emission sites, never off audit rows" is CORRECT, and the evidence is
   stronger than the ADR states.** `audit_seam.go:66-77` resolves verbatim and names both unmapped
   edges; the seam is *called* at `cancel.go:196-202` and `cancel.go:278-284` and the miss is refused
   and alerted (`alertAuditSeamUnmapped = "audit-seam-unmapped"`, `audit_seam.go:247-249`), never
   guessed into a neighbouring row. So a paid cancellation really does emit an event and no audit
   record, and **a notification for it is not lost** — the trigger exists and the design binds to it.
   I also confirmed the seam's refusal does not abort the transition (`auditAlert` is nil-safe,
   `audit_seam.go:606-608`; "the transition already happened"), which is the precondition D5's
   fail-open-at-the-domain ruling depends on.
4. **Every `stream.go` citation the architect corrected is now exact**, and I re-derived them
   independently: `:11` `StreamName = "AUDIT"`, `:15` `StreamSubjects = []string{"audit.>"}`,
   `:24-26` the 7-day default, `:32` `MaxAge`, `:33` `MaxBytes`, `:35` `Discard: nats.DiscardOld`,
   `:36` `Duplicates: 2 * time.Minute`, `:43` `func EnsureStream`, and `nats.go:95` /
   `nats.go:102` the only two subject roots. D7's item-by-item table is accurate on every row I
   checked, and `MaxAge: 7d + DiscardOld` really would purge a notice pending across a weekend and
   silently drop the oldest under pressure — the argument for a separate stream is sound.
5. **D4's decision not to overturn Timer-A/Timer-B is right, and its characterisation of
   `TKT-188b:93` is verbatim-accurate.** I re-read `TKT-188b:93`: "the Temporal-vs-NATS timer-home
   ruling is outstanding, so §3's design (Temporal) governs **until an architect rules**". Landing on
   Temporal was an explicitly conditional act, and `TKT-188:40` repeats the same condition.
   `ADR-002:18` does reserve Temporal for "Saga with compensation" and `ADR-002:22` does put
   "reminder pings, slot-hold expiry, retry backoff" on JetStream, so the contradiction P1 names is
   real and not a compatible reading.
6. **The level-triggered argument is sound, and it does not smuggle in a query the schema cannot
   support** — with one reservation recorded as N3. "CONFIRMED bookings with a due tier and no
   dispatch row for `(booking, template)`" needs exactly three things and all three exist:
   `bookings.status` (`models/tenant.go:97`), `bookings.slot_start` (`:101`), and
   `org_booking_policies` carrying `reminder_tiers` (`models/tenant.go:228`; the writable-set entry
   is `bookingconfig/allowlist.go:38`, `config.go:63` — both resolve and say what the ADR claims).
   `reminder_tiers` genuinely has **zero readers** outside its own allowlist test, so D11's R9
   upgrade from "reserved" to "writable, allowlisted, ignored" is correct, and the DRI assignment
   is the right call. The *shape* of the tiers is the only thing undecided, and naming
   `product` DRI / `architect` acceptor / `backend-lead` implementer is proportionate.
7. **D8's isolation ruling is expressible as a Bun model + `EnsureTenantSchema`, and the
   `tenant_id`-column prohibition is real and test-enforced** — `TenantModels()` at
   `models/tenant.go:214-235`, `SchemaName` at `:244-249`, `TestTenantTableHasNoTenantIDColumn`
   scans every tenant model. The three sources D8 cites (`models/doc.go:5-9`, `:244-249`, the test)
   all resolve and all say what it claims. D8 is also right that `public.invitations` is a
   migration-era artifact (`000003:275` column + `tenant_id`; `000011:94-95` retrofitted RLS) while
   `tenant_template.invitations` deliberately has no policy because "the schema IS the boundary"
   (`000025:15-16`, `:117`). **The handoff to `database-lead` is legitimate, not a dodge:** the ADR
   applies its rule to *its own* table and `models/tenant_identity.go:166` records that nothing
   populates `TenantInvitation` at all ("No code populates this table yet — model + table only"), so
   there is no runtime behaviour on the tenant-scoped side to converge against. Deciding
   `public.invitations`'s migration inside a notification ADR would be another owner's question.
   **But** B3 is the cost of that choice and the ADR has not stated it.
8. **D5's rejection of both landed postures is fair, and its sharpest point is the right one.**
   `SilentEmailSender.Send` returns `nil` unconditionally (`email.go:83`) and `NewNoopEmailSenderFromEnv`
   selects it under the prod profile (`email.go:92`) — so landed prod is fail-open **and**
   unobservable, which is stronger than "stderr only" and is the correct reason not to inherit it.
   `EventPending` really is an in-memory outcome field (`booking/service.go:569`, documented
   `:548-550`) fed by `emit` (`saga.go:1189-1199`, `event-sink-unavailable` at `:1191`,
   `event-sink-failed` at `:1195`), so "alerts are not state" is correct.
9. **Replacing the saga's `EventPending` contract would break landed work — and the ADR does not
   propose replacing it.** D5's ruling table says the domain posture "is upheld" and D7 names
   `EventPending` as the detector for the bounded crash window, so the field survives; it flows into
   the Temporal activity results (`workflow.go:190,509,578`) and is pinned by five references in
   `saga_test.go`. The one phrase that reads the other way is D5's table cell "**Adopted as the shape,
   extended**", which is ambiguous — that is N4, and it is the only place where the ADR's text could
   be misread as a contract change to `TKT-188b`/`188c`/`188d` or `booking/timer_test.go`.
10. **ADR-030 does reverse `TKT-099:52`, and the reversal is justified by evidence, not convenience.**
    `TKT-099:52` chose `Send(ctx, to, subject, body string) error` for a stated reason — "keeps the
    interface channel-generic … an invite-specific param would special-case the seam to its first
    caller" — and its rejected alternative was `Send(…, inviteURL)`, rejected as "bakes invite
    semantics into a generic seam". A `template_id` is not invite semantics, and `TKT-151:23`'s
    "unknown template → refuse" cannot be expressed without one. The reversal is correct.
11. **D7's "what must be built" is honestly stated but not costed.** `cmd/audit-relay/main.go` is the
    whole precedent: a separate cobra binary whose `runRelay` (`:76`) calls
    `relay.EnsureStream(js, relay.StreamConfig(relay.StreamName, 0))` (`:99`). A `notify.` root means
    a parallel stream config, a publisher behind ADR-009's outbox chain, a durable pull consumer with
    explicit ack, a worker runtime, and a new set of ACLs/dashboards. The ADR names all of these as
    consequences but rules on none of the mechanics — which is B9.

#### Blocking items

**B1 — D3's recipient resolution is not resolvable inside tenant scope; the design's central
"one boundary" claim rests on a premise the schema contradicts.**
D3 rule 2 (`ADR-030:159`) requires the resolver to "resolve `encrypted_email` *inside the tenant
scope*". No tenant-scoped table has an `encrypted_email` column:

| Table | Schema | Columns relevant here | Source |
| --- | --- | --- | --- |
| `consumers` | `tenant_{tid}` | `ID`, `DisplayName`, `Status`, timestamps — **no email, no `sub`, no link to `users`** | `apps/core/internal/models/tenant.go:162-170` |
| `users` (`TenantUser`) | `tenant_{tid}` | `ID`, `DisplayName`, `WrappedCRK`, timestamps — **no `encrypted_email`, no `sub`** | `apps/core/internal/models/tenant_identity.go:113-121` |
| `ident` (`TenantIdent`) | `tenant_{tid}` | the only tenant-scoped `sub` (PK `sub`) — and "**No code populates this table yet**" | `apps/core/internal/models/tenant_identity.go:128-136`, `:124-127` |
| `bookings` | `tenant_{tid}` | `ConsumerID`, `CreatedBy` (a tenant-local `sub`), **no email** | `apps/core/internal/models/tenant.go:89-108`; `booking/authz.go:45-47` |
| `users` (`public.User`) | **`public`** | `EncryptedEmail` — the column the design actually needs | `apps/core/internal/models/membership.go:97` |

So the reachable chain is `bookings.created_by` (a tenant-local `sub`, `booking/authz.go:45-47`
"UserID is the tenant-local opaque sub: the audit actor id, never a global-sub join") →
`public.opaque_records.sub` → `public.users.encrypted_email` — i.e. a **platform-global read**, not a
tenant-schema read. Two consequences the ADR does not draw:

- The premise "inside the tenant scope" is false, and it is load-bearing: it is what lets D3 say the
  worker "is not a second boundary". The design's real shape is a `public.*` read authorised by RLS
  under `set_config('app.current_tenant', …)` (`apps/core/internal/db/rls.go:91`) performed *inside* the
  same `SET LOCAL search_path` transaction (`apps/core/internal/db/setters.go:25-34,88`;
  `apps/core/internal/booking/bun_store.go:294-305`). That is implementable, and it is defensible, but
  it is a different claim than D3 makes and D3 rule 4 ("a tenant-boundary violation aborts") has no
  defined posture for a hop the design *requires*.
- Worse, `booking/authz.go:45-47` establishes `UserID` as a **tenant-local** `sub`, while
  `public.users` has **no `sub` column at all** and `authz/tenant_identity_bun.go:83` records that a
  tenant-local `sub` is a *fresh* per-tenant subject. `(tenant, sub) → public.users.id` is therefore a
  cross-tenant join of exactly the kind `ADR-025` exists to refuse — which is the join D3's
  "Recipient identity semantics" section asserts it is avoiding.

**Required:** D3 must (a) name the schema and column the booking recipient's `encrypted_email` is read
from and state that the read is a `public.*` read authorised by RLS under `app.current_tenant` within
the tenant-scoped transaction, not a tenant-schema read; (b) rule whether that public read is
compatible with D3 rule 4, explicitly; and (c) state the dependency if no tenant-scoped PII column
exists yet — `saga.go:527-528` already records the honest answer ("Phase-0 PII column names are TBD
and owned by the TKT-125 Phase-0 builder"), and P4's own "no PII field" citation is that same line, so
the gate is already in the corpus and simply has to be named as a gate on D3.

**B2 — D1's identity tuple is not injective over triggers, and it misreads `EventID`; D4 also states
a second, incompatible identity in the same ADR.**
The producer's own comment says the opposite of D1's claim.
`apps/core/internal/booking/service.go:618-623`: "`booking:{id}:{state}`. Derived from the reached
state, so the two paths that can end a booking the same way (an expiry from PENDING and from HELD, a
cancellation by a consumer and by the soft-lock compensation) **converge on ONE id per (booking,
terminal state) instead of inventing a second key per trigger**." `saga.go:74-76` says it in prose:
"EventBookingExpired is emitted by BOTH expiry paths. The two are distinguishable by `Expiry.Reason`
and by whether a refund rode along, **never by the event name**." Concretely:

- `BookingExpiredEventID` (`saga.go:1149-1151`) is called from **two** sites — `saga.go:489` (Timer-B,
  `hold-expiry`, refunded) and `saga.go:1131` (Timer-A, `pending-expiry`, not refunded).
- `BookingCancelledEventID` (`saga.go:1154-1156`) is called from **three** sites — `saga.go:1302`
  (compensation, `slot-lost`), `cancel.go:204` (`cancelFromPending`, `cancel-by-consumer`), and
  `cancel.go:286` (`cancelFromHeld`, `consumer-cancel`).

D1 (`ADR-030:86`) asserts the inverse: "the event id is already the idempotency key the producer
minted, and reusing it is what makes replay a no-op instead of a duplicate mail". It is a **replay**
key, not a **trigger** key. Under `(TenantScope, TriggerEventID, Channel, TemplateID)`, distinct
triggers collapse whenever they resolve to the same `template_id` — and "booking cancelled" is
exactly the template two of those three would share. No notice is lost *today* only because the
store's terminal CAS makes exactly one of a converging pair transition (`saga.go:1176-1182`,
`audit_seam.go:57-59`), which is a property of the store and not a contract the notification layer
may depend on. `Reason` (`saga.go:88-90`) is the discriminator the producer already publishes, and
D7 already puts `Reason` on the wire (`ADR-030:313`).

Separately, D4 (`ADR-030:207`) declares the reminder identity `(TenantScope, booking_id,
template_id)` — a **different tuple** — and a reminder has no `TriggerEventID` at all, because it has
no `BookingEvent`. So D1's Trigger row (`ADR-030:81`, "one of the saga's six `BookingEvent` emission
sites") is contradicted by D4's level-triggered reminder, D4's reconciliation dedups on
`(booking, template)` while D1 dedups on `TriggerEventID`, and one ADR specifies two identities for
one table.

**Required:** collapse to **one** identity expressed as a closed union — e.g.
`(TenantScope, TriggerRef, Channel, TemplateID)` with
`TriggerRef ∈ {booking:{id}:expired, booking:{id}:cancelled, booking:{id}:confirmed, booking:{id}:released, reminder:{booking_id}}`
— and carry `Reason` in the key (or as the discriminator column on the intent row). Extend D1's Trigger
row to name the reminder query as a seventh trigger that is *not* an emission site, and delete or
derive D4's competing tuple.

**B3 — D8's schema-scoped ruling has an unmaterialized-table failure mode that D5 turns into a
deploy-time alert storm and D4's reconciliation silently cannot cover.**
`EnsureTenantSchema` creates each `TenantModels()` member with `CREATE TABLE IF NOT EXISTS`
(`apps/core/internal/models/tenant.go:399-407`), and its only non-test callers are **tenant birth**:
`apps/core/internal/provision/provisioner.go:503` and `apps/core/internal/seed/store.go:151`. There is
no path that re-converges an already-materialized schema. `docs/architecture/migration-policy.md` §1
says so outright: "Tenant tables are materialized via `EnsureTenantSchema`, never via iterating
AutoMigrate across tenants … per-tenant tables are created **on demand**." `TKT-216` is exactly this
drift class, still `open`, owner `database-lead`.

So a new notice table lands only in tenants provisioned *after* the model. For every pre-existing
tenant: the dispatch-record write inside the tenant transaction fails with
`relation "…" does not exist`; D5 classifies a deterministic defect as **terminal and alerting** —
so the first deploy produces one alert per pre-existing tenant, which is precisely the alert storm D5
says terminal classes exist to avoid — and D4's reconciliation query, the design's stated correctness
mechanism, throws against the same schema and therefore **stops covering that tenant without
reporting anything**. D11's "must be landed and *running* together" is necessary but not sufficient:
running together on an unmaterialized schema is still broken.

**Required:** add the materialization precondition to D8/D11 — enumerate existing tenant schemas and
run `EnsureTenantSchema` for each **before** the worker or the reconciliation job starts — and name it
as a precondition of D4's "late, never absent" guarantee, or that guarantee is false for precisely the
tenants that predate the table. If the ADR prefers not to own it, name `database-lead`'s TKT-216 as the
blocking dependency rather than leaving it unreferenced; it is currently unreferenced.

**B4 — D5 rules a delivery state machine whose producer does not exist: there is no mail transport
anywhere in this repository, and the ADR explicitly declines to select one.**
`rg` over `apps/core/go.mod` and over every `go.mod` in the tree for `smtp|mail|gomail|sendgrid|ses|postmark`
→ **no matches**. `rg '"net/smtp"'` across all Go sources → **no matches**. The only two
implementors are `NoopEmailSender` (`email.go:68`, writes to stdout) and `SilentEmailSender`
(`email.go:83`, returns `nil`). The ADR's own Context table records "Second SMTP site: **none**" —
and then D5 defines `DELIVERED` / `FAILED` / `FAILED_TERMINAL` / `SUPPRESSED`, D9 defines five
counters keyed on `outcome`, and D7 defines a delivery leg, all over a sender that does not exist.
`TKT-229`'s own decision log excludes vendors and SMTP providers ("a pin is an ADR decision, a
vendor is an adoption decision with a license check"), so the ADR rules the *semantics* of a delivery
it does not select and does not say the selection is missing.

**Required:** state plainly that `DELIVERED` has no producer until a delivery transport is adopted,
and record the transport selection as a named precondition with an owner — the same way
`CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` is already recorded as a precondition at `ADR-030:484,515`. This
is the finding that decides the two tickets I own (see the per-ticket determination below): both are
scoped to building "the one sanctioned sender implementation", which does not exist.

**B5 — D3 rule 2's "return type is the transport, not a string" cannot be reached through the
interface the ADR widens, and the decrypt helper is not reachable by a worker at all.**
`apps/core/internal/journey/service.go:135-154` is `func (s *Service) decryptEmail(ctx, ciphertext
string) (string, error)` — an **unexported method on `*journey.Service` returning a `string`**, which
is the precise shape D3 rule 2 forbids. It reads no `Service` field except the test override
(`:126`), so the obstacle is not state, it is **reachability**: a worker in another package cannot
call it, and the ADR names no extraction (export a package-level resolver, or move the boundary into
a shared package). Two costs the ADR does not carry: `openbao.NewTransitClient` is constructed from
`os.Getenv` **on every call** (`:139-145`), so a per-notice call site builds a TLS client per notice;
and the SMTP boundary's own parameter **is a plaintext string** — `Send(ctx, to, subject, body string)`
(`email.go:53-54`), with `decrypted` bound to a named local at `service.go:763` and handed across the
interface at `:767`. So the landed invitation path does **not** have the shape D3 attributes to it at
`ADR-030:144` ("satisfies that invariant exactly as the invitation path already does at
`journey/service.go:767`"): a plaintext address lives in a caller frame and crosses an interface
boundary as a `string`. The ADR's widening motivation lists "no recipient object" (`ADR-030:48`), but
its Consequences describe the widening only as "a breaking change to both implementors and to the one
call site" (`:511`) — it never makes **"`EmailSender` no longer accepts a plaintext address"**
normative, which is the single change D3 rules 1 and 2 require.

**Required:** make the opaque-recipient change normative — the widened port takes a recipient handle,
never a `string` address — name where the decrypt+resolve function lives and who calls it, and drop
`service.go:767` as the precedent for the shape (it is the precedent for the *presence* of a boundary,
not for its discipline).

**B6 — the tenant-scope mechanism a worker must use is never named.** D3 says resolution happens
"inside the tenant scope" without saying how. The only sanctioned mechanism is per-transaction:
`SET LOCAL search_path` as the **first** statement (`apps/core/internal/db/setters.go:25-34,88`;
the ordering is contract-tested at `apps/core/internal/db/db_test.go:57`) plus
`set_config('app.current_tenant', …)` (`apps/core/internal/db/rls.go:91`). Because it is `SET LOCAL`,
the intent write, the resolution read and the attempt write **cannot share one transaction** — which
D1's at-least-once model requires them not to, and which therefore needs to be stated rather than
rediscovered. Small, but the build ticket cannot guess it.

**B7 — `EmailSender`'s package placement is left silently unreversed, and its stated condition has
now been met.** `TKT-099:51` co-located the seam in `internal/journey/email.go` over a new
`internal/notify` package — "premature abstraction — one interface, one impl, one caller" — and named
the extraction trigger itself: "If T4/B1/SMS follow-ups add more senders, extracting a package then is
cheap." The condition is met: six emission sites, a second decrypt site, and a worker. ADR-030 widens
the interface and adds the worker and **never mentions placement**, so `TKT-099:51` survives on
reasoning that no longer holds, and the build ticket inherits a re-litigation it should not have.
(For contrast: the ADR's reversal of `TKT-099:52` **is** justified by evidence and I confirm it —
see item 10 above. The silence is the defect, not the reversal.)

**B8 — D7's transport "delivery guarantees" are incomplete in the one parameter that matters most.**
D7 itemises five `AUDIT` parameters as wrong for a notice (`:305-309`) and then, at `:315`, states the
new stream's guarantees without naming **replicas**. `stream.go:37` is `Replicas: 1, // single replica
for dev; 3 for prod`. A notice queue whose prod replica count is unstated has not had its
durability decided, and this is the parameter that decides whether a notice survives a node loss —
a strictly bigger question than the 2-minute dedup window the ADR does address.

**B9 — the worker's runtime is unnamed, and every item D7 hands to `devops-lead` is scoped on it.**
D7 creates a stream, a subject root, a publisher, and a durable consumer; D11 asserts "the
notification worker" exists; nothing says **where it runs**. The repo's only precedent is a separate
cobra binary — `apps/core/cmd/audit-relay/main.go:26` (`main`), `:76` (`runRelay`), `:99`
(`EnsureStream`) — against a `cmd/core/serve.go` that is 12 lines of `server.Run`. A new subject root
means new ACLs, new dashboards, new retention, and a deployment unit; the ADR names the consequences
(`:518`) without naming the process.

#### Non-blocking observations

**N1 — citation failure.** `cmd/core/serve.go`, cited three times in this ADR (`:60`, `:206`, `:434`)
and three times in `TKT-229` (`:119`, `:231`, `:240`), **does not resolve**. There is no `cmd/`
directory at the repository root; the file is `apps/core/cmd/core/serve.go` (and it is 12 lines, so
the *claim* is true). The citation carries no `:line`, which is why the mechanical sweep reported at
`TKT-229:362-370` — which tested "resolves to existing files with the cited line in range" — missed
it. This is on D11's headline meta-fact, and it is the same defect class AC7 exists to catch, so it is
recorded rather than quietly fixed. `TKT-229:370` should say the sweep tested `path:line` forms only.

**N2 — quote fidelity on the invariant the whole design rests on.** `ADR-030:144` and `:148` render
`apps/core/internal/journey/service.go:129-130` in quotation marks as "decrypt only at the SMTP
boundary, never cache or log". The source reads "resolves ciphertext through the L3 `pii-email`
Transit key at the SMTP boundary only. Plaintext is never cached or logged." — the word *decrypt* is on
`:128`, not on either cited line. The sense is faithful; the quotation is not. Since D3's entire
argument is that this sentence defines the boundary, it should be verbatim or marked a paraphrase.

**N3 — D4's reconciliation query and the missing index.** The query is well-founded (confirmed above),
but it runs **per tenant** inside a tenant-scoped transaction, so its cost is "per tenant per tick",
not one global scan, and it inherits B3's unmaterialized-schema failure. The ADR already records the
missing `bookings` index as a cost (`ADR-028` D8's residual; `models/tenant.go:89-108` declares no
index on `Booking`), and I confirm the residual is real. Worth stating the per-tenant shape, because
"the query is bounded by the tenant's own CONFIRMED bookings" reads like a reassurance about a single
statement rather than about N schemas.

**N4 — one ambiguous phrase, and it is the only place `TKT-188b`/`188c`/`188d` or
`booking/timer_test.go` could be affected.** D5's reconciling table (`:247`) says the saga posture is
"**Adopted as the shape, extended.**", while D5's ruling table (`:236`) and D7 (`:317`) both say
`EventPending` is **upheld** as the crash-window detector. `EventPending` is an exported field on the
API-facing `TransitionOutcome` (`booking/service.go:569`, documented `:548-550`), carried through the
Temporal activity results (`booking/workflow.go:190,509,578`), and pinned by five references in
`saga_test.go`. My reading is that no contract change is intended and none is needed — but one
sentence saying "the saga's `EventPending` contract is unchanged" removes the ambiguity, and until it
exists a builder could read "extended" as licence to reshape a field that five ticket scopes depend on.

#### What is missing that a backend lead must catch — answer to the standing question

Beyond B1–B9: **backpressure and queue bounds are unbounded** (D5 says "bounded retry" without
naming a bound, a queue depth, or a per-tenant rate; D7 sets no `MaxMsgs`/`MaxAge` numbers and hands
them to `devops-lead` as configuration — acceptable only if the *retry horizon* they must exceed is
stated somewhere, and it is not). **Rate limiting is absent entirely**, which matters more than usual
here: a per-tenant notice volume is tenant-controlled input, and the repo already has a rate-limit
architecture (`ADR-028`) with a `Counter` port and a documented `key_grammar`, so a notice fan-out that
can be driven by tenant write volume belongs in that vocabulary rather than outside it. **Idempotency**
is answered by D1's identity, which B2 shows needs rewriting, so it is not yet settled. And the
**existing call site** at `journey/service.go:767` is affected by the widening in a way the ADR does
not spell out: it is the invitation path, whose documented constraint D5 itself keeps ("no idempotency
outcome is stored yet", `journey/service.go:739-743`), so widening the port forces a decision about
whether the invitation send keeps the best-effort posture while the booking path does not. That is one
interface with two failure contracts, and the ADR should say which one the port expresses.

#### Per-ticket determination — `TKT-144` and `TKT-151` (owner: `backend-lead`)

Recorded here because AC6 forbids this slice editing either file, and because the determination is
mine to make rather than the author's. **Both are RE-CUT. Neither is superseded.**

| Ticket | Determination | Why, and what the re-cut must carry |
| --- | --- | --- |
| **`TKT-144-booking-notification-channel.md`** | **SURVIVES IN SUBSTANCE — re-cut required.** Not superseded, not re-scoped. | Its five in-scope bullets — transport pin (`:28`), template allowlist (`:29`), per-tenant sender identity (`:30`), fail-closed semantics (`:31`), unlinkability (`:32`) — are **all adopted unchanged** into D5/D6 and remain correct, and its `:48` fail-open rejection is adopted as D5's governing asymmetry. What does not survive is its build surface: `:28` scopes the ticket to "the one sanctioned sender implementation behind the TKT-099 interface", and both the interface (B5) and the implementation (B4) are invalidated by this ADR. The re-cut must: depend on ADR-030; restate both ACs against D5/D6 (`:52` is a specification AC that is now answerable, `:53` is a pointer AC that must name the *widened* port and the kill switch); add the D3 `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED` precondition; move the transport-*implementation* clause wholly to `TKT-151` and replace it with the transport-*selection* decision the ADR scoped out (B4); and add the two fields the ticket currently lacks — `- **Priority:**` and `- **Agents (lifecycle):**` — which `AGENTS.md` requires and which, being absent, would put `TKT-144` into the doc-integrity gate's REGRESSION class the moment it entered the gated window. |
| **`TKT-151-notification-transport-build.md`** | **SURVIVES IN SUBSTANCE — re-cut required, and it is currently UNBUILDABLE from ADR-030 alone.** Not superseded. | Its goal (`:13`) and its four scope bullets (`:22-25`) are the right build; none is wrong. But every one of its four ACs (`:44-47`) is an implementation AC against a sender that does not exist (B4) and a port shape the ADR has not fixed (B5), so none can be discharged as written. The re-cut must: add the transport decision as an explicit named precondition or dependency (B4); take the widened-port shape and the resolver extraction as its first slice (B5, B6); take the `EmailSender` placement ruling rather than inheriting `TKT-099:51`'s expired condition (B7); restate D5's terminal vocabulary and D9's counters as its own ACs; and **replace its `:44` AC** — "Exactly one send path; grep shows no second SMTP site for booking mail" is already trivially true today (no SMTP site exists anywhere) and stays trivially true after the build, because B4's adoption *creates* the first one. The mechanical check that has real content is the ADR's own: "exactly one **decrypt** site", enumerated and failing on a third (`ADR-030:483,516`). That is the AC worth having. |
| `TKT-155d-notifications-e2e.md` (not mine — recorded for completeness) | **No re-cut required by this ADR.** | The ADR's disposition is accurate: `:26`/`:51` are satisfied by D2's per-channel contract, and read/unread plus live-region stay unimplementable until Q2 is ruled, with no realtime-plane dependency (`TKT-155d:61`'s live region is an a11y affordance, and `chat-messaging.md:181` — which I re-read and which says "No push. A chat client would poll." — already records the repo's own position). I concur with the handoff to `frontend-dev` + `product`. |

#### Path to ACCEPT

B1, B2, B3, B5 and B4 are ADR-text items and must be addressed in this ADR. B6, B7, B8 and B9 are
one-sentence additions each. N1–N4 are corrections or clarifications. When the architect has folded
those in and resubmitted, I will re-review the folded text and return plain `ACCEPT` — nothing here
requires a change of direction on any ruling, and none of D2, D6, D8 or D10 is touched.

### security — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `security`, on the ADR's `security` tag (`- **Tags:** architecture, security,
  backend`, `:4`) and the routing rule at `docs/adr/README.md:10` ("`security` reviews any
  `security`/`crypto` tag"). Not the author (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06T00:11+08:00`, the exact system clock at the moment of writing. The
  delegation brief's format placeholder read `2026-10-05`; the clock read `2026-10-06`, and
  `AGENTS.md` forbids backdating a log stamp, so the clock wins.
- **Verdict:** **`security: CHANGES-REQUESTED`** — 9 numbered items below (the "Changes requested"
  list), plus a citation audit. **Unconditional**, per the brief: nothing here is contingent on a
  further judgement call, and each item is either a factual error against the landed tree or a rule
  the ADR states but does not finish stating. **The D3 invert-branch is ruled PERMITTED and does
  NOT fire** — see its own paragraph immediately below, which is the single most important output
  of this review and must not be read as anything else. **No condition overturns D3's direction,
  D4, D5's split, D8's schema-scoping ruling, D10's promotional-only gate, or D11/R10.** Two items
  (1, 2) are defects in D3's *stated mechanism*, three (3, 4, 7) are rules D3/D4/D5/D6 state but do
  not finish stating, two (5, 6) are mis-sourced or under-stated consequences, one (8) is an
  unaddressed disclosure question in D9, and one (9) is mechanical. **This review does not flip the
  status line** — the ADR stays `draft`.
- **Scope of verification:** read and grep-verified directly —
  `apps/core/internal/journey/{service.go,email.go,store_bun_adapter.go,memstore.go,service_test.go}`,
  `apps/core/internal/booking/{saga.go,cancel.go,audit_seam.go,seam_matrix_test.go,audit_sink_test.go,bun_store.go}`,
  `apps/core/internal/models/{doc.go,tenant.go,tenant_identity.go,public.go,models_test.go,anchor_test.go}`,
  `apps/core/internal/db/doc.go`, `apps/core/internal/audit/relay/{stream.go,nats.go}`,
  `apps/core/migrations/{000003,000011,000013,000014,000025,000026}*.sql`,
  `apps/signal/src/lib.rs`, `apps/signal/Cargo.toml` (at `HEAD`, because `apps/parser/src/crypto.rs`
  is another lane's dirty file); `docs/architecture/{tenancy-data,signup-fields,prod-hardening-full-stack,rating-and-reviews,content-moderation,architecture,chat-messaging,mfa,migration-policy}.md`;
  `docs/adr/{README,ADR-001,ADR-002,ADR-007,ADR-017,ADR-024,ADR-025,ADR-026}*.md`;
  `docs/tickets/{TKT-144,TKT-151,TKT-155d,TKT-188,TKT-188b,TKT-215}*.md`. Plus one purpose-built Go
  probe (outside the workspace, in `/tmp/opencode/d3probe`) proving the toolchain's actual
  behaviour on a string-returning decrypt. No file was modified by this review except this
  section and the ticket's decision log.

**Unconditional, per the brief.** Nothing here is conditional on a further judgement call: each
item below is either a factual error against the landed tree or a rule the ADR states but does
not finish stating. Nine changes, enumerated. None of them requires overturning a ruling's
*direction*; several require correcting a ruling's *stated basis*.

---

#### The D3 invert-branch ruling: PERMITTED — the ruling does NOT invert

The architect recorded the branch to take ([D3's "For `security`'s review
specifically"](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1)) and asked for
it to be ruled explicitly rather than hedged. **I rule the branch PERMITTED. A notification worker
may resolve and decrypt a recipient. Q2 is not forced to in-app-only, and email is not deferred
with it.** The reason is that the branch's premise — "the discipline this repo enforces by
convention rather than by type system" — does not describe this repository accurately, and I
checked rather than assumed it.

**The type system cannot do it.** Go has no linear types, no capability types, and no taint
propagation. A `string` is a `string`: `fmt.Errorf("…%s…%w", pt, err)`, `log.Printf`, a struct
field, and a `map` value are all ordinary code. I proved this rather than asserting it — a probe
carrying a decrypted address through a wrapped error, a log line, and a package-level retention
map compiles clean, runs, and prints the plaintext, and `go vet ./...` exits **0** on it. `gofmt`
flags only whitespace. There is also **no `.golangci.yml`/`.yaml` anywhere in this repo** (checked
the repo root), so no `forbidigo`-class identifier ban is available either, and `go vet` has no
analyzer for "this string is sensitive". On the raw toolchain, the branch's premise is true.

**But this repo does not enforce comparable invariants by convention.** It buys construction, and
it has bought it three times, in exactly the shape at issue:

| Precedent | What it forbids | How it fails the build | In the branch's sense? |
| --- | --- | --- | --- |
| `apps/signal/src/lib.rs:18` `#![cfg_attr(not(test), forbid(unsafe_code))]` (TKT-215) | any `unsafe` in production | a **compile error**; TKT-215 AC5 proves it fires, AC6 proves it does not break the test path | construction |
| `apps/core/internal/models/models_test.go:69-71` `TestTenantTableHasNoTenantIDColumn` | a field named `TenantID` on any `TenantModels()` member | a **build-failing `reflect` structural test** | construction |
| `apps/core/internal/models/anchor_test.go:109` `TestPublicUsersAnchorColumnsFrozen` | any column on `public.users` outside the frozen 5-column allowlist (`:37-43`) | a **build-failing column-set guard** — *plus* `TestAnchorGuardFlagsAccretion` (`:129-137`), which is the guard's **own blindness/mutation check**: it asserts the guard must flag a scratch shape carrying `sub`, and fails if it does not | construction |

So the repo's established standard for a PII-adjacent invariant is neither the type system nor
bare convention: it is **a build-failing mechanical guard, accompanied by a mutation test proving
the guard is not blind.** `anchor_test.go:129-137` is the most precise statement of that standard
anywhere in this corpus, and TKT-214/TKT-215's own framing is the reason it exists — "zero
production `unsafe` is currently a **fact about today's tree**, not a **guarantee about tomorrow's
commits**, and nothing in the build stops the next commit from adding one."

**The one precedent that is genuinely convention-only, and why it does not transfer.** The
`audit_seam.go:22-42` "deliberately does not import `internal/audit`" property is *not* enforced by
anything: there is no lint, no import-boundary test, and `booking`'s own **test** files import it
freely (`apps/core/internal/booking/seam_matrix_test.go:9`, `audit_sink_test.go:9`). It is a
reasoned comment honoured by review. That is an acceptable standard for a **layering** preference
with no data-exposure consequence. It is not an acceptable standard for **non-retention of
plaintext**, which is what D3 asserts. The repo's own precedent distinguishes these two: the P4
band's "structural gate" was spent on the crypto/auth crate, not on a port comment.

**Therefore: permitted, on the strength of the build-failing-guard idiom — which D3 currently does
not invoke.** `Consequences` names "a test that enumerates every decrypt site and fails if a third
appears", which is the right shape, but it names a *declaration* and never a *blindness proof*.
Under the repo's own `anchor_test.go:129-137` standard that is one step short. Changes **1** and
**2** below close it.

**What this ruling does not settle.** Permission for the worker to decrypt is not a finding that
D3's stated mechanism is correct. Two of the nine changes below say D3's mechanism is *incomplete*
and its *stated premise is false against the accepted schema*. Those are defects in the ruling's
construction, not in its direction, and they are why this verdict is CHANGES-REQUESTED rather than
ACCEPT. **The branch does not fire; nothing here asks for in-app-only.**

---

#### What I checked and confirmed

**D3 — the boundary reasoning is sound and I uphold the "one boundary" framing.** I read the
invariant at `apps/core/internal/journey/service.go:129-130` and its surrounding fail-closed
reasoning at `docs/architecture/prod-hardening-full-stack.md:271-273`, and the architect's reading
of them is correct: both recorded rejections (`skip`, `inv.Email` fallback) are about **retention
and false success**, not component count. `skip` "masks a real operational gap (backfill not
complete) behind a false success", and `inv.Email` "retains plaintext retention site" — both are
dataflow-shape objections, which is exactly the test D3 states at
[lines 150](#d3--recipient-resolution-and-the-second-pii-decrypt-boundary-q1). The framing is a
genuine refinement of the invariant, not a redefinition that makes the count look right while the
risk moves elsewhere. **Where the plaintext actually goes in this design:** the resolver returns
`(TenantScope, subject-ref)`; the one decrypt owner reads the ciphertext and hands plaintext
straight to the transport; live range is one call; no struct field, no log line, no metric label,
no durable row, no bus field. I traced that path end to end against `BookingEvent`
(`saga.go:531-551`, which indeed carries no PII), D7's bus field list (`:313`), and D6's log/trace
hygiene (`:285`), and I found no plaintext *retention* site in the design. The exposure is not
retention — it is **transit across the port boundary**, which is change **2**.

**D5 — "fail-closed at the notice, fail-open at the domain" is correct and I uphold the split.**
`apps/core/internal/booking/saga.go:1189-1199` verifies as cited: `emit` alerts
`event-sink-unavailable`/`event-sink-failed` and returns `EventPending` while the expiry still
completes, and the port contract at `saga.go:556-560` does say "a slot must not be held because a
notification bus is down". Rejecting `SilentEmailSender` (`apps/core/internal/journey/email.go:83`
returns `nil` unconditionally; `:92` selects it under the prod profile unless
`CSPRNG_EMAIL_NOOP_FORCE=1`) is the strongest single argument in the section and it is factually
airtight — I confirmed both lines and the `isProdProfile()` gate at `:88-96`.

**D5 — rejecting `journey/service.go:768-770` is correct, and TKT-099's constraint is real.**
`service.go:736-743` states the reason verbatim ("no idempotency outcome is stored yet … failing
here would push the client to retry into a duplicate row"), and it is genuinely specific to the
invitation flow. Keeping it for invitations only and refusing to generalise it is right.

**D5 — the mis-delivery classes are correctly terminal.** Cross-tenant resolution and template
resolution failure are deterministic, and retrying them converts one alert into an unbounded one
while widening exposure. `TKT-144:48`'s asymmetry ("A dropped reminder is recoverable and visible;
a wrongly-sent cross-tenant notice is a disclosure incident") verifies at that line verbatim and
governs correctly. **Confirmed: `ciphertext-null` is not in this terminal list**, which is
change **3**.

**D8 — schema-scoped is the right ruling, and I uphold it.** `apps/core/internal/models/doc.go:5-9`
states the rule as cited, `models/tenant.go:244-249` composes `tenant_{tid}` as the single source
of truth, and `models_test.go:69-71` enforces it as a build failure. `000025:15-16` does say "no
RLS policies (the schema IS the boundary per architecture.md:93 and ADR-004:26)", and
`000011_rls_enforcement.up.sql:94-95` does show `public.invitations` as the retrofitted,
column-scoped exception. The reasoning that a third strategy on a third table would triple the
defect class is sound. The `000026:40-42` justification for a platform-global row (the tenant may
not exist yet) genuinely does not transfer. **What D8 does not rule is the *actor*, not the
table** — change **4**.

**D10 — gating the promotional class only is defensible, and the re-grounding is adequate.**
`tenancy-data.md:89` says exactly what the ADR quotes, including "NOT by opt-in";
`rating-and-reviews.md:273` carries "stored by necessity and not by opt-in"; and
`content-moderation.md:983` does say "Basis attaches to the **processing**, not the readability"
with contract basis "Already settled and must not be reopened as a consent question" for accounts
and bookings. Three tracked sources in the same register, and the ADR refuses to lean on the
untracked one. I re-ran the disclosure myself: `git ls-files --error-unmatch
docs/research/compliance-readiness.md` → "did not match any file(s) known to git", and
`git ls-files docs/research/` returns only `session-durations.md` — **the disclosure is accurate**,
and `ADR-001:206` does name the same file. **Re-grounding assessment: adequate, and better than
adequate.** Dropping a load-bearing claim off non-committed state while keeping the *concern* live
via "consent-ready" is the correct handling, and requiring tracking before ruling would have left
a launch-blocking gate unruled for a bookkeeping reason. `content-moderation.md:576` does reject
the per-tenant-flag version of default-on ("a per-tenant flag makes _'your recording is private'_
a setting, and the claim unverifiable per tenant"), so that rejection transfers unchanged as
claimed. **One real gap in D10, folded into change 3**: the ADR assumes `encrypted_email` is `NULL`
until a backfill converges — the *invitation* case (`000014:48-52`). For a **notification** path
whose recipient is an already-enrolled `tenant_{tid}.users` row there is no backfill and no
convergence event at all, so the "delivery will converge" property it inherits does not exist on
this path.

**D6 — log and trace hygiene is correctly stated.** `docs/architecture/signup-fields.md:147`
verifies as cited ("Plaintext PII, key bytes, wrapped DEKs, blind-index keys/values never appear in
logs, metrics, traces, spans, or audit logs — `kid` + scope labels only"), and note that it also
carries "Server decrypts email only at the SMTP socket for the specific recipient", which is the
same invariant D3 upholds. Restating it for the rendering layer is right; a render is the most
likely place for a substituted string to escape.

**Recipient identity — `ADR-026:125` and `ADR-026:109` verify exactly as quoted.** `:125` says every
`user_id` "is the **tenant-local `sub`** (opaque per-enrollment identifier), never a global user
id or email", and `:109` says `{kref}` is random precisely so the kid "carries **no per-person
correlator**". Both are the right anchors and D3's use of them is correct. **On unlinkability (item
6 of my brief):** a per-tenant notice row keyed `(TenantScope, subject-ref)` creates **no
correlator**, because `sub` is tenant-local by construction and never recycled (`ADR-017:49,69`,
both verified as `RATIFIED`). The correlator risk is **not** in the notice row — it is in the
resolver's transit through the platform-global anchor, which is change **1**.

**R10 — correctly ruled, and I endorse the ruling.** `000026:49-50` does say "NO `accepted_at` /
`accepted_by`: the row is DESTROYED at accept, so there is no consumed-state column to keep in
sync" (verified), so a pre-identity notice genuinely has no anchor to de-duplicate or reconcile
against, and requiring its own dispatch row is the honest outcome.

**What I could not use as precedent.** The brief pointed at "the redactor in
`apps/parser/src/crypto.rs`". `git show HEAD:apps/parser/src/crypto.rs` contains **no** redaction
function — it is a primitive module (`aead_seal_inner`, `crypto_random_32`, `x25519_*`,
`crypto_hkdf_sha_32`). The working-tree copy is dirty from another lane, so any verdict on its
current content would be a verdict against uncommitted code. **The in-repo redaction precedent is
`apps/core/internal/journey/email.go:5-19`** ("invite tokens are bearer credentials and must never
print at info (or anywhere) in prod logs") — and it is an **env-gated switch**, not a forbidden
shape, which is precisely why the `CSPRNG_EMAIL_NOOP_FORCE=1` escape hatch exists. Relevant to
change **6**.

---

#### Changes requested

**1. D3 rule 2's stated premise is false against the accepted schema: there is no
`encrypted_email` inside the tenant scope, and no stored anchor↔tenant join exists by design.**
This is the change that most affects the design, and it is not a matter of emphasis.

D3 rule 2 says the decrypt owner "resolves `encrypted_email` *inside the tenant scope*"
(`:159`). It cannot, for any enrolled identity, and the repo says so in three places:

- `apps/core/migrations/000025_tenant_identity.up.sql:34-35` (SHAPE NOTES): "users.id UUID PK …
  **NO email_lookup column (the anchor owns blind-index routing** — duplicating the tag per tenant
  would persist a cross-tenant correlator; **no stored anchor↔tenant join exists by design**)". The
  rendered DDL at `:77-83` confirms it: `tenant_template.users` is `id`, `display_name`,
  `wrapped_crk`, `created_at`, `updated_at` — **no email column of any kind**.
- `apps/core/internal/models/tenant_identity.go:113-121` — `TenantUser` matches that shape exactly;
  `TenantIdent` (`:128-136`) keys on `Sub` and holds OPAQUE verifier bytes only.
- `apps/core/internal/models/anchor_test.go:37-43,109-126` — `public.users` is pinned to a frozen
  5-column set (`id`, `email_lookup`, `encrypted_email`, `created_at`, `updated_at`) by a
  build-failing guard that fails on *any* accretion, with `sub` named as the canonical violation
  (`:130,136`).

`encrypted_email` for an enrolled identity lives **only** in the platform-global `public.users`
anchor, reachable only by blind-index exact match on `email_lookup` — and an email address's blind
index cannot be computed from a `sub`. So `(TenantScope, subject-ref)` has **no path to a
ciphertext** under the current data model. D3's one-boundary construction rests on a resolution leg
that the accepted schema deliberately does not permit, and D3/D8 never say that resolution must
read a platform-global table. Three consequences the ADR must own:

- **The "one boundary, inside the tenant scope" claim is currently wrong**, and D8's "the schema IS
  the boundary" holds for *notice state* while the *resolution* leg necessarily steps outside it.
- **`ADR-025:63` (§6 Shared anchor doctrine) records this exact read as a trust residual**: "B1/
  operators with anchor access can map email→tenancies (trust assumption of the operator role)". A
  notification worker that reads the anchor to mail is a **new holder of anchor access**, and the
  discipline it must honour is "exact-match reads, no listing or enumeration surface". D3 must say
  so and must say what stops the worker's anchor read from becoming an enumeration.
- **The build cannot proceed as written** without either tripping the anchor accretion guard or
  adding a schema element `000025:34-35` forbids by design. ADR-030 is the right place to name
  that, because per `docs/architecture/migration-policy.md:9,24` the Bun-model → register →
  `migrate diff` chain belongs to the build ticket and must not be pre-empted by surprise.

State plainly which table the resolver reads, and if the answer is `public.users`, state the
anchor-read control, the ADR-025 §6 residual it inherits, and the schema change (or refusal of
one) that makes the leg possible. If the honest answer is "no MVP notification has a resolvable
recipient until `tenant_{tid}.users` carries a sealed address, which ADR-025 §6's guard currently
forbids", say that — it is a load-bearing admission and the build lane needs it.

**2. D3 rule 2's mechanism is unimplementable as written, and the real leak vector is the port the
ADR mandates widening.** Rule 2 says "one function owns the decrypt, and its return type is the
transport, not a string" (`:159`). In Go that is not expressible: a function cannot both *return*
a transport and *hand the plaintext to* it, and the plaintext has to be a `string` local for the
body regardless. So the clause currently reads as a construction while being a comment. That is
survivable **only** if it is restated in the repo's enforcement idiom, and the vector it misses is
the one the ADR itself mandates:

- `apps/core/internal/journey/email.go:53-54` — `Send(ctx context.Context, to, subject, body
  string) error`. Four positional `string`s, one of which is the plaintext address, crossing a
  **port** boundary into an implementation the package does not own.
- `apps/core/internal/journey/email.go:71-75` — the existing `NoopEmailSender.Send` does
  `fmt.Fprintf(out, "[invite-email debug] to=%s subject=%q\n%s\n", to, subject, body)`. The
  shipped implementor **prints the address to stdout**.
- `apps/core/internal/journey/service.go:126` — `DecryptEmail func(ctx context.Context, ciphertext
  string) (string, error)`. The repo's only decrypt seam is an injectable **string-returning**
  function, and the test fake at `service_test.go:46` matches it. Any testable notification worker
  inherits the same shape, and a string-returning seam is precisely what rule 2 forbids.

Restate rule 2 as the construction it can actually be, in the shape `anchor_test.go:129-137` sets:
**(a)** a build-failing guard enumerating every decrypt site and failing on a third — already
promised at `:483`, keep it; **(b)** a guard on the *shape* of the delivery path (no exported
function whose signature accepts or returns a plaintext address as a `string` outside the one
decrypt owner); and **(c)** a **blindness/mutation check on the guard itself**, proving it rejects
a synthetic violation, per TKT-215 AC5 and `anchor_test.go:129-137`. Without (c) the guard is a
declaration, which is the exact failure TKT-214 called "a green signal with no signal in it". Note
too that the widened `EmailSender` is the load-bearing choke point, so the guard should cover the
port, not only the helper.

**3. D5 leaves two of D3's three closed reason codes unclassified, and D4's reconciliation cannot
rescue either.** D3 rule 3 names `decrypt-failed`, `ciphertext-null`, `recipient-absent` (`:160`).
D5's `SUPPRESSED` list covers "consent withdrawn (D10), recipient absent, or the kill switch off"
(`:239`); D5's terminal list covers exactly two classes, cross-tenant resolution and template
resolution failure (`:255-256`); D5's retryable list is "transient transport failures" (`:258`).
`recipient-absent` is ruled. **`ciphertext-null` and `decrypt-failed` fall through all three.**

The `ciphertext-null` gap is the sharp one, and it answers my brief's question directly: **it is
terminal in effect by accident, and terminal-in-effect guarantees permanent loss.** D4's
reconciliation query is *"CONFIRMED bookings with a due tier and **no dispatch row** for
`(booking, template)`"* (`:213`). A `ciphertext-null` attempt **writes a dispatch row**, so the pair
is now marked dispatched and reconciliation will never re-derive it. The landed invite path keeps
its convergence property for a different reason — `service.go:757-759`: "The invitation row
remains the source of truth; delivery will converge once the backfill completes." That works
because the **domain row** is re-read, not because a dispatch row exists. ADR-030 has no stated
re-derivation trigger for a row that exists but never delivered, so on the notification path the
loss is permanent until an operator replays from `FAILED_TERMINAL` by hand.

Assign every closed reason code to exactly one of terminal / retryable / `SUPPRESSED`, and state
**which of them D4's reconciliation can and cannot recover**. If the answer is "none of them",
say that and name the replay path as the only recovery, because "late, never absent" (`:215`) is
currently claimed for a class of failure it does not cover. `decrypt-failed` should be
**retryable with a bounded bound** — OpenBao seal/unseal and transit rate limits are transient in
the way the mail transport is not — and then `FAILED_TERMINAL`.

**4. D8 rules the isolation of notice *state* but never the isolation of the *actor* that reads it
across tenants, and D4 mandates an actor that must.** D4's reconciliation query (`:213`) has no
`TenantScope` from the bus — it is a **cross-tenant sweep**, and D4 makes it the correctness
mechanism. D8 puts the state in `tenant_{tid}` with no `tenant_id` column. Those two rulings in
combination create a question the ADR does not answer: *what enforces that the worker's sweep
reads each tenant's schema in that tenant's turn?*

`apps/core/internal/db/doc.go:20-31` is the file to read here, and it is honest about its own
limit: `WithSearchPath(ctx, schema, fn)` sets `search_path` from a **caller-supplied schema
string**, and its structural property is that "every query in the tx" resolves under "the chosen
schema" — i.e. **the schema the caller named**, not the tenant the caller is authorised for.
Injection is not a concern (`models.ValidateTenantID` and `booking/bun_store.go:305` both constrain
the identifier before interpolation), but authorisation-by-named-schema is exactly the shape a
sweep exercises. There is also **no enumeration mechanism in the repo** for "list every tenant
schema" — I searched; none exists. So D8 + D4 imply a new, security-relevant capability (a
component that can address any tenant schema on demand) that no section names, bounds, or assigns.

Add to D8 a rule for the **sweeping actor**: what enumerates tenants, from which table, whether
the worker holds a role that can `SET search_path` to every tenant schema (which makes its
credential a cross-tenant read capability), and the invariant that a sweep issues one
`WithSearchPath` per tenant with the tenant derived from the same row it is about to read. Name the
owner (`backend-lead` with `database-lead`), consistent with D7's treatment of the
`BookingEvent`-outbox window.

**5. D2's SMS deferral cites a category error, and SMS promotion would double the boundary.** The
SMS row's Basis is `docs/architecture/mfa.md:49-50` — "No TOTP, no email OTP, no SMS, no push
approval" (verified at `:50-51`). That text sits under the heading "## 1. Factor class: asymmetric
only" and is a statement about **second factors**. It says nothing about SMS as a *notification
channel*, so it cannot be the basis for deferring one. The on-point, tracked, in-domain source is
`apps/core/internal/journey/email.go:24`, whose package header lists "SMS channel" among the
explicit follow-ups — use that.

More consequentially: D2 claims the rulings are "stable under either answer" and that all are
"stated per-channel rather than for a single channel" (`:129`). That property is claimed for Q2
(in-app) and is true. **It does not hold for SMS.** A promoted SMS channel needs a *different PII
class*: a phone number is a separate L3 key (`pii-phone`, not `pii-email`), a separate retention
profile, a separate consent surface, a separate carrier-telemetry exposure — and therefore a
**second kill switch**, since D3's blast-radius argument for refusing to inherit
`CSPRNG_PII_SMTP_DECRYPT_ENABLED` applies with even greater force to a second channel on a second
key. Say so in D2's SMS row, or "stable under either answer" reads as covering SMS when it does
not.

**6. D3's kill-switch argument is right about blast radius and incomplete about fail-closed-ness.**
The blast-radius reasoning is sound and I uphold it: fusing a PII-incident rollback to a
mail-outage rollback onto one bit means neither can be pulled alone. Two corrections.

First, **"default off under the prod profile" means the MVP notification channel ships dark.**
Read literally with D5's `SUPPRESSED` semantics, every prod notice is `SUPPRESSED` until someone
flips the bit. That is materially better than `email.go:83,92` — the ADR is right that counting it
and alerting on it is what separates the two — but the operational consequence is nowhere stated
in those terms, and the reading a reader will assume ("safe default, flip on at launch") is
precisely the silent-success trap the ADR criticises three lines earlier. State the day-one
consequence plainly: the channel is inert in prod on launch, and
`notification_suppressed_total{kill-switch-off}` is the **only** evidence that it is.

Second, **"default off under the prod profile" implies default *on* elsewhere — which makes the
production posture the untested posture.** That inverts TKT-215 AC6's exact lesson ("proven NOT to
be silently broken"): the branch whose fail-closed path matters most is the branch CI does not
exercise. `email.go:8-9` records the precedent as "Default-on in dev", which is fine for a
print-to-console noop and wrong for a PII decrypt gate. Require that the build's tests cover the
**switch-off** path explicitly, and forbid a `CSPRNG_PII_NOTIFY_DECRYPT_ENABLED_FORCE`-style
override: `CSPRNG_EMAIL_NOOP_FORCE=1` (`email.go:12-14,92`) exists precisely because a redaction
switch that can be overridden in prod is not a control, and this switch guards PII.

**7. D2/D6: the durable fact map is an unbounded, unconstrained retention surface, and D6 rule 3
bans the thing it then ships.** D1 makes the Intent layer `(tenant, recipient-anchor, channel,
template_id, fact-map)` and **durable** (`:82`), and D7 puts the fact map **on the bus** (`:282`,
`:313`). But D6 rule 3 justifies the bus ban as "`docs/architecture/architecture.md:130` — 'NATS
carries events and signals, not domain data' — and a rendered body **is domain data that carries a
person's booking facts**", then permits the fact map across the same bus. A fact map is the same
facts, unrendered; the distinction is real (it is a closed per-template schema, D6 rule 1) but it
is not made, so the rule currently contradicts itself. Add: the fact schema is **closed and
enumerated per template with an explicit no-PII field rule**; the durable Intent row carries a
**stated retention bound** (no retention value for notice bodies is stated anywhere in D1, D5, D7
or D9); and D7's bus field list is reconciled with D6 rule 3's own reasoning.

**8. D9: `reason` on a `kid`-labelled counter is a per-tenant enumeration oracle, and the ADR does
not say who can read it.** D9 puts `notification_failure_total{channel, reason}` on `kid` + scope
labels (`:366`, `:385`) — i.e. **per tenant**. With D3's three closed codes, a tenant admin or
tenant-scoped dashboard that can read a `reason` breakdown learns, for a named subject, whether
their address is *absent*, *un-encrypted*, or *failing to decrypt*. That is an enumeration oracle
over the shape of a person's identity row, built out of a control the ADR introduced for the
opposite purpose. The same question applies to alert routing: D5 wants terminal-class alerting and
D9 wants a non-zero reconcile gap alerted, and neither says whether any of that is tenant-visible.
State the visibility rule explicitly: terminal-class and reconcile-gap signals are
**operator-only**, and any tenant-visible counter aggregates `reason` to a closed,
non-distinguishing set. `notification_pending_gauge{channel}` per tenant is fine and should be said
to be fine, so the rule is not over-applied.

**9. Three citations do not say what the ADR claims, all the same off-by-one class the `stream.go`
sweep already fixed.** (Reported in full under the citation audit below; correcting them is
mechanical and carries no design consequence, but the corpus's line-anchored citation convention is
load-bearing across 20+ files, so the corrections belong in the resubmission.)

---

#### Citation audit

I spot-checked the load-bearing `path:line` claims against the working tree rather than against
the ADR's own quotations. **Everything material resolved.** Verified correct, in the sections I
governed: `journey/service.go:126`, `:129-130`, `:736-743`, `:757-760`, `:767-768`;
`journey/email.go:5-19`, `:8-9`, `:12-14`, `:24`, `:53-54`, `:71-75`, `:83`, `:88-96`, `:92`;
`booking/saga.go:522-551`, `:553-563`, `:556-560`, `:1189-1199`;
`booking/audit_seam.go:22-42`, `:66-77`; `booking/cancel.go:283-298`; `booking/bun_store.go:305`;
`booking/seam_matrix_test.go:9`; `booking/audit_sink_test.go:9`; `models/doc.go:5-9`;
`models/tenant.go:244-249`, `:59-75`; `models_test.go:69-71`; `models/anchor_test.go:37-43`,
`:109-126`, `:129-137`; `models/tenant_identity.go:113-121`, `:128-136`, `:166`;
`db/doc.go:1-31`; migrations `000003:273-277`, `000011:94-95`, `000013:1-21`, `000014:48-52`,
`000025:15-16`/`:34-35`/`:77-83`/`:117`, `000026:40-50`; `audit/relay/stream.go:11`/`:15`/`:23-38`/
`:24-26,32`/`:33,35`/`:36`/`:41-43`; `audit/relay/nats.go:95,102`; `tenancy-data.md:89`;
`signup-fields.md:147`; `prod-hardening-full-stack.md:271-273`/`:361-362`;
`rating-and-reviews.md:273`; `content-moderation.md:576`/`:983`; `architecture.md:130`;
`chat-messaging.md:181`; `mfa.md:49-51`; `migration-policy.md:9,24`; `adr/README.md:10`/`:13`/`:15`/
`:42`; `ADR-001:18`/`:20`/`:24`/`:206`; `ADR-002:18`/`:22`/`:26`/`:30`; `ADR-007:405`/`:407`/`:428`/
`:812`/`:813`/`:825`; `ADR-017:49`/`:64`/`:69`; `ADR-024:1`/`:15`; `ADR-025:51`/`:63`/`:69`;
`ADR-026:109`/`:125`; `apps/signal/src/lib.rs:18`; `apps/signal/Cargo.toml:36`; `TKT-144:28-31`/
`:34`/`:48`; `TKT-151:21-25`/`:27`; `TKT-155d:26`/`:33`/`:51`/`:61`/`:74`; `TKT-188:40`;
`TKT-188b:93`. The `stream.go` citations are all correct post-fix, and the
`git ls-files` disclosure for `docs/research/compliance-readiness.md` reproduces exactly as
documented.

Three do not resolve to the claim (**change 9**):

| Cited | What is actually there | Correction |
| --- | --- | --- |
| `docs/adr/README.md:52,54` — "the append-only amendment precedent for ADR-007 and ADR-023" (`:668`) | `:52` is "Note (ADR-002 file): present as `ADR-002-temporal-workflows.md`; no missing-file gap" — a *different* note entirely. `:54` is a **blank line**. | `docs/adr/README.md:53,55` — `:53` is the ADR-028→ADR-023 note, `:55` the ADR-007 note. |
| `docs/adr/ADR-001-…:133,167` — "no plaintext/AAD PII in envelope headers" (`:622`) | `:133` and `:167` both read "unwrap failures are generic (no oracle)". The envelope-header clause is the **next** line. | `ADR-001-…:134,168`. (I verified both clauses exist and read as claimed, so this is an off-by-one, not a misattribution — the same class as the four already fixed in `stream.go`.) |
| `docs/architecture/mfa.md:49-50` — "No TOTP, no email OTP, no SMS, no push approval" (`:111`, `:658`) | `:49` is a blank line; the quoted text is at `:50-51`. | `docs/architecture/mfa.md:50-51`. |

Two further imprecision notes, offered as notes rather than as required changes:
`ADR-001:20` supports "session metadata is explicitly not E2EE" (the "E2EE does **not** cover"
heading is at `:18`, the item at `:20`) but the companion clause "the server sees it" lands at
`:24`, so `:18,20,24` would be exact; and `mfa.md:49-50` appears in **two** places in the ADR
(`:111`, `:658`) while the ticket's decision log uses `49-50` in a third — worth one sweep rather
than three separate fixes.

---

#### Residual risk if every change above is accepted as written

Recorded so "reviewed" is not later read as "reviewed clean":

- **The notification worker becomes a holder of platform-global anchor access** (change 1). Under
  `ADR-025:63` that sits inside the existing operator-trust residual — "unlinkability binds product
  surfaces and the holder's own observability" — so it is **not** a new unlinkability breach. It
  is a new holder of a capability nobody has named, and the accept-or-record decision belongs in
  the ADR rather than in a build ticket.
- **D3's non-retention property, once implemented, rests on a guard rather than on a type.** That
  is the repo's normal state for every PII invariant it has, and change 2 brings it to the repo's
  own proven standard — but "guarded, not type-enforced" is the honest description and belongs in
  D3's text rather than left to be inferred.
- **D9's reconcile-gap counter remains query-side** — the ADR says so itself (`:375`) and I agree
  the mitigation is right. Noted only so it is not lost: the break it reports is downstream of the
  break, and change 3 removes a class of failure from its coverage by recording that a
  `ciphertext-null` never re-derives.

### backend-lead — round 2 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `backend-lead` (buildability against the live surface). Not the author
  (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06`, RFC 3339 local stamp in the session log for this round. Round 1's
  block is at `:1001`–`:1298` and is **byte-untouched**; the architect's response section at
  `:936`–`:991` is **byte-untouched**. This block is appended only.
- **Verdict:** **`backend-lead: CHANGES-REQUESTED`** — 2 blocking items, **B1′** and **F1**,
  plus 3 non-blocking observations F2–F4. **This does not flip the status line**; the ADR stays
  `draft`, and `reviewed` is still earned only on an unconditional `ACCEPT` from both
  summoned reviewers.
- **The architect is right that my B1 join chain is not implementable, and I concede it
  plainly.** `bookings.created_by` → `public.opaque_records.sub` → `public.users.encrypted_email`
  does not exist, and my "implementable, and it is defensible" was wrong twice over. It is not
  merely inadvisable — the two ends cannot be joined at all:
  - `public.opaque_records.sub` is **not** a tenant-local `sub`. It is a blind index:
    `apps/core/migrations/000009_pii_blind_indexes.up.sql:14` — "`opaque_records.sub =
    HMAC-SHA256(email:tenant_id)` for tenants". A tenant-local `sub` (a UUID-shaped opaque
    identifier, `apps/core/internal/models/tenant_identity.go:81-82` calls the legacy global
    `sub TEXT PRIMARY KEY` "**the shape forbidden here**") can never equal an
    `HMAC-SHA256(email:tenant_id)`. **The join is not cross-tenant; it is a type-and-derivation
    mismatch.** No blind index can be computed from a `sub`.
  - Even the FK path is gone: `apps/core/migrations/000027_opaque_records_demotion_erasure.up.sql:1-3`
    is the erasure that nulled `user_id` on every tenant-bound row, and
    `apps/core/internal/models/opaque_record.go:57` records the demotion ("serves
    operator/B1 verifiers only; C-side reads `tenant_{id}.ident`").
  So the only argument that ever existed for taking the anchor route is void, and the
  two-phase ruling is the right response. **B1 is closed as a finding against me and against
  the design**; what remains open is *how Phase B's column is keyed*, below.
- **Standing determinations for `TKT-144` / `TKT-151`: both SURVIVE; neither is re-cut by
  Phase A, and the re-cut reason is unchanged.** Phase A makes them *more* unbuildable, not
  less, and the handoff table at `:692`/`:693` records them as mine with that reasoning — I
  confirm the attribution is correct as written ("`backend-lead`'s own per-ticket
  determination … it is the owner's determination rather than this ADR's"). `git diff --stat`
  on both tickets is **empty** and `git status --porcelain` on both is **empty**: neither was
  edited by this slice.

#### Per-item disposition

| Item | Disposition | Evidence |
| --- | --- | --- |
| **B1** | **Addressed — the false premise is killed and my chain is rejected on evidence.** Not accepted as I wrote it; my fix is withdrawn | `000009:14` (`sub` is a blind index), `tenant_identity.go:81-82`, `opaque_record.go:57`, `000027:1-3`. D3's table at `:172-179` re-derives every row correctly, and I verified all six rows |
| **B2** | **Addressed in form, defective in substance — re-raised as F1.** One closed union at `:89`, D4's competing tuple deleted (`:293` confirms the deletion), and the four verbs `{expired, cancelled, confirmed, released}` match `transitionEventName`'s four cases exactly | `service.go:592-614` — the four-case total mapping, `:618-623` the convergence comment. **But the union is not injective; see F1** |
| **B3** | **Addressed** | `:311-321` the materialization precondition, R13 `:669`. Verified: `EnsureTenantSchema`'s only non-test callers are `provision/provisioner.go:503` and `seed/store.go:151`, and `migration-policy.md` §1 says "per-tenant tables are created **on demand**". The "one alert per pre-existing tenant" consequence is the right reading |
| **B4** | **Addressed** | `:363` "`DELIVERED` has no producer until a transport is adopted", R12 `:668` owner `backend-lead`. Re-verified independently: `rg 'smtp\|mail\|gomail\|sendgrid\|ses\|postmark' apps/core/go.mod` → no matches; `rg '"net/smtp"'` → no matches; the only implementors are `email.go:68` and `:83` |
| **B5** | **Addressed — and the rule is now genuinely normative on the port, which is the part that mattered** | Rule 2 `:222` covers "the **port**, not only the helper"; guard (b) `:236` names the widened `EmailSender` and the `journey/service.go:126` injectable seam as things the guard polices. Verified `email.go:53-54` (four flat strings), `:68`/`:73` (prints `to` to stdout), `:83`, `:92` |
| **B6** | **Addressed** | `:223` names `SET LOCAL search_path` as the first statement, plus `set_config('app.current_tenant', …)`, and draws the consequence the ruling depends on: intent write / resolution read / attempt write **cannot** share one transaction. Verified `db/setters.go:25-34`, `db/rls.go:91`, `db/doc.go:20-31` |
| **B7** | **Addressed** | `:468` reverses `TKT-099:51`. Verified `TKT-099:51` is the placement row whose rejected alternative is "New `internal/notify` package now (rejected: premature abstraction — one interface, one impl, one caller)" and which names its own extraction trigger. The reversal is justified by the stated condition being met |
| **B8** | **Addressed** | `:455` `Replicas: 3 in prod, 1 in dev`, R15 `:671`. Verified `audit/relay/stream.go:37` — `Replicas: 1, // single replica for dev; 3 for prod`. The omission was material and is now a deploy-profile value, not a code default |
| **B9** | **Addressed** | `:464-466`, `apps/core/cmd/notify-relay`, separate deployment unit. Verified `cmd/audit-relay/main.go:26` (`func main`), `:76` (`func runRelay`), `:99` (`relay.EnsureStream(js, relay.StreamConfig(relay.StreamName, 0))`) — **all three exact** |
| **N1** | **Addressed** | All three `serve.go` sites now carry the full path (`:63`, `:292`, `:613` via `/apps/core/cmd/core/serve.go` links; `:466` as backticked `apps/core/cmd/core/serve.go`). `wc -l` → 12, so the claim was true and only the locator was wrong |
| **N2** | **Addressed — verbatim confirmed, independently** | `apps/core/internal/journey/service.go:128-130` reads: `:128` "// decryptEmail resolves ciphertext through the **L3** `pii-email` Transit", `:129` "// key **at the SMTP boundary only. Plaintext is never cached or logged.**", `:130` "// When Service.DecryptEmail is set (tests), the seam is used instead". The ADR's quote block at `:208-209` reproduces `:128-129` **exactly**, and the word *decrypt* is on `:128` as the ADR says. **The invariant is now grounded, not paraphrased.** (The L3 reading of `:128` matters for B1′ below.) |
| **N3** | **Addressed** | `:307` limit 1: per-tenant query inside the tenant's scoped transaction, `N schemas per tick`, owner `database-lead`. Correct — the reassurance about one statement does not cover N schemas, and the ADR says so |
| **N4** | **Addressed** | `:373` is now unambiguous: "**`EventPending` is unchanged.**" Verified `booking/service.go:569` is an exported field on the API-facing outcome, `booking/workflow.go:190,509,578` carry it, and it is documented at `:548-550`. No contract change to `TKT-188b`/`188c`/`188d` is proposed anywhere |
| **Missing — rate limiting / backpressure** | **Addressed in structure; two bounds are still not stated — F3** | `:673-686`. ADR-028's vocabulary is used **correctly**: `CounterKey` at `ADR-028:66`, `Counter.Incr` at `:90-91`, and `Target: ""` is the caller-tier bucket per ADR-028's own field comment, so a notice is a `kid`-keyed caller-tier bucket with no port widening. `:681`'s "no widening of the `Counter` port is requested" is correct and I concur |
| **Missing — two failure contracts** | **Addressed, and the single-interface answer is right** | `:365`. The per-call-site carve-out is implementable on one port: the port's contract is uniform ("every attempt is recorded") and the **invitation call site** swallows the error (`journey/service.go:767-768` — `s.mailer().Send(...)` then a stderr `Fprintf`), which is exactly a call-site decision, not a port mode. `TKT-099:52`'s four-flat-strings reason is **not** violated, because what the widening adds is a template id and a channel — not invite semantics, which is the specific thing `TKT-099:52` rejected. `:365`'s prohibition on the port acquiring a best-effort mode is the load-bearing clause and it is right |

#### Phase A — real work, not a shell Phase B rewrites

I checked the claim at `:200` rather than accepting it, because "ships dark" is exactly the
phrase that covers a rewrite wearing a phase label.

**It is real work, and Phase B is additive — but the reachable surface is narrower than the ADR's
tone implies, and the ADR is honest about it.** Verified positively: `D1`, `D5`, `D6`, `D7`,
`D8`, and `D9` are keyed on `(TenantScope, TriggerRef, Channel, TemplateID)` and on the two
durable records; **not one of them mentions recipient resolution, an address, or a ciphertext.**
Resolution appears in D3 alone. Phase B therefore changes exactly one thing — how D3's resolver
produces a handle — and leaves D1's identity, D5's classification, D6's fact schema, D7's
transport and stream, D8's isolation, and D9's metrics untouched. The intent record, the attempt
record, the template registry, the `notify.` stream with explicit ack, the per-tenant
reconciliation query, the isolation mechanism, the kill switch, and the three build-failing
guards all land and are all testable in Phase A. That is the majority of the build.

What Phase A genuinely cannot exercise is also recorded, twice and in the right places: `:363`
("until [transport] lands, `DELIVERED` is unproducible and the honest first-deploy state is that
every attempt terminates in `SUPPRESSED` or `FAILED_TERMINAL`") and `:247-248` (default-off-in-prod
makes the production posture the untested one). So the reachable-outcome set under Phase A is
`SUPPRESSED{recipient-unresolvable}` and `SUPPRESSED{kill-switch-off}` — which means D5's two
**retryable** classes, D7's `RejectNew` backpressure, and rate-limit rule 4's "retry consumes
rate" are all unreachable until Phase B **and** a transport both land. That is a real test-coverage
consequence and the ADR names it; I am recording that I verified it is named rather than adding it
as a finding.

#### The sealed-column route: precedent for the column, **aspiration** for the key

This is the distinction that decides whether Phase B is a `database-lead` column or a
cross-cutting key project, and the ADR currently gets it wrong in the load-bearing direction.

**What is precedent (verified).** `apps/core/migrations/000025_tenant_identity.up.sql:121` is
`encrypted_email BYTEA` inside `CREATE TABLE tenant_template.invitations` (the CREATE is at
`:117`), and `apps/core/internal/models/tenant_identity.go:173` is the matching
`EncryptedEmail []byte \`bun:"encrypted_email,nullzero,type:bytea"\``. So the **accepted schema
does license a tenant-scoped sealed-address column**, and the architect's reading of `000025:41-44`
is exact — that note forbids **`email_lookup`** ("NO email_lookup column (the anchor owns
blind-index routing — duplicating the tag per tenant would persist a cross-tenant correlator…)"),
not `encrypted_email`, and the reason does not transfer to a ciphertext. `anchor_test.go:37-43` is
the 5-column `public.users` allowlist (`id`, `email_lookup`, `encrypted_email`, `created_at`,
`updated_at`), asserted against `User{}` with a `table:public.users` check at `:112-124`; it
polices the **anchor only** and cannot see a tenant table. Both of the architect's corrections to
`security` are correct.

**What is aspiration (verified).** The precedent table is **unpopulated**, and the ADR uses it for
a claim it cannot carry:
- `apps/core/internal/models/tenant_identity.go:166` — "**No code populates this table yet — model
  + table only.**" The ADR quotes this at `:177` and `:259` for *pre-identity notices* but **not**
  at `:187` or `:198`, which are the two places the precedent does the load-bearing work.
- There is **no INSERT into a tenant `invitations` table anywhere in the repo.** The only
  invitation `encrypted_email` writer is `apps/core/internal/authz/bun_repo.go:290` —
  `INSERT INTO public.invitations (id, tenant_id, email, email_lookup, encrypted_email, …)` —
  i.e. `public`, carrying a `tenant_id` column, which is precisely the shape D8 rejects.
- So no code has ever sealed, stored, or read that column. It is **DDL precedent for the column
  shape; it is not behavioural precedent for sealing one.**

**Which is why B1′ is blocking.**

#### Blocking items

**B1′ — Phase B's key class is self-contradictory, and the adoption justification at `:198`
depends on which reading is right.** The same section says both of the following:

| Site | Text | Layer it implies |
| --- | --- | --- |
| `:192` | "a `encrypted_email BYTEA` column on `tenant_{tid}.users`, sealed under **the tenant's own L3 key**" | **L3** — platform |
| `:187` | "a ciphertext sealed under **the tenant's own key**, which is not decryptable without **that tenant's DEK**" | **L2** — tenant/org |
| `:198` | "**adds no cross-tenant correlator, because the ciphertext is not readable outside its tenant**" | **L2** — tenant/org |
| `:720` | "**Both are behind the same L3 key**" | **L3** — platform |

`docs/architecture/crypto-layers.md:26-27` makes these mutually exclusive by definition:

| Layer | Protects | Held by | **Never sees** |
| --- | --- | --- | --- |
| **L2 tenant/org keys** | stored PII, booking fields, doc envelopes | tenant scope via Vault Transit | platform operators, other tenants/orgs |
| **L3 platform keys** | system-wide secrets, service tokens, infra creds | platform ops via SOPS/age | **tenants**, app clients |

An L3 key is by its own row the key tenants never see, and it protects "system-wide secrets" —
not stored PII. **"The tenant's own L3 key" is not a thing.** And the source itself settles which
key the repo actually uses: `apps/core/internal/journey/service.go:128` says "the **L3**
`pii-email` Transit key"; `apps/core/internal/openbao/email_encrypt.go:12-14` pins it as a single
platform-wide key at `pii/keys/pii-email` with no tenant scoping; and
`apps/core/internal/authz/pii.go:81-83` says the port "computes **L3** AES-GCM ciphertext …
via the separate `pii-email` Transit key". So the two readings have very different consequences:

- **If L3 (`pii-email`, the only helper that exists).** Every `encrypted_email` in the repo goes
  through it — `authz/enrollment_bun.go:217`, `authz/enrollment.go:1221`,
  `server/enrollment_wiring.go:188`, `cmd/admin/b1.go:193`, `cmd/backfill-pii/main.go:551,592`.
  Then the tenant schema is a **storage** boundary, not a **key** boundary, and `:198`'s
  justification is **false**: one platform key decrypts every tenant's row, so a tenant-scoped
  ciphertext under L3 is not "not readable outside its tenant", and the "no cross-tenant
  correlator" argument does not distinguish Phase B from an anchor read on the key axis at all.
  `:720` is the reading that survives.
- **If L2 (the tenant's DEK).** Then Phase B is **not** "a schema addition behind the machinery".
  It requires, none of which is named or owned anywhere in the ADR: a new L2 **purpose** — L2's
  purposes are enumerated as "fixed and few (**identity**, storage, audit, booking)" at
  `crypto-layers.md:44`, and a PII/email purpose is not among them; a **DEK-based encrypt/decrypt
  helper**, which does not exist — `rg 'EncryptWithDEK|DecryptWithDEK|EncryptData|DecryptData' apps/core`
  returns **no matches** outside tests, and `openbao/kek.go` offers only `WrapDEKForPurpose`
  (`:89`), `UnwrapDEKForPurpose` (`:126`) and `ReadTRK` (`:171`), i.e. it wraps and unwraps a DEK
  but never encrypts data with one; and a **new write path in the enrollment ceremony**, because
  the only producer of a sealed address today is `authz/enrollment_bun.go:217` writing
  `public.users`. That is a `security`/`architect` key-management dependency with a
  `TKT-125` prerequisite, not a `database-lead` column.

**Required (one sentence, and it decides an owner):** state the key class unambiguously, and
make `:198`'s benefit claim and `:720`'s "same L3 key" agree with it. If L3, delete the
"not readable outside its tenant / no cross-tenant correlator" justification and say plainly that
Phase B's gain is **row locality inside the tenant boundary, not key separation** — which is
still a real gain and still the right ruling, because it is what makes the resolver a tenant-schema
read. If L2, name the purpose, the DEK path, the enrollment write path, and an owner, and record
that `tenant_template.invitations.encrypted_email` is **not** precedent for it (that column is
unpopulated, and the only sealed-invitation-address in the repo is `public.invitations` under L3).

**F1 — D1's `TriggerRef` union is not injective, because two of the saga's reason codes are
aliases of each other.** `apps/core/internal/booking/settlement.go:82`:

```go
// ReasonCancelByConsumer is a consumer cancelling their own booking.
ReasonCancelByConsumer = ReasonConsumerCancel
```

`ReasonConsumerCancel = "consumer-cancelled"` (`settlement.go:62`), so **both constants are the
same string.** The two emission sites therefore collide on the new discriminator:

| Site | Edge | `Reason` | `TriggerRef` under `:94-98` | Money |
| --- | --- | --- | --- | --- |
| `cancel.go:203-217` (`cancelFromPending`, `from: StatusPending`, `cancel.go:81`) | `PENDING → CANCELLED` | `consumer-cancelled` | `booking:{id}:cancelled:consumer-cancelled` | **none** (`refunds: false`) |
| `cancel.go:285-298` (`cancelFromHeld`, `from: StatusHeld`, `cancel.go:83`) | `HELD → CANCELLED` | `consumer-cancelled` | **`booking:{id}:cancelled:consumer-cancelled`** | **full refund + `RefundID`** (`refunds: true`) |

`{id}`, `Channel`, and `TemplateID` are identical for both (one "booking cancelled" template, which
`:101` itself says), so **the dedup key is identical.** `Reason` turns out to be exactly as
collapsing as the `EventID` B2 removed — the producer already documents why at
`service.go:594-596` ("a cancellation and the soft-lock compensation share it, because at most one
of them can happen per booking"), and the same at-most-one argument applies to `Reason` for this
pair. The union therefore does not do the one thing `:91` says it does ("carries the
discriminator"), and the pair it fails to separate is the paid cancellation that `:105` and `:116`
call "the single most consequential event a customer can receive".

**Severity, stated honestly:** not live data loss today, because the terminal CAS admits one
winner per booking (`saga.go:1176-1182`), so only one of the two ever fires for a given booking.
It is the same latent-versus-live status as round 1's B2. But the *fact map* differs between them
(`Refunded`, `RefundID` are on the wire per D7 `:448`), so if the refund-bearing notice is ever
told apart from the no-refund one, the discriminator has to come from somewhere D1 does not name —
and the durable key silently does not carry it.

**Required:** make the union injective over the six sites by adding the origin state to the
`cancelled` (and `expired`) arm — e.g. `booking:{id}:{to}:{from}:{reason}` — or state explicitly
that `From` is carried in the fact map rather than in `TriggerRef` and that the two cancellations
deliberately share one dedup key, with the reason they may. Either is one clause; what cannot stand
is a union described as carrying the discriminator that demonstrably does not distinguish a refund
from a no-refund.

#### Observations (non-blocking)

**F2 — D6's new 30-day purge bound is not reconciled with D4's reconciliation predicate, and
as written it inverts D4's own guarantee.** D4's predicate is "*CONFIRMED bookings with a due tier
and **no dispatch row for `(booking, template)`***" (`:299`), and limit 2 (`:308`) rests on the
dispatch row being permanent ("a `FAILED_TERMINAL` attempt **wrote** a dispatch row, so the pair is
marked dispatched and the query will never re-derive it"). D6 `:419` now purges the Intent row
**30 days** after its attempt reaches a terminal state. Past that point the predicate is true again
for any still-eligible booking, so the reconciler **re-derives a reminder the customer already
received**, once per 30 days. The same hole exists on the bus leg: D7 rules `MaxAge` **"> D6's
30-day retention"** (`:456`, restated at `:684`) with **explicit-ack at-least-once** (`:451`), so a
message redelivered after the purge has no Intent row to dedup against and mails again. `:419`'s
mitigation — "the reconcile-gap query must never read a purged row" — is the **opposite
direction**: it protects the query from the purge, not the notice from re-derivation.
Compatibility with the reminder horizon itself is **fine**: `ADR-007:721-737`'s tiers are
`24h` / `1h` / `15min` / `morning_of`, hours not days, so a 30-day retention is far longer than any
tier's horizon. The defect is the missing scope term, not the number. One clause fixes it — scope
the query to upcoming bookings (`slot_start >= now`, or equivalent), or keep the dedup key longer
than the row, or set `MaxAge` **at or below** the purge bound.

**F3 — two bounds in the new rate-limiting section are asserted rather than stated, in the section
that twice holds itself to exactly the opposite standard.** Rule 5 (`:685`) says "An in-memory
backlog with a **stated maximum depth**; at the ceiling, the attempt is `FAILED_TERMINAL` with
reason `backpressure-exhausted`" — and **states no depth.** The same section's rule 4 says a bound
being unstated is the defect it exists to prevent, and D5 `:361` says "**The bound is stated,
because 'bounded retry' without a bound is not a decision**". Rule 2's window is also unnamed:
ADR-028's `Window` comment makes the name part of the key (`""` = the sustained caller window,
`:w:burst` = burst), so "≤ 20 per tenant per minute" needs its window name and TTL to be
expressible through the un-widened `Incr`. Both are one-line additions.

**F4 — two locators name the wrong line for the claim, both in the same code block.** D3 rule 4
(`:224`) cites `journey/service.go:756-759` and D5's `ciphertext-null` row (`:357`) cites `:757-759`
for "a NULL `encrypted_email` is a fail-closed skip with a stderr note that names the invite id and
not the address". The stderr line that actually does that is **`:760`**; `:757-759` is
**comment-only** (`:756` is the `} else if len(cipher) == 0 {`). Correct range: `:756-760`. Cosmetic,
but the cited line is the one carrying the rule, and the ADR's own sweep result (`:917`) is scoped
to *in-range*, which is weaker than *the cited line says what the claim says* — worth stating, since
this is the second round in which a locator has been right about the file and wrong about the line.

#### What I confirmed and am not re-deriving

- **The meta-fact at `:611`/`:613` still holds after the fold.** `grep -rn "worker.New\|RegisterWorkflow\|RegisterActivity" --include='*.go' apps/core` returns **exactly four** hits: `booking/timer_test.go:113,117` (real) and `booking/workflow.go:76-78` (a doc comment). `wc -l apps/core/cmd/core/serve.go` → 12. **And the answer to "does `cmd/notify-relay` have a saga to consume" is yes, structurally:** the saga calls the `BookingEventSink` port inline (`saga.go:1189-1199`) and `notify-relay` is to be that port's first real implementation (`:434`), so it consumes the saga's own emissions and does not need a deployed Temporal worker. The gap `:470` already names — no outbox row, so a crash between the saga's emit and the durable dispatch row loses the trigger — is bounded and detected by `EventPending`, which is honest and unchanged.
- **D6's fact map is a design, not a schema,** so it survives `migration-policy.md` §1: §1's scope is "a ticket whose diff touches `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL in any form" (`migration-policy.md:8`), and the fact map is a closed enumerated field set per `template_id` with a registration-time no-PII rule (`:418`) plus a build-failing shape guard — **no** table, column, or DDL. The 30-day bound is a retention ruling on rows the *build ticket* creates, and that ticket cites §1.
- **D7's `AUDIT`-is-wrong-stream table is accurate on every row I checked**, and I re-derived each independently rather than trusting the sweep: `stream.go:11` `StreamName = "AUDIT"`, `:15` `[]string{"audit.>"}`, `:24-26` the 7-day default, `:32` `MaxAge`, `:33` `MaxBytes` 5GB, `:35` `Discard: nats.DiscardOld`, `:36` `Duplicates: 2 * time.Minute`, `:37` `Replicas: 1`. The `MaxAge: 7d + DiscardOld` argument is sound.
- **D5's classification is exactly-once over the closed vocabulary,** and `decrypt-failed`'s bound is stated: seven rows at `:353-359`, no code in two classes, with `≤3 attempts` + exponential backoff named at `:358` and the *reason* the retry is bounded stated at `:361` (Transit seal/unseal and rate limits are transient in the way a mail transport is not; a wrong key name would simply repeat) plus an alert on the **first** occurrence. `SUPPRESSED{recipient-unresolvable}` is classified at `:356` as `SUPPRESSED + alert`, non-recoverable by reconciliation, with its counter named as the signal that Phase B is still owed — that is the right classification and it is the one that makes Phase A visible rather than silent. **No defect here.**
- **All six emission sites are where `:101` and `:105` say, and each really emits** — re-verified: `saga.go:488-501` (`HELD → EXPIRED`, `ReasonHoldExpiry`, `Refunded` carried), `saga.go:1130-1142` (`PENDING → EXPIRED`, `ReasonPendingExpiry`, `Refunded` deliberately false), `saga.go:1301-1312` (`PENDING → CANCELLED`, `ReasonSlotLost`), `cancel.go:203-217`, `cancel.go:285-298`, `service.go:848-861` (with `confirmAction`/`rejectAction` at `service.go:704-715` giving `HELD → CONFIRMED`/`provider-approved` and `HELD → RELEASED`/`provider-rejected`, which the union's `confirmed`/`released` arms cover). All six are guarded by a terminal CAS, which is what keeps F1 latent.

#### Evidence run (read-only)

`000009:14` · `000025:41-44,77-83,117,121` · `000027:1-3` · `migration-policy.md:8` + §1 ·
`crypto-layers.md:26-27,44,86-87` · `anchor_test.go:37-43,109-143` · `email_encrypt.go:12-14` ·
`pii.go:81-83` · `openbao/kek.go:89,126,171` · `models/{tenant.go:89-108,162-170,211-235,244-249,387},
{tenant_identity.go:43-51,77-86,113-121,124-136,162-181},{membership.go:92-100},
{opaque_record.go:57}` · `authz/{bun_repo.go:290,enrollment_bun.go:217}` ·
`booking/{saga.go:70-90,488-501,1130-1142,1189-1199,1301-1312,1149-1156},
{settlement.go:56-82},{cancel.go:81-83,203-217,285-298},{service.go:569,592-614,618-623,704-715,848-861},
{authz.go:45-47},{workflow.go:76-78,190,509,578},{timer_test.go:113,117}` ·
`journey/{service.go:126,128-130,135-154,735-774,767,768,760},{email.go:12-14,24,53-54,68,71-75,83,92}` ·
`db/{setters.go:25-34,rls.go:91,doc.go:20-31,db_test.go:53-58}` ·
`audit/relay/{stream.go:10-40,nats.go:95,102}` · `cmd/{core/serve.go,audit-relay/main.go:26,76,99}` ·
`provision/provisioner.go:503` · `seed/store.go:151` · `server/enrollment_wiring.go:188` ·
`cmd/{admin/b1.go:193,backfill-pii/main.go:422-430,577-607}` · `ADR-007:721-737`,
`ADR-028:60-95` · `TKT-099:51,52`. **24 `path:line` citations spot-checked and re-derived; 2
locators found wrong (F4).** `git diff --stat` **and** `git status --porcelain` on
`TKT-144-booking-notification-channel.md` and `TKT-151-notification-transport-build.md` → **both
empty**: neither ticket was edited. No Go source, no migration, no `docs/architecture/` file, and
no status line was modified by this review.

### security — round 2 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `security`, second round, on the folded text. Same remit as round 1: the ADR's
  `security` tag and the routing rule at `docs/adr/README.md:10`. Not the author
  (`- **Author:** architect`).
- **Stamp:** `2026-10-06T01:03:23+08:00`, the exact system clock at the moment of writing
  (`date -Iseconds`).
- **Verdict:** **`security: CHANGES-REQUESTED`** — **unconditional**. **The D3 invert-branch stays
  PERMITTED and does not fire**; Q2 is not forced to in-app-only; no ruling's *direction* is
  overturned by anything below. Eight numbered items, six of them one-or-two-sentence text
  changes. I am not folding these to satisfy a box: `ACCEPT` must be unconditional to be worth
  anything, and three of these are defects in the text written *in response to* my round-1
  findings, which is exactly where a second pass earns its keep.
- **Scope of verification (round 2, re-derived from source, not from the ADR's prose):**
  `apps/core/internal/models/{anchor_test.go,membership.go,tenant_identity.go,opaque_record.go,public.go,tenant.go,models_test.go}`,
  `apps/core/internal/journey/{email.go,service.go}`, `apps/core/internal/db/{doc.go,setters.go,rls.go,db_test.go}`,
  `apps/core/internal/openbao/{email_encrypt.go,blind_index.go,transit.go,kid.go,kek.go}`,
  `apps/core/internal/authz/pii.go`, `apps/signal/src/lib.rs`,
  `apps/core/migrations/{000003,000011,000014,000025,000026}_*.sql`, `apps/core/go.mod`,
  `docs/adr/{README,ADR-001,ADR-017,ADR-025,ADR-026}*.md`,
  `docs/architecture/{tenancy-data,crypto-layers,rating-and-reviews,content-moderation,prod-hardening-full-stack,signup-fields,mfa,migration-policy}.md`.
  Evidence: `git ls-files --error-unmatch` run against all three allegedly-untracked sources.
  **No file was modified by this review except this block and the ticket's decision log.** My
  round-1 block at `:1382`–`:1829` and the architect's `## Response to review` at `:936`–`:991`
  are byte-untouched.

---

#### The anchor_test.go correction: the architect is right and I was wrong

**I concede this outright.** I verified all three legs of the correction independently before
accepting it, and the correction is right on every one.

| My round-1 phrasing | Verified reality | Who was right |
| --- | --- | --- |
| the tenant-scoped sealed column is blocked by a guard that "currently forbids" it | `anchor_test.go:37-43` `anchorAllowedColumns` is `{id, email_lookup, encrypted_email, created_at, updated_at}` — byte-for-byte the five Bun fields of `membership.go:95-99`, and `anchor_test.go:120` asserts `strings.Contains(table, "table:public.users")` before any column is compared. **The guard freezes `public.users` and nothing else.** | **architect** |
| the anchor guard would trip on the Phase-B column | `000025_tenant_identity.up.sql:41-44` forbids **specifically `email_lookup`** on `tenant_template.users`, and its stated reason is the byte-identical-HMAC-tag correlator. It says nothing about a ciphertext. | **architect** |
| the honest fix is blocked by accepted schema | `000025:121` is `encrypted_email BYTEA` on `tenant_template.invitations`, mirrored by `tenant_identity.go:173` (`EncryptedEmail []byte`). A tenant-scoped sealed address **is** already accepted schema. | **architect** |

**What survives of my round-1 change 1 is the finding, not the mechanism.** The defect — *no MVP
notification has a resolvable recipient today* — is real, and the architect adopted it as the
ruling (`:168`, `:190`, `:944`). My error was naming `anchor_test.go` as the blocking guard; the
guard that forbids the adjacent column forbids a different column for a different reason. **The
correction makes the fix cheaper, not larger**, and I say so: Phase B is one additive nullable
column on one tenant-scoped table plus one model field, not an ADR amendment to the anchor
doctrine. I also verified the architect's second correction — `backend-lead`'s join chain — and it
holds: `tenant_identity.go:77-86` calls the global `sub` "the shape forbidden here", and
`opaque_record.go:57` records the demotion ("serves operator/B1 verifiers only; C-side reads
`tenant_{id}.ident`"). That correction is not mine and I concur with it on the same evidence.

---

#### Rulings on the questions this round put to me

**"Is ship dark the right answer, or a comfortable way to avoid the hard decision?" — Ship dark is
right, and here is why it is not avoidance.** The test is whether the *alternative* was available
on the merits. It was not, and this is not a close call:

1. The alternative routes on `email_lookup` exact match, and **an address's blind index cannot be
   computed from a `sub`.** I verified this rather than accepting it: `blind_index.go:164`
   `BlindIndexEmailLookup(ctx, email)` → `computeHMAC(ctx, email)`; `:171`
   `BlindIndexOpaqueSub(ctx, email, tenantID)` → `computeHMAC(ctx, email[":"+tenantID])`. **Every
   function that can produce a tag relevant to the anchor takes the plaintext address as an
   input.** The one that takes a `sub` is `BlindIndexBootstrapSub(ctx, sub)` at `:183`, and it
   populates `bootstrap_sessions.sub_lookup` — a different column on a different table, with no
   path to `public.users.email_lookup`. **The claim is airtight**, and it is airtight *because the
   design forbids itself from carrying the address* — so unreachability is a consequence of the
   P4 decision, not luck.
2. Adopting it anyway would convert a **missing** capability into a **new named holder** of the
   one `ADR-025:63` records as an operator-trust residual.
3. A counted, alerted `SUPPRESSED` is strictly better than the anchor read on every axis that
   matters: no new capability, no new correlator, no plaintext, and the non-delivery is a number
   on a dashboard rather than a silent success — which is the precise defect of
   `SilentEmailSender.Send` (`email.go:83` returns `nil`, selected under the prod profile at
   `:92`), the posture the ADR rejects outright at `:375`.

**But the completeness-theatre charge has one legitimate edge, and it is item 3 below.** "Ship
dark" is only honest if the prohibition that keeps it dark is *mechanically* enforced. Today it is
prose (`:202` says so), which means a phase transition can be faked by a builder who reads the
anchor and gets a working send. **Ship-dark plus an unenforced prohibition is the one shape in
which this decision degrades into theatre**, so I rule the prohibition must become a build-failing
guard.

**Must the anchor-read prohibition become a build-failing guard? — Yes. Ruled, with the ADR's own
reasoning doing the work.** Three grounds, in order of weight:

- **The ADR set the standard itself, three paragraphs earlier.** `:231` establishes that this repo
  buys construction for PII-adjacent invariants — `lib.rs:18` (compile error), `models_test.go:69-71`
  (build-failing `reflect` scan), `anchor_test.go:109` plus its blindness check at `:135-143` — and
  names that standard the thing rule 2 "now takes". Rule 5 is the rule that makes the phase
  transition unfakeable. A design that applies its own just-adopted standard to three shape guards
  and not to the rule that governs *cross-tenant data access* has applied it selectively, and the
  selective application is on the highest-consequence rule.
- **The guard is trivially writable in the repo's own idiom — there is no interpretation to
  supply.** `models_test.go:69-71` already scans every `TenantModels()` member by `reflect` and
  fails the build; `anchor_test.go` already reflects a model and diffs it against an allowlist.
  The rule-5 guard is the same shape over a different set: scan `internal/notify`'s models, SQL
  string literals, and imports for `public.users`, `public.opaque_records`, `models.User`, and the
  `authz` anchor readers. Every one of those names is already a build-failing tripwire in some
  other test's idiom. **A guard that is easy to write and omitted is worse than one that is hard to
  write and demanded**, because the omission reads as a decision.
- **Without it, `notification_suppressed_total{recipient-unresolvable}` is not a control, it is a
  wish.** It fires when no recipient resolves. It does **not** fire when a builder resolves the
  wrong recipient successfully. The counter's whole value is that it is the *only* evidence of the
  Phase-A state — and an evidence channel that a successful anchor read silences is not evidence.

**Kill switch — is "default off under prod, no force override" fail-closed? — Substantively yes;
one word in the ADR contradicts it.** Verified `email.go:87-96`: prod profile returns
`SilentEmailSender` unless `CSPRNG_EMAIL_NOOP_FORCE=1`, and `:83` returns `nil` unconditionally.
Verified `prod-hardening-full-stack.md:361-362` verbatim ("SMTP stops sending invitation emails;
invitation creation (`201`) continues"). So the landed posture is fail-open *and* silent, and the
ADR's replacement — own switch, default off under prod, no `_FORCE` escape hatch — is the correct
shape, and forbidding `_FORCE` is right for the reason `:249` gives and that I confirm: an
overridable PII gate is not a control. **The defect is internal:** `:243` says fail-closed means "a
dispatch record in **`FAILED`**", while `:247` and `:345` classify the same condition as
**`SUPPRESSED{kill-switch-off}`**. Under D5's own table `FAILED` is **retried** with bounded
backoff (`:345`, `:358`). A PII switch whose off-state generates retry traffic is a small
fail-open: the operator disabled the decrypt and the system keeps asking. One word fixes it.

---

#### Changes requested

**1. Phase B's differentiator from the anchor read is false against the only sealing key in this
repo — the tenant-scoped *key* does not exist.** This is new, load-bearing, and it lands on the
reasoning the architect used to correct me. D3's Phase-B row adopts the tenant-scoped ciphertext
because (`:187`, `:198`) "a ciphertext sealed under the tenant's own key … is not decryptable
without that tenant's DEK" and "adds no cross-tenant correlator, because the ciphertext is not
readable outside its tenant". **No per-tenant email key exists.** The only sealed-address
implementation in the tree is a single **platform-global** Transit key:
`openbao/email_encrypt.go:15` `emailEncryptKeyName = "pii-email"` under `:14`
`emailEncryptMount = "pii"`, path `pii/keys/pii-email` (`:21-23`), and `EncryptEmail`
(`:59-75`) sends **only** `{"plaintext": …}` — **no `context`, therefore no AAD binding to a
tenant**, in contrast to `transit.go:200-208` `WrapDEK(slug, plaintextDEK, context)` and
`kek.go:99`/`:136`, which *do* bind `kid.String()` as Transit `context`. The per-tenant key
*grammar* exists (`kid.go:45` `tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`) but no code seals email
under it; `DeriveDEKWrappingKey` (`kid.go:207`) has no production caller
(`rg DeriveDEKWrappingKey apps` → the definition plus a `_test.go` copy).

So Phase B has two possible implementations and the ADR has ruled neither:

- **Reuse `pii-email`** → the column is tenant-*scoped* but the ciphertext is **platform-readable**,
  i.e. it has exactly the confidentiality profile of the `public.users` ciphertext it was chosen
  *over*. Phase B then delivers tenant-scoped *routing* and **not** tenant-scoped
  *confidentiality*, and `:198`'s stated differentiator is false.
- **Mint a per-tenant email DEK** → the property holds, and it is a **new** artifact with a
  `wrap_kid`, a rotation story, a per-tenant `context` binding, and a place in
  `key-hierarchy-lifecycle.md`. R11 (`:668`) currently assigns `database-lead` the **column** and
  nobody the **key**.

Required: name which. If Phase B is per-tenant-key, R11 gains a second owner and the key's custody
and rotation are named; if it is `pii-email`, `:187`/`:198` must be restated honestly — the
differentiator is then *"a tenant-schema read with no stored anchor↔tenant join"*, not
*"unreadable outside its tenant"*. **The second restatement is still a real win over the anchor**
(the routing is tenant-scoped and no join exists) — it just is not the win the ADR currently claims.

**2. Guard (b) is unsatisfiable as specified, so the load-bearing guard pair does not yet exist.**
The brief's question was direct, and the answer is **no**: the shape guard **will not** catch a
widened port that keeps a `to string`. Guard (b) fails on "any exported function or method outside
the one decrypt owner whose signature accepts or returns a plaintext address as a `string`", and
its blindness check requires that "a permitted non-address `string` parameter is **must** not be"
flagged. **Go reflection cannot satisfy both.** `Send(ctx, to, subject, body string)`
(`email.go:53-54`) is four `string`s in one parameter list, and nothing in the type system
distinguishes the address from the subject line. A mechanical predicate is therefore forced into
one of two broken forms: key on the **parameter name** `to` — a naming convention, defeated by
renaming it to `r`, which is precisely the "construction pretending to be a rule" defect rule 2 was
rewritten to kill — or key on the **type** `string`, which flags `subject` and `body` too and so
fails its own stated mutation check. **This is a specification defect in the section written
because of my round-1 change 2, and it is the same defect wearing a different hat.**

Required, and it is small: make the recipient cross as a **distinct named type**, not as a
`string` that happens to be an address. One sentence in rule 2 — *"the recipient crosses the port
as `notify.Recipient`, a struct with unexported fields and no `String()` method; a `string`
parameter at the recipient position is forbidden"* — converts guard (b) from a name heuristic into
a real type-identity check, which is **exactly the `anchor_test.go:37-43` shape**: compare type
identities against an allowlist, not names against a list. The blindness check then becomes
satisfiable and meaningful, because a synthetic type carrying a `string` where a
`notify.Recipient` belongs is detectable by type, not by guesswork.

**3. Rule 5's anchor-read prohibition must become a build-failing guard, with its own blindness
check — this is my ruling on the ADR's own concession at `:202`.** Grounds are in the ruling above.
Required: a fourth guard row, "no anchor read", failing the build when `internal/notify` (or any
non-decrypt-owner package) references `public.users`, `public.opaque_records`, the `models.User`
anchor type, or an `authz` anchor reader — in a model, a SQL string literal, or an import — with
a blindness check asserting the guard **must** flag a synthetic anchor reference. **Until it
lands, rule 5 is the only rule in D3 expressed as a comment, and it is the one whose violation is a
disclosure incident** (`TKT-144:48`: "a wrongly-sent cross-tenant notice is a disclosure
incident").

**4. `:243` contradicts `:247` and `:345` on what the kill switch's off-state *is*.** `:243` says
"a dispatch record in `FAILED`"; `:247` says `SUPPRESSED{kill-switch-off}`; `:345` classifies
kill-switch-off as `SUPPRESSED`. D5's table makes `FAILED` **retryable** (`:345`, `:358`), so the
`:243` reading has a PII switch generating bounded retry traffic after an operator disabled the
decrypt. One word: `FAILED` → `SUPPRESSED{kill-switch-off}`, consistent with the two other sites.

**5. `subject-ref` is not covered by the log/trace/metric hygiene rule, and it is the value most
likely to be logged.** D6's hygiene rule (`:411`) bars rendered bodies, addresses, and
template-substituted strings — all correct, and all *post-resolution* values. It does not name the
**recipient handle**, which is what a notice is *keyed* on and what D4's reconciliation query and
D5's operator replay both need in order to find a notice. The corpus's own position is that
`sub`-bearing values are deliberately kept out of log-safe identifiers: `ADR-026:109` makes `{kref}`
random "precisely so the kid carries **no per-person correlator**", and `ADR-025:89` holds
`signer_kid` "routing-only, never an identity correlator". **A `(tenant, subject-ref)` tuple in an
operator-replay log line is a stable per-person correlator, and the replay path is exactly where it
will appear.** Required: extend `:411`'s rule to name `subject-ref` and the operator replay path
explicitly. This is the last item on my round-1 missed-items list that is not yet discharged; bearer
capabilities (`:109`), retention (`:419`, 30-day bound + purge-as-design), and the fact map
(`:413-420`, closed schema + field-level no-PII + machine-valued) **are** discharged and I confirm
them.

**6. D8's sweep rule derives `search_path` from a stored column nobody validates against
`SchemaName`.** `:505` is right that `public.tenants` carries `schema_name` so the sweep needs no
composition of its own — and `:508`'s one-`WithSearchPath`-per-tenant-derived-from-the-row
invariant is the right shape and I uphold the bounding. The gap: `WithSearchPath` takes a
**caller-supplied schema string** (`db/doc.go:20-31` — "the schema the caller named", not "the
tenant the caller is authorised for"), and rule 4's invariant derives that string from
`tenants.schema_name`, **not** from `models.SchemaName(tid)` (`tenant.go:244-249`, which
`ValidateTenantID`s the identifier first). `public.go:63` shows `schema_name` is a plain stored
column. **So the sweep would `SET LOCAL search_path` to whatever that column says, with no check
that it equals `tenant_{tid}`.** I am explicit that this is defence-in-depth and not a live
exploit — the column is written by the provisioner, not by tenant input, and I found no path that
lets a tenant write it. But the ADR's own rule 5 makes an anchor read *terminal* on the strength
that a boundary crossing is detectable; a sweep whose target schema is unvalidated makes the same
class of mistake one column away. Required: one sentence — the sweep MUST assert
`schema_name == SchemaName(tid)` and refuse the row otherwise, which is also the cheap defence
against a drifted or restored-from-backup row.

**7. D9's visibility rule leaves the oracle open through *differencing* two counters.** The
per-signal split at `:542-548` is right and I confirm it closes the direct oracle — terminal-class
reasons operator-only, `reason` aggregated for tenants, `pending_gauge` explicitly fine, and the
underlying rule at `:550` ("may never expose a fact about the shape of a person's identity row") is
the right sentence. The residue: `notification_attempt_total{…, outcome}` is **tenant-visible as
written** (`:545`) and `outcome` includes `SUPPRESSED`, while `notification_suppressed_total{reason}`
is split so that only `{consent-withdrawn, kill-switch-off}` are tenant-visible. A tenant reading
**both** counters can subtract: `attempt_total{outcome=SUPPRESSED} − suppressed_total{consent-withdrawn}
− suppressed_total{kill-switch-off}` is a count of identity-row-shaped suppressions. That is a
count, not a per-subject oracle, and it is a weaker leak than the one round 1 found — but it is the
same failure mode re-entering through a second counter, and `:550`'s rule already forbids it.
Required: state that the two counters are not independently readable by a tenant, or fold
`SUPPRESSED` out of the tenant-visible `outcome` set. One sentence either way.

**8. Two citation slips in the new D8 actor text, plus one framing clause in D10.** `:505` cites
`public.go` `:63` for `schema_name` — `:63` is `Name string`; `SchemaName` is `:64`. `:505` also
cites `:74` for `deleted_at` — `:73`. Both claims are true, both locators are off by one, and both
are in text added this round, so the "0 out of range" sweep did not catch them because the *lines*
exist. Separately, D10's three re-grounding sources are all **internal architecture documents, not
compliance authority** (`tenancy-data.md:89`, `rating-and-reviews.md:273`,
`content-moderation.md:983` — I verified all three resolve and say what is claimed, and
`git ls-files --error-unmatch` confirms `compliance-readiness.md`, `signup-fields.md`, and
`mfa.md` are all untracked, so the disclosure is accurate and complete). **My round-1 assessment
stands: the re-grounding is adequate** — three tracked sources in the same register, and the design
is consent-ready regardless. But one clause should say so, so no future reader treats
`tenancy-data.md:89` as a regulatory analysis rather than an internal-consistency ruling.

---

#### Per-item disposition of my nine round-1 changes

| # | Round-1 change | Disposition | Evidence |
| --- | --- | --- | --- |
| 1 | No resolvable recipient; `encrypted_email` is not in tenant scope; no anchor↔tenant join by design | **Addressed — direction changed.** The finding stands and is now the ruling (`:168`, `:190`, `:944`). **My mechanism was wrong** and the architect's correction is right: `anchor_test.go:37-43` freezes `public.users`, `000025:41-44` forbids `email_lookup` specifically, and `000025:121` already licenses the pattern. | `anchor_test.go:37-43,109-126`; `membership.go:95-99`; `000025:41-44`, `:121`; `tenant_identity.go:173` |
| 2 | Rule 2 is unimplementable as written; restate it as a build-failing guard plus a blindness check | **Partially addressed.** The reframing is right and the standard is right (`:227-239`, and the Consequences bullet). **Guard (b) is unsatisfiable as specified** — see change 2. | `anchor_test.go:135-143`; `lib.rs:18`; `models_test.go:69-71`; `email.go:53-54`, `:71-75`; `journey/service.go:126` |
| 3 | `ciphertext-null` and `decrypt-failed` unclassified; reconciliation cannot rescue either | **Addressed.** Every closed code is classified exactly once with a bound and a recoverability column (`:351-359`), `decrypt-failed` is retryable ≤3, `ciphertext-null` is terminal+alert, and "late, never absent" is correctly narrowed to the trigger (`:308`). | `journey/service.go:757-759` (the domain-row re-read that makes the landed case converge and has no booking analogue) |
| 4 | D8 rules notice *state*, never the *actor*; no tenant enumeration mechanism exists | **Addressed, with one gap.** Five things now named (`:503-509`) and the bounding is adequate. The gap is the unvalidated `schema_name` — change 6. | `public.go:63-64,73`; `tenant.go:244-249`; `db/doc.go:20-31`; `migration-policy.md` §1 |
| 5 | `mfa.md` is a category error for SMS; "stable under either answer" does not extend to SMS | **Addressed.** Basis corrected to `email.go:24` (verified: the package header lists "SMS channel" among its own follow-ups), and the second-kill-switch / `pii-phone` consequence is recorded (`:150`). | `journey/email.go:22-25`; `docs/architecture/mfa.md:50-51` (untracked, superseded anyway) |
| 6 | "Default off under prod" ships dark, makes prod the untested posture, and a `_FORCE` override must be forbidden | **Addressed, with one internal contradiction.** All three consequences are now stated (`:245-249`) and the `_FORCE` prohibition is right. The contradiction is `:243` vs `:247`/`:345` — change 4. | `email.go:87-107`, `:83`, `:92`, `:12-14`; `prod-hardening-full-stack.md:361-362` |
| 7 | Durable fact map is an unbounded retention surface and D6 rule 3 contradicts itself | **Addressed.** Closed enumerated per-template schema, field-level no-PII rule, machine-valued payload, 30-day bound, purge as design, and D7 reconciled (`:413-420`). | `architecture.md:130`; `bookingconfig/allowlist.go:129-173` |
| 8 | `reason` on a `kid`-labelled counter is a per-tenant enumeration oracle | **Partially addressed.** The visibility rule is the right sentence (`:536-550`) and closes the direct oracle; differencing across two counters re-opens a weaker one — change 7. | `signup-fields.md:147` (untracked); tracked twins `crypto-layers.md:86-87`, `tenancy-data.md:103-104` both verified |
| 9 | Three off-by-one citations | **Addressed.** `docs/adr/README.md:53,55` verified, `ADR-001:134,168` verified, `mfa.md:50-51` verified. Two *new* off-by-ones appear in text added this round — change 8. | as cited |

**Also confirmed discharged, not previously itemised:** bearer capabilities ruled with the
invitation carve-out (`:109`, `ADR-025:69`, `000025:117`); retention bounded and purge made design
(`:419`); the fact map's field-level no-PII rule (`:418`); the unlinkability claim — a per-tenant
notice row keyed `(TenantScope, subject-ref)` introduces **no** correlator, because `sub` is
tenant-local by construction and never recycled (`ADR-017:49,69`, both verified `RATIFIED`;
`ADR-026:125`, `:109`). **One caveat now attaches to it**, and it is change 1: the *row* is safe,
but Phase B's *ciphertext* is only unreadable-outside-its-tenant under a per-tenant key that does
not exist.

**And the ruling I gave in round 1 is unchanged and does not reopen:** the D3 invert-branch is
**PERMITTED**. The construction standard this ADR now adopts (`anchor_test.go:135-143`) is the
reason, and it is the reason the branch's premise was false about *this* repo. Nothing in this
round asks for in-app-only, nothing defers email, and Q2 remains product's.

---

#### Path to ACCEPT

Changes **2**, **3**, **4**, **6**, **7** and **8** are one-or-two-sentence text changes — a
sentence in rule 2 requiring a named recipient type, a fourth guard row plus its blindness check,
one word at `:243`, one sentence on `schema_name` validation, one sentence on counter
independence, and two locator fixes. Change **1** is a decision, not a sentence: name Phase B's
key, and either assign it an owner or restate the differentiator honestly. **None of the eight
requires overturning a ruling's direction**, and I will return plain `ACCEPT` on the folded text
once they are in. **The ADR stays `draft`; this review does not flip the status line.**

### security — round 3 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `security`, third round, on the round-3 folded text. Same remit as rounds 1 and 2: the
  ADR's `security` tag and the routing rule at `docs/adr/README.md:10`. Not the author
  (`- **Author:** architect`).
- **Stamp:** `2026-10-06T01:49:47+08:00`, the exact system clock at the moment of writing
  (`date -Iseconds`).
- **Verdict:** **`security: CHANGES-REQUESTED`**. **The D3 invert-branch stays PERMITTED and does not
  fire**; Q2 is not forced to in-app-only; no ruling's *direction* is overturned by anything below.
  Four items. **Three of the four are residuals inside the folds of my own round-2 items**, and one is
  a locator class that two prior rounds each half-caught.
- **What this round is, in one sentence:** the architect's fold is *substantively* right and I have
  verified it against source rather than against the disposition table — but a fold that lands in the
  right direction and then asserts a closure its own arithmetic contradicts is the exact shape I named
  in my round-2 preamble ("**three of these are defects in the text written *in response to* my
  round-1 findings, which is exactly where a second pass earns its keep**"). Applying my own test a
  second time, without softening it, is what produces this verdict.
- **Scope of verification (round 3, re-derived from source):**
  `apps/core/internal/openbao/{email_encrypt.go,blind_index.go,transit.go,kek.go,kid.go}`,
  `apps/core/internal/authz/{pii.go,b1.go,enrollment_bun.go,bun_repo.go}`,
  `apps/core/internal/models/{anchor_test.go,tenant.go,tenant_identity.go,public.go,models_test.go}`,
  `apps/core/internal/db/doc.go`, `apps/core/internal/journey/{email.go,service.go}`,
  `apps/core/migrations/{000025_tenant_identity.up.sql,000026_pending_admin_invites.up.sql}`,
  `docs/architecture/crypto-layers.md`, `docs/adr/{ADR-025-tenant-isolated-identity.md,ADR-026-recording-key-hierarchy.md}`,
  `apps/signal/src/lib.rs`. Tracked-ness re-verified with `git ls-files --error-unmatch`.
  **No file was modified by this review except this block and the ticket's decision log.** My round-1
  (`:1589`) and round-2 (`:2325`) blocks, `backend-lead`'s two, and both `## Response to review`
  sections are byte-untouched.
- **Citation discipline, per the remap's own rule:** I cite the architect's prose **by heading**, not
  by line, because those numbers are mutable and the remap says so. Every code locator is `path:line`
  against a file that is not under revision.

---

#### My round-2 checklist, rebuilt from my own block and verified item by item

Built from the eight numbered "Changes requested" in my round-2 block, not from the disposition table —
including the two items the delegation brief to the architect dropped (**change 2**, guard (b)'s
unsatisfiability, and **change 4**, the `:243` `FAILED`-vs-`SUPPRESSED` contradiction). The architect
recovered both by reading my block instead of the summary, and I confirm all thirteen of its rows were
folded.

| # | My round-2 item | Discharge verdict | What I verified, and how |
| --- | --- | --- | --- |
| **1** | Phase B's key class is self-contradictory; the "not readable outside its tenant" differentiator is false. **Name the key; assign an owner or restate honestly.** | **DISCHARGED IN FULL — and the ruling is correct** | All four records re-read: `openbao/email_encrypt.go:14-15` (`emailEncryptMount = "pii"`, `emailEncryptKeyName = "pii-email"`), `:21-23` (`EmailEncryptKeyPath`, no tenant segment); `:59-75` (`EncryptEmail` posts `{"plaintext": …}` and nothing else — **no `context`, therefore no tenant AAD**), contrast `openbao/transit.go:200-208` and `openbao/kek.go:99`/`:136` which do bind `kid.String()` as Transit `context`. Doc comments: `authz/pii.go:81-83` ("computes **L3** AES-GCM ciphertext…"), `cmd/admin/b1.go:187-188` ("seals the folded email to **L3**…"). Schema record: `migrations/000026_pending_admin_invites.up.sql:45-47` ("ciphertext = the **L3 `pii-email` payload**"). The L2 reading is genuinely **unavailable, not merely unbuilt**: `crypto-layers.md:44` fixes L2's purposes at four and email is not among them; `openbao/kek.go:89`/`:126`/`:171` wrap/unwrap/read but never encrypt data, `rg 'EncryptWithDEK\|DecryptWithDEK\|EncryptData\|DecryptData' apps/core` → **no matches**, and `openbao/transit.go:314`'s tenant-TRK `Encrypt` is forbidden as a data path by `crypto-layers.md:46-47` and has only a `_test.go` caller; the sole producer of a sealed address is `authz/enrollment_bun.go:217`. `kid.go:207`'s `DeriveDEKWrappingKey` has no production caller (definition + one `_test.go` copy). Ownership is re-assigned: **R11b → `security`**, R11 scoped to the column. **Fully discharged** |
| **2** *(brief dropped)* | **Guard (b) is unsatisfiable in Go reflection** — flag `string` params or don't; four `string`s in one list, nothing distinguishes the address from the subject. Required: a named recipient type. | **DISCHARGED IN FULL, and it closes the hole** | Rule 2 now names `notify.Recipient` — a struct with unexported fields and **no `String()`** — and the narrative states the mechanism as a **type-identity allowlist**, which is `models/anchor_test.go:37-43`'s exact shape (I re-read it: `anchorAllowedColumns` is the five-column list, compared against reflected Bun tags). **Satisfiable in Go reflection: yes**, and I traced why. The guard's FAIL condition degenerates from "detect a semantic property" to "detect a deviation from a frozen expectation": with the recipient's type pinned to `notify.Recipient`, a widened `Send(ctx, to string, …)` **cannot be a legal signature**, so the guard compares reflected signatures against the allowlist — `anchor_test.go:37-43` verbatim — and the blindness check's two halves become simultaneously satisfiable (a synthetic type carrying a `string` where a `notify.Recipient` belongs deviates and **must** flag; `subject`/`body` are *in* the allowlist and **must not**). `additionally, no String()` means an address cannot be laundered back into a `string` at all. **This is the check I ran and it passes.** See §"guard (b) satisfiability" below for the one caveat |
| **3** | **Rule 5's anchor-read prohibition must become a build-failing guard** with its own blindness check. | **PARTIALLY DISCHARGED — the guard exists and the blindness check is real; the FAIL predicate is incomplete. Change 1 below** | Guard (d) exists as the fourth row of the construction table, with the ruling recorded as mine rather than the author's. **Writable in the repo's `reflect`-scan idiom: yes** — the mechanism is a scan over `internal/notify`'s models, SQL literals and imports, which is `models/models_test.go:69-71`'s shape (I re-read `:69`), and the blindness check is `anchor_test.go:135-143`'s shape verbatim (`withSub := append(…, "sub")` **must** flag; a legitimate shape **must not**). **But the four reference forms it enumerates are not exhaustive, and I found the bypass — change 1** |
| **4** *(brief dropped)* | **`:243` says `FAILED`; `:247`/`:345` say `SUPPRESSED{kill-switch-off}`. `FAILED` is retried under D5's own table, so the off-state was a small fail-open.** | **DISCHARGED IN FULL** | Every site now reads `SUPPRESSED{kill-switch-off}`: the switch section ("no send plus an alert plus a dispatch record in **`SUPPRESSED{kill-switch-off}`**… **`FAILED` is not the word here, and the first revision used it at this site alone**"), the day-one consequence ("every prod notice is `SUPPRESSED{kill-switch-off}`"), and D5's classification table's `kill-switch-off` row ("deliberately **not** retried, which is why the off-state is `SUPPRESSED` rather than `FAILED`"). I grepped the whole architect prose for the word: the only two remaining occurrences of the old reading are inside **reviewer blocks** — my own round-2 text quoting the defect — which are append-only and correctly describe the pre-fold text. **It was a fail-open and it is now fail-closed** |
| **5** | `subject-ref` is not covered by D6's hygiene rule, and it is the value most likely to be logged (operator replay). | **DISCHARGED IN FULL** | The rule is extended and names both paths explicitly: **`subject-ref` never appears in any log, metric label, trace, span or error, in the operator replay path included**, with replay re-keyed on D1's opaque four-part tuple; plus a named obligation on D4's reconciliation query ("a gap is reported per `(booking, template)`, never per subject"). Both supporting citations verified: `ADR-026:109` ("`{kref}` is random **precisely so the kid carries no per-person correlator**") and `ADR-025:89` ("`signer_kid` is routing-only, never an identity correlator") |
| **6** | D8's sweep derives `search_path` from a stored `schema_name` nobody validates against `SchemaName`. | **DISCHARGED IN FULL** | "**Required: the sweep MUST assert `schema_name == SchemaName(tid)` and refuse the row otherwise** — not log-and-continue." Verified the ground truth: `models/public.go:64` is `SchemaName string`, `:63` is `Name string`; `db/doc.go:20-31` is the caller-supplied-schema contract ("the schema the caller named"); `models/tenant.go:244-249` is `SchemaName` with `ValidateTenantID` first. Recorded as defence-in-depth and explicitly not a live exploit, which is the correct severity |
| **7** | **D9's oracle re-opens by differencing two counters.** Required: state they are not independently readable, **or** fold `SUPPRESSED` out of the tenant-visible `outcome` set. | **PARTIALLY DISCHARGED — the fold is applied; the closure it claims is false on the ADR's own arithmetic. Change 2 below** | The label fold is in place and `notification_suppressed_total`'s split is unchanged. The two lines that justify it do not hold. Full enumeration and refutation below |
| **8** | Two off-by-one citations (`public.go` `schema_name` `:63`→`:64`, `deleted_at` `:74`→`:73`) plus one D10 framing clause. | **DISCHARGED IN FULL for what it named** | `models/public.go:64` = `SchemaName string` and `:73` = `DeletedAt` — both confirmed by reading the lines, and the range tightened to `:57-74` which brackets `type Tenant struct { … }` exactly. D10 now says **in the text** that its three sources are "internal architecture documents, **not compliance authority**". **But a *third* wrong locator of the same class surfaced that this item did not name — change 4, and it is mine** |

**Summary: 6 of 8 fully discharged, 2 partially (items 3 and 7).** Both partials are in text written *this
round in response to those items*, which is the test my round-2 preamble set and which I am not
softening now.

---

#### Phase B's key class: I accept the deleted confidentiality claim

**Ruling: the claim was false, deleting it is correct, and this is not the architect escaping a hard
problem — I checked for that specifically.** The question a deletion-only fix invites is whether a
*true* claim was removed to avoid building an L2 path. Three things answer it:

1. **The claim was false against the tree, four times over.** One key, no tenant segment in its path,
   and `EncryptEmail` sends no `context`, so there is no tenant AAD to bind. A ciphertext that one
   platform key reads for every tenant cannot be "not readable outside its tenant". Every record that
   described it agreed, including the migration that stores the payload verbatim.
2. **The L2 reading is unavailable, not deferred.** It needs three artifacts, and I verified each is
   absent rather than merely unwired: a new L2 **purpose** (`crypto-layers.md:44` fixes four, email not
   among them); a **DEK-based encrypt/decrypt helper** (`kek.go` wraps and unwraps only — the grep for
   any such helper returns nothing, and the nearest existing thing, `transit.go:314`, is forbidden as a
   data path by the layer doc itself); and a **new enrollment write path** (the sole sealed-address
   writer today is `enrollment_bun.go:217`). "Unavailable" is the honest word, and it is why R11b is a
   named deferral with an owner rather than a scope line in someone else's ticket.
3. **The surviving claim is true, and it is the one that matters.** Unlinkability rests on the
   **absence of a stored anchor↔tenant join**, not on key separation — `migrations/000025_tenant_identity.up.sql:41-44`
   ("duplicating the tag per tenant would persist a cross-tenant correlator; **no stored anchor↔tenant
   join exists by design**") and `models/tenant_identity.go:43-51` ("**the absence of the link IS the
   unlinkability property**"), reinforced by `ADR-026:125` (every `user_id` is the tenant-local `sub`;
   "global/email identifiers correlate tenancies at rest (backups included)") and `ADR-025:89`. **Key
   separation and join-absence are independent properties, and this design only ever needed the
   second.** Deleting the first claim removes an assertion the code cannot support; it does not remove
   a capability the code had. **Phase B still delivers something real** — a tenant-schema read inside
   the tenant's own transaction, which is what makes "the worker is not a second boundary" true by
   construction instead of by assertion, and that reason needs no key.

**On `tenant_template.invitations.encrypted_email` as precedent — I agree with `backend-lead`'s split,
and the split is the whole answer.** It is precedent for **the column only**. I re-verified all three
legs: `migrations/000025_tenant_identity.up.sql:121` is `encrypted_email BYTEA` on
`tenant_template.invitations`; `models/tenant_identity.go:166` says "**No code populates this table yet
— model + table only**", and `:173` mirrors it in the model; and the **only** invitation-address writer
in the tree is `authz/bun_repo.go:290`, whose `INSERT` names `public.invitations` under the platform L3
key. A column with no writer and a key with one writer are different objects, and "precedent for the
column, aspiration for the key" is exactly right. The ADR's own sentence lands it correctly: "the
precedent licenses DDL and nothing about custody."

---

#### Guard (b) satisfiability — the trace, and the one caveat

Because this was the item the delegation brief dropped, I traced it rather than accepting the label.
The mechanism is a **frozen expectation**, not a semantic detector, and that is what makes it work:

- The recipient's type is pinned to `notify.Recipient` with **unexported fields and no `String()`**.
  So the set of ways an address can cross a signature is closed by the type system, and the guard's job
  is to check that nothing has widened away from the frozen set — reflect each exported function,
  compare its parameter types against an allowlist. That is `anchor_test.go:37-43`'s shape exactly.
- **Blindness check, both halves, simultaneously satisfiable.** The synthetic type carrying a `string`
  where a `notify.Recipient` belongs is a *deviation from the allowlist* — flagged by comparison, not by
  guesswork. The permitted non-address `string` parameters (`subject`, `body`) are *entries in* the
  allowlist — not flagged, because they were never candidates. **Both halves are true at once, which is
  what was impossible under the string-parameter version.**
- **It closes my hole.** My round-2 complaint was that a widened port keeping `to string` survives any
  predicate. Under the frozen-allowlist form it cannot: `Send(ctx, to notify.Recipient, subject, body string)`
  is legal, `Send(ctx, to string, subject, body string)` is a diff against the allowlist and fails the
  build. And `journey/service.go:126`'s existing seam — `DecryptEmail func(ctx, ciphertext string) (string, error)`,
  which I re-read and which is exactly the shape rule 2 forbids — is inside the boundary the guard
  polices.
- **The one caveat, stated because a guard with an unstated limit is the defect I keep raising:**
  a *frozen allowlist* is a maintenance obligation, not a proof. Adding a legitimate exported function
  to `internal/notify` requires touching the allowlist, and the ADR does not say the widening must be
  an ADR-level decision the way `anchor_test.go`'s own comment says it is. **One clause** ("widening the
  frozen set is an ADR-level decision, not a code tweak", quoted from the precedent) closes it. **I am
  not requesting this as a change** — it is a strengthening, the guard is specified well enough to build,
  and withholding an ACCEPT over it would be the theatre I object to in others.

---

#### The metrics enumeration: the oracle survives the fold

The brief asked me to enumerate the metrics myself and try to break the closure. I enumerated the
**tenant-readable label space** as D9 defines it, then tried every linear combination.

| Signal | Tenant-readable labels after the fold |
| --- | --- |
| `notification_attempt_total{channel, template_id, outcome}` | `outcome ∈ {DELIVERED, FAILED, OTHER-SUPPRESSED}` |
| `notification_failure_total{channel, reason}` | `reason ∈ {transient, suppressed}` |
| `notification_pending_gauge{channel}` | tenant-visible, no `reason` |
| `notification_suppressed_total{reason}` | `reason ∈ {consent-withdrawn, kill-switch-off}` |
| `notification_reconcile_gap_total` | operator-only |

`notification_pending_gauge` carries no `reason`, so it contributes nothing to any combination;
`reconcile_gap_total` is operator-only, so the combination space is the four rows above. The only
identity-shaped quantities a tenant can form are these:

```
R := attempt_total{outcome=OTHER-SUPPRESSED}
      − suppressed_total{reason=consent-withdrawn}
      − suppressed_total{reason=kill-switch-off}
```

**`R` is well-formed, and it is a count of identity-row-shaped suppressions.** The fold does not change
this by one unit. `OTHER-SUPPRESSED` is *defined* by the ADR as "a single coarse suppression bucket that
is the sum of **all** suppression classes", and the two reasons subtracted from it remain tenant-visible
by the `suppressed_total` split row. Renaming the label value preserves the quantity exactly — which is
precisely why the ticket's own rejected-alternatives cell says the coarse bucket was chosen because
"**the coarse bucket preserves the arithmetic**". Preserving the arithmetic is what keeps the subtraction
well-formed. So the three sentences that justify the fold do not hold:

- "**the tenant-visible label set is closed so the subtraction is not well-formed**" — it is well-formed.
- "**no combination of tenant-readable labels isolates a class the visibility rule keeps operator-only**"
  — the remainder is the *sum* of the two classes the rule keeps operator-only (`recipient-absent` +
  `recipient-unresolvable`), which is the same leak I named, arrived at by the same subtraction.
- The cost analysis ("a tenant admin loses the ability to distinguish its own consent suppressions from
  platform suppressions") describes a bucket that is already two-thirds decomposable by the tenant's
  own counters. That is not a cost; it is the residual.

**Severity, stated honestly so this is not over-read.** `R` is a **per-tenant aggregate with no
per-subject resolution**, exactly as I said in round 2 — a tenant learns "some fraction of my notices
hit subjects with a missing or NULL-encrypted address", not "subject X is absent". Under Phase A it is
also near-worthless to an attacker, because every enrolled-recipient booking notice emits
`recipient-unresolvable` by rule and the tenant already knows how many notices it caused. **So the leak
is weak; what is not weak is that the ADR records it as closed.** A reviewer, an operator, and a future
builder all read that subsection as the oracle-closure proof, and it is a closure the ADR's own numbers
refute. Two honest fixes exist and both are one sentence: either record `R` as an **accepted, bounded
residual** and say why a per-tenant aggregate is not an identity-row fact (and note that under Phase A it
is predictable), or make the tenant's suppression view genuinely non-decomposable — drop the suppression
bucket from the tenant-visible `outcome` set, or expose `suppressed_total` to tenants as **one
undifferentiated bucket with no `reason` label**. The second makes the subtraction `S − S = 0` and is the
only form that survives a test.

**And a second, independent gap in the same split, which the fold did not touch.**
`notification_failure_total`'s visibility cell states a rule and an enumeration that disagree about
exactly one code. The rule: "**Terminal-class reasons are operator-only** (`cross-tenant`,
`template-unknown`, `ciphertext-null`, `backpressure-exhausted`)". The enumeration: "**the tenant sees
`{transient, suppressed}`**". D5's canonical vocabulary is ten slugs. `decrypt-failed` is in **neither**
set — it is `RETRYABLE → FAILED_TERMINAL`, so it is not terminal and therefore not operator-only by the
stated rule, and it is neither `transient` nor `suppressed`. **The split does not determine the
implementation for that code, and the two readings differ enormously:** implement the rule literally and
`decrypt-failed` is tenant-visible; implement the enumeration and it is silently withheld. That code is
not a neutral leftover — `:662`'s own rule forbids a label that answers "**did it decrypt?**", and
`decrypt-failed` per subject answers precisely that, about a *different* identity-row property from
`transient` (a ciphertext that exists and did not unseal, versus a transport that refused). **Name it:
operator-only, or aggregated into `transient`.** One clause.

---

#### Changes requested

**1. Guard (d)'s FAIL predicate does not cover the bypass the repo's own idiom makes easiest, so the
builder I named in round 2 can still resolve the wrong recipient — silently and successfully.**

Guard (d) fails the build when `internal/notify` (or any package outside the decrypt owner) references
**`public.users`**, **`public.opaque_records`**, the **`models.User`** anchor type, or an **`authz`** anchor
reader — in a model, a SQL string literal, or an import. Four forms. **The bypass names none of them:**

```go
// a builder's minimal edit — the repo's own tenant-scoping idiom, pointed at public
db.WithSearchPath(ctx, "public", func(tx *sql.Tx) error {
    row := tx.QueryRow(`SELECT encrypted_email FROM users WHERE email_lookup = $1`, tag)
    ...
})
```

No `public.users` in the literal, no `models.User`, no `authz` import. It trips nothing in the predicate
as written, and the guard's blindness check would not catch it either — the synthetic case in the check
is an *anchor reference*, and this is an anchor read that contains no reference the predicate recognises.
This is not a contrived shape: `WithSearchPath` is the seam every tenant-scoped handler in the repo uses,
and "point it at `public`" is the smallest possible edit to it. The ADR itself identifies that property
as the security-sensitive one — D8's sweeping-actor rule: "`WithSearchPath` takes a **caller-supplied**
schema string, so its structural property is 'every query in the tx resolves under **the schema the caller
named**' … **authorisation-by-named-schema is exactly the shape a sweep exercises**".

**And it is reachable, not merely syntactic.** `BlindIndexEmailLookup(ctx, email string)` takes a
plaintext address and returns the anchor's routing tag — so a builder holding *any* plaintext address
can produce a valid `email_lookup`. `tenant_template.invitations.email` is `TEXT NOT NULL`, plaintext,
inside the tenant's own schema and therefore inside a permitted tenant read. The chain is: tenant-schema
read of an invitation row (permitted) → `BlindIndexEmailLookup` on it → `WithSearchPath(ctx, "public")` →
anchor ciphertext, with **no guard-(d) reference anywhere in the diff**. Guard (d)'s stated purpose is to
make rule 5 mechanical precisely because "the counter fires when no recipient resolves and **stays silent
when a builder resolves the wrong one successfully**". This is that builder.

**Required, one clause:** guard (d)'s FAIL condition also fires on **a `public` schema passed to
`WithSearchPath` / `SET search_path` on the notification path**, and on a SQL literal naming an
anchor-routing column (`email_lookup`, `sub_lookup`) on the notify path. That is the same
`anchor_test.go:37-43` move one step out — compare against a list of *schema strings* rather than a list
of table references.

**2. The D9 oracle closure is asserted, and the ADR's own subtraction refutes the assertion. Either
record the residual as accepted and bounded, or make the tenant's suppression view non-decomposable.**

The full derivation is above. The short form: `OTHER-SUPPRESSED` is defined as the sum of all suppression
classes, `suppressed_total{consent-withdrawn}` and `suppressed_total{kill-switch-off}` stay tenant-visible,
and their difference from `attempt_total{outcome=OTHER-SUPPRESSED}` is a well-formed count of
`recipient-absent + recipient-unresolvable`. The ADR writes that subtraction out itself, three lines above
the sentence claiming it no longer works, and its own ticket row records that the coarse bucket was chosen
because it "**preserves the arithmetic**". **Required:** the honest sentence is worth more than the
comfortable one. Either (a) drop the closure claim and state `R` as an accepted per-tenant aggregate with
the Phase-A predictability noted, or (b) close it mechanically — one bucket, no tenant-visible `reason`
on `suppressed_total`, or no suppression bucket in the tenant-visible `outcome` set. **(b) is
testable and (a) is not**, so if the fold's own rationale is to be preferred over prose, (b) is the
consistent choice.

**3. `decrypt-failed` is in no visibility bucket, and the split therefore does not determine the
implementation for the one code whose exposure `:662` names.**

See the enumeration above. `decrypt-failed` is `RETRYABLE`, so the rule "terminal-class reasons are
operator-only" excludes it; it is neither `transient` nor `suppressed`, so the enumeration excludes it
too. **Required:** name it — operator-only (my recommendation, because it answers "did it decrypt?", which
`:662` forbids outright) or aggregated into `transient` — and make the split **total**, so no future slug
can land in the same hole. A security control whose enforcement depends on which of two sentences in the
same cell the implementer reads is not a control.

**4. Three locators point at lines that exist and say something else. Two of the three are mine.**

This is the same class as my round-2 item 8, which I put on the Path to ACCEPT on the reasoning that "the
sweep did not catch them because the *lines* exist". That reasoning applies here with full force, and the
ADR now says twice that "an out-of-range-only sweep is necessary and not sufficient" — so the standard is
the document's own:

| Cited as | What is actually there | Correct locator |
| --- | --- | --- |
| `ADR-025:63` — **cited 8×** (five in architect prose, three in reviewer blocks) | a `provider_schedules` row in the birth-inventory table | `ADR-025:75` (§6 heading at `:73`) |
| `apps/core/internal/models/tenant.go:59-75` — Consequences, Negative | the `SessionID`-nullability comment block | `:89-108` — which the same document already cites **correctly** in D4's limit 1 |
| `apps/core/internal/journey/service.go:128-130`, with "the word *decrypt* is on `:128`" | `:128` is a **blank line**; the quoted comment is `:129-130` and the word `decrypt` is on `:129` | `:129-130` |

**I must own the first one.** `ADR-025:63` appears in **my own round-1 block** (paired, there, with "§6
Shared anchor doctrine"), in my round-2 block, and in the architect's evidence table. I checked all three
versions of `ADR-025` in git history (`84f4f8d5`, `3fc71e34`, `2abfc36a`): line 63 is a
`provider_schedules` table row in **every one**. It was never a valid locator; I propagated it for two
rounds without reading the target line, which is the exact failure the sweep exists to catch and the one I
criticised others for. **The claim itself is true** — `ADR-025:75` says verbatim that `public.users` is a
routing table to be used for "blind-index **exact-match** (equality only, no plaintext)", must "never
accrete profile/verifier/`sub` columns", and names the residual: "B1/operators with anchor access can map
email→tenancies … unlinkability binds product surfaces and the holder's own observability". **So nothing
load-bearing is false; ten citations point at the wrong line.** Fixing it is a find-and-replace, and it is
the cheapest of the four.

---

#### Substantive re-checks on the folded text — what passes

Stated so the next reader knows these were re-derived rather than assumed:

- **Unlinkability of the notice row — passes, and it is independent of the key question.** A per-tenant
  notice row keyed `(TenantScope, subject-ref)` introduces no correlator, because `sub` is tenant-local by
  construction and never recycled. Verified `ADR-026:125` (every `user_id` is the tenant-local `sub`;
  "global/email identifiers correlate tenancies at rest") and `ADR-025:89` (audit actor resolves never to
  `public.users` or a global `sub`; `signer_kid` is routing-only). The Phase-B ciphertext's *confidentiality*
  profile is unchanged by the ruling and is now honestly stated; the *unlinkability* claim never rested on it.
- **Phase A "ship dark" plus its guard — the posture is right; the guard is item 1.** The reasoning holds:
  an address's blind index cannot be computed from a `sub` (every relevant function takes the plaintext
  address as an input), so the anchor read is unreachable rather than merely inadvisable, and shipping dark
  converts a missing capability into no new capability. What degrades it into theatre is an unenforced
  prohibition — which is exactly why I ruled the guard into existence, and exactly what item 1 is about.
- **D5's reason-code table — complete and consistent with D9, on the codes D5 owns.** Ten canonical slugs,
  each classified exactly once with a bound, a recoverability verdict, and an "emitted when" definition;
  `backpressure-exhausted` is present and its operator-only assignment is reconciled. The three prose rows
  are now real rows and D9's enumerations match. **The two `recipient-*` codes are distinguishable to a
  builder without reading the ADR:** `recipient-unresolvable` = the subject exists, the column does not
  (the Phase-A schema gate); `recipient-absent` = the subject's row itself is gone (R10's destroyed
  invite). Same class, same visibility, different emission condition, and the ADR says conflating them
  "would report a schema gate as a data-loss event". **Verified.** The residual in this section's sibling
  is item 3, which is a visibility assignment, not a classification.
- **D4's `slot_start >= now()` reconciliation scope — the inversion is right, and I checked the direction
  deliberately, because an inverted retention relation is where a mistake becomes permanent data loss.**
  The disjointness argument is sound and it is the argument that makes it safe: **every tier is a
  pre-booking lead**, so a booking whose `slot_start` has passed can never be due for any tier, so a notice
  dispatched at `slot_start − 24h` purges 30 days later at roughly `slot_start − 29 days` — outside the
  query horizon by construction, not by luck. The failure mode this prevents is the bad one: without the
  scope term the "no dispatch row" predicate becomes **true again** after the purge and the reconciler
  re-derives a reminder the customer already received, once per 30 days, indefinitely. It is also the
  correct reading of the obligation — "the query must never read a purged row" protects the *query* from the
  purge, not the notice from re-derivation, and the ADR says so.
- **D7's inverted `MaxAge` — the direction is right for the reason stated.** With explicit-ack at-least-once,
  any message the stream can still redeliver must be **younger than its own dedup row**, or it dedups
  against nothing and mails a real person twice. So `retry horizon < MaxAge ≤ purge bound` is the sound
  direction; the first revision's `MaxAge > 30 days` guaranteed the opposite. The **cost is named rather
  than absorbed** (an outage longer than `MaxAge` loses the message outright, and a saga-triggered notice
  has no reconciler at all — operator replay within the same 30 days), and `AUDIT`'s 7-day default is noted
  as already inside both bounds. **This is the right way to record an inverted retention bound**, and I
  would rather see the cost written out than a silent flip.
- **D6's 30-day retention bound and fact-map no-PII rule — pass.** Closed enumerated per-`template_id`
  schema, field-level refusal of anything derived from a person other than the recipient, machine-valued
  payload, an explicit number, and **purge named as design** with the consumer-side obligation attached.
- **D10's consent — passes, with the untracked-source disclosure intact and now correctly scoped.** All
  three re-grounding sources are tracked (`git ls-files` confirms `crypto-layers.md`, `tenancy-data.md`,
  `rating-and-reviews.md`, `content-moderation.md` are in the index) and the section now says in the text
  that they are internal architecture documents, not compliance authority. `docs/architecture/mfa.md` and
  `docs/architecture/signup-fields.md` are confirmed **untracked** (`git ls-files --error-unmatch` fails
  for both), and no ruling rests on either — `signup-fields.md:147`'s clause is now cited alongside two
  tracked restatements, and `mfa.md` survives only inside the correction note. **The disclosure is
  accurate and complete.** Establishing internal consistency and consent-readiness is the right scope for
  a design document.
- **No bearer capability on a booking notice — passes.** `ADR-017` rejects email-link reset as
  account-takeover-by-email, and the invitation carve-out is preserved against
  `migrations/000025_tenant_identity.up.sql:117` and `ADR-025:69`.
- **Rate limiting — passes.** A tenant-controlled volume charged to the existing `Counter` port with no
  port widening, a named window with a TTL (so the bound is expressible through an un-widened `Incr`), a
  numeric depth, and overflow as a counted terminal state rather than a silent drop.

---

#### Path to ACCEPT

**Three of the four are one-clause changes; the fourth is a find-and-replace.** Specifically: (1) add the
`public` schema and the anchor-routing columns to guard (d)'s FAIL condition — one clause, plus one line
in its blindness check; (2) in D9's oracle subsection, either replace the closure claim with an honest
accepted-residual sentence or make the tenant's suppression view a single unlabelled bucket — one
sentence, or one label-set change; (3) name `decrypt-failed`'s visibility and make the split total — one
clause; (4) `ADR-025:63` → `:75` (eight occurrences), `tenant.go:59-75` → `:89-108`,
`service.go:128-130` → `:129-130` with the `decrypt` note corrected — three mechanical edits.

**None of the four requires overturning a ruling's direction**, none touches the D3 invert-branch, and
**I will return plain `ACCEPT` on the folded text once they are in.** For the avoidance of doubt, since
this is the fourth review block: I am not asking for a re-derivation of anything in
`## Response to review — round 2`, I am not asking for a second self-audit, and I am not reopening
Phase B's key class — that ruling is mine now and I have ratified it on the evidence above.

**AC8 is NOT satisfied by this block.** The architect's summary is right that AC8 needs *both* summoned
reviewers at plain `ACCEPT`, and `security` has not returned one. **Per `docs/adr/README.md:12-13`, no
reviewer may set `accepted`** — that is the user's act alone, and `reviewed` is earned only after every
summoned reviewer has returned plain `ACCEPT`. **The ADR stays `draft`; this review does not flip the
status line.**

### backend-lead — round 3 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `backend-lead` (buildability against the live surface), third round. Not the author
  (`- **Author:** architect`).
- **Stamp:** `2026-10-06`, RFC 3339 local stamp in the session log for this round. All four
  earlier blocks are **byte-untouched** — `backend-lead` rounds 1 and 2 and `security` rounds 1
  and 2 — and the two `## Response to review` sections are byte-untouched. This block is
  appended only.
- **Verdict:** **`backend-lead: CHANGES-REQUESTED`** — **one** blocking item, **B2′**, plus four
  non-blocking observations N1–N4. **This does not flip the status line**; the ADR stays `draft`.
  Every round-2 item is **discharged**: B1′ accepted, F1 accepted, F4 accepted, F3 accepted, and
  F2 accepted **in half** (the bus leg is right and I confirm it; the reconciler leg is
  re-raised below). **AC9 stays unchecked** — it asks for an `ACCEPT`, and this is not one.

I want to be explicit about what this round is, because rounds 1 and 2 each found real defects and
the architect has now folded both and self-audited. **The fold is real.** I verified all three of
the architect's own self-audit findings as genuinely fixed (§ self-audit below), and the key-class
ruling I attacked in round 2 is correct on every leg I could test. **The blocking item below is
not a rediscovered round-1/2 finding** — it is a consequence of the F2 fix itself, and it exists
only *because* the fix was applied. It is the one place where "verify, don't rediscover" produced
something new.

#### Per-item discharge

| Item | Discharge verdict | What I verified, independently |
| --- | --- | --- |
| **B1′** (Phase B key class) | **ACCEPTED IN FULL — and the ruling is right.** I withdraw nothing; there is nothing left to withdraw | Re-derived all four records: `email_encrypt.go:14-15` is exactly `emailEncryptMount = "pii"` / `emailEncryptKeyName = "pii-email"` (the `const (` opens at `:13`, so the two-line citation is exact); `:59-75` is `EncryptEmail` and its `data` map carries `{"plaintext": …}` **and nothing else** — no `context`, so no Transit AAD binding to a tenant; contrast `transit.go:200-208` and `kek.go:99`/`:136`, which do pass a `context`, both at the exact lines cited. `pii.go:81-83` and `b1.go:187-188` both say **L3** on the exact lines cited. `000026:45-46` reads "ciphertext = the **L3 `pii-email` payload** decrypted at the send call". `crypto-layers.md:26-27` is the L2/L3 layer table verbatim, and `:43-44`'s "purposes fixed and few (identity, storage, audit, booking" is the enumeration R11b cites. The three "unavailable, not unbuilt" artifacts are all verified absent: `rg 'EncryptWithDEK\|DecryptWithDEK\|EncryptData\|DecryptData' apps/core` → **no matches**; `kek.go:89`/`:126`/`:171` are `WrapDEKForPurpose`/`UnwrapDEKForPurpose`/`ReadTRK`, and the first two carry `"context": EncodeBase64([]byte(kid.String()))` at `:99` and `:136` exactly; `rg '\.Encrypt\(' --glob '!*_test.go' apps/core` → **no matches**, so `transit.go:314`'s tenant-TRK `Encrypt` is caller-less and is the wrong layer anyway (`crypto-layers.md:46-47`: per-purpose KEKs "wrap DEKs and **never wrap data directly**"); the sole sealed-address producer is `enrollment_bun.go:217` (`d.Encryptor.EncryptEmail(ctx, email)`), writing `public.users`. **The "column, not key" precedent distinction also holds**: `tenant_identity.go:166` reads "No code populates this table yet — model + table only" on the exact line, and `:173` is the `EncryptedEmail []byte` field |
| **B1′ ownership** | **R11b → `security` is correct, and `database-lead` alone would have been wrong** | The split the architect drew is the only coherent one. `database-lead` genuinely can add the column and register the model — under L3 `pii-email` that *is* the whole job, and `:251` says so. What `database-lead` cannot own is the custody question, because the custody question is not a schema question: R11b's three artifacts are a new L2 **purpose** (an ADR/layer-doc change, `crypto-layers.md:44`), a **DEK data-encrypt helper** (a new `openbao` primitive that no owner currently has scope for), and a **new enrollment write path** (a `security` ceremony concern, since it changes what the enrollment ceremony writes). So: `database-lead` keeps the column (R11), `security` takes the key (R11b), and the architect is right that Phase B "does not wait on it and must not be re-scoped to include it". **I would not add `architect`**: no ADR-030 ruling rests on a KEK grammar (see the kid-grammar note below), so the layer-doc change R11b implies is a consequence of a future decision, not a decision this ADR makes |
| **F1** (union not injective) | **ACCEPTED IN FULL — and `{from}` is the right fix, on the producer's own reasoning** | Full re-derivation below. 7/7 distinct with `{from}`; the single collision without it is the pair I named; `{from}` separates exactly that pair; `RefundID` is carried and `From` is the field that determines it |
| **F2** (retention vs reconciliation) | **HALF ACCEPTED, HALF RE-RAISED AS B2′ (blocking)** | **Bus leg: accepted and correct** — I re-derived the clock argument independently and the inverted inequality is not merely tolerable, it is *sufficient*; see below. **Reconciler leg: rejected as specified** — the scope term rests on a property of `ADR-007`'s tier vocabulary that is **not established and is not the ADR's to establish**, and the natural implementation of the one tier that fails it **silently drops the reminder**. This is the blocking item |
| **F3** (rate-limit bounds) | **ACCEPTED IN FULL — both bounds now stated, and the vocabulary is right** | `ADR-028:66-70` is the `CounterKey` struct, `:77-80` the `Window` struct with `Name string // "" = the sustained caller window` on `:78`, `:91` the `Incr` signature — so `CounterKey{Tenant: kid, Target: ""}` with `Window{Name: "", TTL: time.Minute}` is expressible through the un-widened port, exactly as `:795` states. `:99` independently confirms `""` is the named default and **not** a wildcard, which is the half a builder could get wrong. **A single shared window across all actions is correct, and ADR-028's counter-dimension ruling does not require per-action dimensions**: `Target` is defined as the provider id (`:64-65`), and a non-empty `Target` selects the **L2 caller×target** bucket — the bucket that exists to model *provider* load, not tenant-configured notice volume. Charging notice fan-out to the caller tier is the faithful reading. Burst windows are likewise not required: ADR-028 has two because a sustained rate and an instantaneous burst are different failure modes, and rule 4 already governs the retry leg. One cosmetic note, N3 |
| **F4** (two locators) | **ACCEPTED — both now `:756-760`, and that range is exactly right** | Re-resolved: `:756` is `} else if len(cipher) == 0 {`, `:757-759` is the comment block, `:760` is the `fmt.Fprintf` naming `inv.ID`. So `:756-760` is the tightest correct range for the claim, at **both** sites (D3 rule 4 and D5's `ciphertext-null` row). This is the first locator of mine that survived a fold intact, and it is worth saying so |

#### F1 — my injectivity re-derivation, done from the producers rather than from the ADR

I enumerated the emissions from the code, not from the table, then compared. `rg -n "BookingEvent\{" apps/core --glob '!*_test.go'` returns **exactly six** construction sites, and `rg -n "providerAction\{"` returns **exactly two** values — so the six-sites/seven-events claim is structurally true, not an assertion: `service.go:848` is one site reached by two action values.

| # | Site (verified) | `From` | `To` | `Reason` | `Refunded`/`RefundID` |
| --- | --- | --- | --- | --- | --- |
| 1 | [saga.go](/apps/core/internal/booking/saga.go) `:488-501` | `StatusHeld` `:493` | `EXPIRED` `:494` | `hold-expiry` `:496` | `out.Refunded`/`out.RefundID` `:498-499` |
| 2 | [saga.go](/apps/core/internal/booking/saga.go) `:1130-1142` | `StatusPending` `:1135` | `EXPIRED` `:1136` | `pending-expiry` `:1138` | deliberately false `:1140` |
| 3 | [saga.go](/apps/core/internal/booking/saga.go) `:1301-1312` | `StatusPending` `:1306` | `CANCELLED` `:1307` | `slot-lost` `:1309` | none carried |
| 4 | [cancel.go](/apps/core/internal/booking/cancel.go) `:203-217` | `action.from` `:208` | `CANCELLED` `:209` | `ReasonCancelByConsumer` `:211` | stays false/empty `:213-215` |
| 5 | [cancel.go](/apps/core/internal/booking/cancel.go) `:285-298` | `action.from` `:290` | `CANCELLED` `:291` | `ReasonConsumerCancel` `:293` | `out.Refund.Refunded`/`RefundID` `:295-296` |
| 6a | [service.go](/apps/core/internal/booking/service.go) `:848-861` (`confirmAction` `:703-708`) | `StatusHeld` | `CONFIRMED` | `provider-approved` | `out.Refund.*` `:858-859` |
| 6b | [service.go](/apps/core/internal/booking/service.go) `:848-861` (`rejectAction` `:709-715`) | `StatusHeld` | `RELEASED` | `provider-rejected` | `out.Refund.*` `:858-859` |

**With `{from}` — 7/7 distinct**, as claimed. Every row's string is unique: rows 1/2 differ in arm, `{from}`, *and* `{reason}`; rows 3/4 share `cancelled:PENDING` and are separated by `{reason}` (`slot-lost` vs `consumer-cancelled`); rows 4/5 share **both** arm and `{reason}` and are separated **only** by `{from}` (`PENDING` vs `HELD`); rows 6a/6b differ in arm. **Without `{from}` — 6/7**, and the single collision is rows 4 and 5, which is exactly the pair I named: `cancelFromPending` (`cancel.go:81`, `refunds: false`) and `cancelFromHeld` (`cancel.go:83`, `refunds: true`), both carrying `ReasonConsumerCancel` because `settlement.go:82` is `ReasonCancelByConsumer = ReasonConsumerCancel` and `settlement.go:62` is `ReasonConsumerCancel = "consumer-cancelled"` — both exact.

**On `RefundID` specifically, since I flagged it as the distinguishing fact.** It is carried, on both sites — `cancel.go:295-296` and `saga.go:498-499` — and it is in D7's bus field list and D6's fact map. But `RefundID` is *not* in `TriggerRef`, and it **does not need to be**, and this is the part worth stating because it is the reasoning the fix rests on: the producer itself documents that the money effect is a function of the **origin state**, not of the reason code — [settlement.go](/apps/core/internal/booking/settlement.go) `:60-61`: "The money effect depends on the **ORIGIN state, not on this code**: out of `PENDING` there is nothing to refund, out of `HELD` there is a full one." So `{from}` is a *lossless* discriminator for `RefundID` on this pair by the producer's own contract, and putting a mutable payment identifier into a durable dedup key would have been the worse design. The architect quoted `:58-60`; the quoted sentence is on `:60-61` — see N2. I also checked the case that would break the equivalence: `cancelFromHeld` reads `out.Refund.Refunded`, which *could* be false if the payment port did not settle. That does not collide, because the key is `From=HELD`, and no other emission has `HELD → CANCELLED`.

**One more property I verified because the fix's value depends on it:** `{from}` costs no new field. `From` is already on `BookingEvent` (`cancel.go:208`, `:290`; `saga.go:493`, `:1135`, `:1306`; `service.go:853`) and is already named in D7's bus field list. **F1 is fully discharged.**

#### F2 — the retention/reconciliation ruling, and the one place it is wrong

**(b) The inverted `MaxAge` is right, and I re-derived the clock argument rather than accepting it.** The question is whether a message the stream can still redeliver always finds its dedup row. Two clocks: stream retention runs from **publish**; the purge clock runs from **terminal attempt state**, which cannot begin before the first delivery attempt, which cannot precede publish. So

> last possible redelivery ≤ `publish + MaxAge`
> purge instant ≥ `publish + (first-delivery + retry horizon) + 30d`

`MaxAge ≤ 30d` is therefore **sufficient**, and conservatively so — the terminal-state clock starts strictly later than the publish clock, so the bound holds with margin and does not even depend on the retry horizon being inside it. The first revision's `MaxAge > 30d` was indeed the wrong direction: it guarantees a redeliverable message **outlives** its own dedup row, which is the duplicate-mail case. **`:552`'s `retry horizon < MaxAge ≤ purge bound` and `:560`'s stated cost (a saga-triggered notice lost to a long outage is operator-replay-only, within the same 30-day window) are correct and correctly priced.** This half of F2 is discharged.

**(c) Is there a re-derivation window for offset tiers? No.** A reminder dispatched at `slot_start − 24h` reaches terminal immediately and purges 30 days later, by which point `slot_start` is ~29 days past and the scope term excludes it. Confirmed arithmetically; the disjointness argument is sound **for tiers that are offsets from `slot_start`**.

**(a) Is every tier a pre-booking lead? No — and this is the blocking item.** `ADR-007:721-737` is the tier source, and I re-read it rather than trusting the summary. Three of the four tiers are offsets and are provably pre-booking: `24h`, `1h`, `15min`. **`morning_of` is not an offset.** It is a *calendar-day* anchor: `ADR-007:727` gives the value shape `{"24h": true, "1h": true, "15min": true, "morning_of": true}`, `:730-734` uses it exactly that way, and `:709` gives its intent — "same-day **morning** reminder". Its firing instant is a wall-clock time on the booking's local date, **and it is defined nowhere in this repository.** `rg -i "morning" docs/adr/ADR-007-booking-scheduling-engine.md` returns the tier names and that one rationale line — no instant, no offset, no rule. ADR-007's own §3.5, the only place that ever spelled a reminder schedule out, uses offsets exclusively: `:297` `scheduleReminders(ctx, booking) // 24h before + 1h before` and `:410` `reminder_type = "24h" | "1h"`.

So the load-bearing claim at `:370` — "Every tier in `ADR-007:721-737` is a **pre-booking lead** … so a booking whose `slot_start` has passed can never be due for any tier", offered as the proof that "the purge bound and the query horizon therefore cannot overlap" — is established for three tiers and **assumed** for the fourth. And the fourth is precisely the one whose definition is not this ADR's: R9 hands the tier vocabulary to `product` as DRI and calls `ADR-007` §8.4's table "a proposal, not a decision", and `rg -n 'reminder_tiers' --glob '*.go' apps/core` returns only `bookingconfig/allowlist.go:38` (the writable set), `bookingconfig/config.go:63` (a comment), and two fixtures — **nothing reads the value.**

**The failure mode, stated exactly, because it is worse than a lost message.** Take a booking whose `slot_start` is **07:30 local** — reachable, since `min_booking_notice_minutes` defaults to `60` (`ADR-007:747`, `:706`), so it is bookable from 06:30 the same day. Under the only reading its name supports, `morning_of` fires at, say, 08:00 local that morning — **after** `slot_start`. D4's predicate now requires `slot_start >= now()`, so at 08:05 the reconciler evaluates the scope term as **false** and never derives the reminder. It is not late. It is **never sent**, and:

- it is **silent** — `notification_reconcile_gap_total` "fires when the query finds work" (`:629`), and this booking is not work the query can see; it is out of scope by construction, so the one signal D9 names as the guarantee's evidence reports a healthy system;
- it contradicts D4's headline guarantee in the ADR's own words (`:374`): a lost timer, a purged message, a crashed worker, and a skipped schedule "all degrade to **late**, never to **absent**". Under the folded predicate one tier is **absent**;
- it is the class D9 exists to eliminate ("a notice nobody knows was lost is a defect of the subsystem, not an operational surprise", `:621`).

And it is invisible to review in the way that matters: the ADR presents `morning_of` in a list of four numeric-looking offsets, so a reader — and a builder — has every reason to read it as one.

**Required (one clause, and it is the same shape as the rest of F2's fix).** Do not assert the property; **require** it, on the vocabulary that is already assigned an owner. Something to this effect, in D4 next to the disjointness argument and mirrored in R9's owner table:

> Every tier's due window MUST close **strictly before** `slot_start`. A day-anchored tier is `min(<its wall-clock fire time on the booking's local date>, slot_start − 1)`; a tier whose window would open at or after `slot_start` is not schedulable and is refused by the reconciler rather than silently dropped.

With that, the disjointness argument becomes true **by construction** instead of by assumption, the scope term is sound for every tier including future ones, and the reconciler has a stated rule for a tier that cannot fire pre-booking. The alternative fix is also one clause and equally sound: scope the predicate on **the tier's own due window** rather than on `slot_start`, and state that a tier whose window has not closed is not due. Either discharges it; what cannot stand is a proof step that asserts an undecided value is a fact.

#### The two security-owned guards — are they things a Go developer can actually write?

**Yes, both — and I checked for the repo idiom rather than assuming it, because `security`'s argument was that this is trivial in this repo's shape.**

**Guard (b), via `notify.Recipient`.** `security`'s round-2 finding was correct and the fold resolves it: with the recipient crossing as a **named type with unexported fields and no `String()`**, the guard stops being a predicate over `string` and becomes a **type-identity allowlist**, which is [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:37-43` verbatim — compare type identities against an allowlist, not names against a list. The blindness check is now satisfiable for the reason `security` predicted: a synthetic type carrying a `string` where a `notify.Recipient` belongs is detectable **by type**, and a permitted non-address `string` is not flagged, because the guard enumerates the **declared port interfaces** and inspects the recipient **position** rather than every `string` in the signature. One precision note for `security`, non-blocking: the guard must be stated as enumerating *declared port interfaces plus the exported surface of `internal/notify`*, or a widened helper that is not on a declared interface slips past it. The rule is normative and checkable either way; this is a sentence, not a re-ruling.

**Guard (d), the anchor-read prohibition.** Also implementable, and **better supported than `security` claimed** — I expected a gap here and did not find one. The three sources the guard must cover are each mechanically enumerable in idioms this repo already uses:

- **SQL string literals and imports** → an AST walk. Precedent exists twice, and I had assumed it did not: [availability/counter_test.go](/apps/core/internal/availability/counter_test.go) `:5,138-139` does `parser.ParseFile(fset, "counter.go", nil, parser.ImportsOnly)` (an import-discipline AST scan), and [cache/contract_test.go](/apps/core/internal/cache/contract_test.go) `:4-5,76-81` does `ast.Inspect(f, …)` over a package's files. Guard (d)'s "SQL string literal" and "import" sources are the second of those, generalised.
- **The `models.User` anchor type** → `reflect` over `TenantModels()`, which is [models_test.go](/apps/core/internal/models/models_test.go) `:68-80` exactly (`TestTenantTableHasNoTenantIDColumn`, `hasFieldNamed`).
- **The blindness check** → [anchor_test.go](/apps/core/internal/models/anchor_test.go) `:128-143` `TestAnchorGuardFlagsAccretion`, which asserts the checker **must** flag a scratch shape and fails if it does not. Guard (d)'s synthetic-anchor-reference check is the same three lines with a different fixture.

So the correction I owe `security` is the reverse of the one I expected: **two of guard (d)'s three sources need an AST walk rather than a `reflect` scan**, so it is not literally the repo's existing idiom — but the idiom it needs is present in two files, so the argument that "a guard that is easy to write and omitted is worse than one that is hard to write and demanded" holds with more force than `security` claimed. **Both guards are buildable as specified.**

#### Re-verification of my round-2 confirmations, after the fold

All five still hold. I did not take any of them from the fold's disposition table.

- **Phase A is real work, not a shell Phase B rewrites.** Re-checked by section rather than by assertion. D1's three `recipient` mentions are the **anchor**, not resolution: `:80` "recipient-addressed" (the domain-model adjective), `:85` `(tenant, recipient-anchor, channel, template_id, fact-map)`, and `:143` the *rejected* alternative "key the intent on the recipient's email address". D5's four are the `SUPPRESSED` vocabulary (`:418`, `:434-435`, `:439`). D6's two are the handle-hygiene rule and the no-PII field rule; D7's is "**never** across: a recipient address"; D8's is the R4 collision paragraph; D9's is the counter split. **Not one of D1, D5, D6, D7, D8, D9 resolves a recipient.** Resolution appears in D3 alone. Phase A remains the majority of the build.
- **`cmd/notify-relay` has a saga to consume, structurally.** Verified again at [saga.go](/apps/core/internal/booking/saga.go) `:1189-1199`: `emit` calls `s.events.EmitBookingEvent(ctx, ev)` **inline**, alerts `event-sink-unavailable` at `:1191` / `event-sink-failed` at `:1195` on the two failure paths, and returns `(emitted, pending)`. So `notify-relay` is to be that port's first implementation and consumes the saga's own emissions — **no deployed Temporal worker is required**, which is what makes D7's separate binary viable at all.
- **The meta-fact still holds after the fold.** `rg -n "worker\.New|RegisterWorkflow|RegisterActivity" apps/core` returns **exactly four** hits — `workflow.go:76,77,78` (a doc comment) and `timer_test.go:113,117` — and `wc -l apps/core/cmd/core/serve.go` → **12**.
- **The single-interface / two-failure-contracts answer is unchanged and still right.** `:445` keeps the port uniform ("every attempt is recorded") and makes the invitation path's best-effort posture an explicit **call-site** carve-out, forbidding the port from acquiring a mode. The landed carve-out is real: `journey/service.go:767-768` calls `s.mailer().Send(...)` and swallows the error into a stderr `Fprintf`. `TKT-099:52`'s four-positional-string rejection is still not violated — I re-read `TKT-099:52` and it rejects `inviteURL` ("bakes invite semantics into a generic seam"), which is not what the widening adds.
- **N2 is *substantively* exact and its locator is one line off — see N2 below.** The quoted invariant at `:267-268` reproduces `journey/service.go:129-130` word for word, and the word *decrypt* is present, as claimed.

#### The architect's self-audit — all three findings verified as genuinely fixed

I checked each against source rather than against the disposition table, because a self-audit finds what its author looked for.

1. **The incomplete D5 reason-code table — FIXED.** Ten canonical slugs at `:426-437`, and the three codes that were missing are all present with a class, a bound, and a recoverability column: `backpressure-exhausted` at `:431` (`TERMINAL` + alert, "Under Phase A the ceiling is unreachable"), `consent-withdrawn` at `:436`, `kill-switch-off` at `:437`. The prose/slug mismatch is gone too — D9's operator-only terminal list at `:642` names exactly `cross-tenant`, `template-unknown`, `ciphertext-null`, `backpressure-exhausted`, which is precisely the table's four `TERMINAL` rows; D9's `suppressed_total` split at `:646` names exactly the table's four `SUPPRESSED` rows. The `recipient-absent` vs `recipient-unresolvable` distinction is stated at `:439` and a builder can choose between them. **Verified fixed.**
2. **The one-winner locator — FIXED, and the correction is right.** [bun_store.go](/apps/core/internal/booking/bun_store.go) `:199-206` is `updateStatusQuery` — a conditional `UPDATE bookings SET … WHERE id = ? AND status = ? RETURNING id, status`, whose own comment at `:188-189` reads "`WHERE status = ?` is what makes a double-apply impossible without a lock: the loser of any race matches zero rows". The superseded locator really is a different thing: [saga.go](/apps/core/internal/booking/saga.go) `:1176-1182` is `expirySkip`, whose body is `s.store.Get(ctx, …)` at `:1172` and a comparison `rec.Status == out.To` at `:1177` — a **read-back** on the expiry path only, which does not cover `cancel`. Both the new locator and the reasoning for it are correct, and my round-2 severity argument survives on a stronger footing (a write-side guard beats a read-side one).
3. **The stale sweep count — FIXED.** `:1063-1068` now reports two populations instead of one: architect's prose **304** locator occurrences / **175** distinct pairs / **0** out of range / 2 untracked; whole file **579** / **250** / **0** / 2. The counts match what was reported to me, and restating a self-measurement as two populations — with the reason they differ — is the right treatment of a measurement that can go stale.

**The out-of-scope `kid`-grammar rot: real, correctly scoped, and it touches no ADR-030 ruling.** Verified both sides: `crypto-layers.md:48` gives the L2 KEK grammar as `tenant/{tid}/kek/{purpose}/v{n}`, while [kid.go](/apps/core/internal/openbao/kid.go) `:44` gives it as `tenant/{tid}/kek/v{n}` — the purpose is carried in the Transit key *name* instead (`kek.go:13-15`, `PerPurposeKeyName` → `<slug>-<purpose>`). That is a genuine inconsistency between an architecture doc and code. **It affects no ADR-030 ruling**, and I checked rather than assumed: ADR-030 names no KEK grammar, R11b's three missing artifacts are a *purpose*, a *helper*, and a *write path* — none of which is a `kid` string — and D3's boundary argument turns on AAD binding, not on path shape. The architect was right to record it rather than fix it under a review round's cover, and right that it belongs to whoever owns those two files. **It does, however, become R11b's problem the moment R11b is actioned**, because the first of R11b's three artifacts is a new L2 purpose and a new purpose is exactly what the two grammars disagree about. Worth carrying into R11b's text; not blocking.

#### Non-blocking observations

**N1 — D9's differencing defence is complete on one counter and re-opened on the other, in the same row.** This is `security`'s round-2 item 7, and the fold genuinely fixed the counter it named: `attempt_total`'s tenant-visible `outcome` is now the closed set `{DELIVERED, FAILED, OTHER-SUPPRESSED}` (`:660`), which is a shape and not a sentence, and the reasoning for preferring a shape is right. But `:642` leaves `notification_failure_total{channel, reason}` **tenant-visible over the aggregate `{transient, suppressed}`**, while `:646` exposes only `{consent-withdrawn, kill-switch-off}` of `suppressed_total`'s four slugs. So

```
failure_total{reason=suppressed}              // all four SUPPRESSED classes
  − suppressed_total{consent-withdrawn}         // tenant-visible
  − suppressed_total{kill-switch-off}           // tenant-visible
= a count of {recipient-absent, recipient-unresolvable}
```

which is the same arithmetic `:650-658` identifies, relocated from `attempt_total` to `failure_total`, and it violates `:662`'s own rule ("**and so does a set of labels whose linear combination answers it**"). It is the weaker leak class the ADR already characterises — an aggregate, not a per-subject oracle — so it is not blocking. The same row also leaves **`decrypt-failed`'s tenant-visible mapping unassigned**: it is retryable, so it belongs to neither `{transient}` nor `{suppressed}`, and the row does not say where it lands. One clause fixes both: state that the tenant-visible aggregate carries **no** `SUPPRESSED` slugs at all (or fold `SUPPRESSED` out of `failure_total`'s tenant view), and say which tenant-visible bucket `decrypt-failed` rolls into. Route to `security`, which owns the D9 oracle ruling.

**N2 — two locator slips in text the fold touched, and the first of them is mine.** The invariant quote at `:265` cites `journey/service.go:128-130` and says "the word *decrypt* is on `:128`". **`journey/service.go:128` is a blank line**; the quoted comment is `:129-130` and the word is on `:129`. The correct range is `:129-130`. **This one originates in my own round-2 block**, which asserted "`:128` … verbatim, independently" and was wrong by one — my error, inherited by the fold, and recorded here rather than left standing, because it is the one citation two reviewers called *verbatim confirmed*. My round-2 block is byte-untouched per the append-only rule and is not corrected in place. The second is `settlement.go:58-60`, cited at `:110` for a sentence that is on **`:60-61`**; `:58-60` is in range and contains the start of it. Same class as F4, same fold round, both cosmetic — but the ADR's own `:917`-class sweep is scoped to *in-range*, which is weaker than *the cited line says what the claim says*, and I have now made that point three times.

**N3 — rule 5's arithmetic is loose, and the rule is otherwise right.** `:798` reasons that 10,000 "must be an order of magnitude above a minute of dispatch at rule 2's ceiling (20 × 60 = 1,200)". 10,000 / 1,200 ≈ **8.3×**, which is roughly but not an order of magnitude — the backlog reaches its ceiling in about 83 minutes at the ceiling rate, not 10. **The finding F3 raised was that the bound was asserted rather than stated, and it is now stated, with its reasoning and the "may be tuned, its existence may not" rule.** Only the adjective is off; no builder is left inventing anything.

**N4 — one completeness note, not a defect.** D6 part 3 bounds Intent and attempt retention at 30 days and says "both are then purged", but names no purge mechanism or owner, while D7's `MaxAge` soundness argument depends on the purge actually happening. A late purge is in the **safe** direction (the dedup row outliving its bound still dedups), so this cannot produce a duplicate mail; an absent purge would violate the stated bound, not the invariant. One clause naming the purge's owner alongside R14/R15 would close it. The bound itself — which was the finding — is stated.

#### Standing determination for `TKT-144` / `TKT-151`: **both SURVIVE — confirmed, not revised**

**Unchanged from round 2, and the fold re-cut neither.** `TKT-144` **SURVIVES IN SUBSTANCE — RE-CUT REQUIRED**; `TKT-151` **SURVIVES IN SUBSTANCE — RE-CUT REQUIRED, and currently UNBUILDABLE from ADR-030 alone.** Neither is superseded. The reasoning is identical after the fold and I re-checked why Phase A does not re-cut them *again*: Phase A ships no mail to any enrolled subject, so it discharges **none** of either ticket's ACs — it builds the machinery they wait on. `TKT-151`'s condition is if anything sharper now, since D5/R12 confirm no transport exists and D3 rule 2 has fixed the port shape its ACs are written against; `:806`'s observation that its `:44` AC is **already trivially true today** and stays trivially true after the build, because adopting a transport creates the *first* SMTP site, is exact — I re-verified `rg '"net/smtp"'` returns no matches. The handoff rows at `:805`/`:806` are accurate as written, including their attribution ("it is the owner's determination rather than this ADR's"), which is correct and is mine to own, not the ADR's.

**Re-verified for the third time, as required:** `git status --porcelain` on `docs/tickets/TKT-144-booking-notification-channel.md` and `docs/tickets/TKT-151-notification-transport-build.md` → **empty**; `git diff --stat` on both → **empty**. Neither ticket was edited by this slice. No Go source, no migration, no `docs/architecture/` file, and no status line was modified by this review.

#### AC9 — **not satisfied**

AC9's pass bar is a recorded `backend-lead:` verdict carrying `ACCEPT`. This verdict is `CHANGES-REQUESTED`, so **AC9 remains unchecked**, and with it AC10. The path to a clean verdict is **one clause**: state the tier-due requirement on `morning_of` (and on the vocabulary generally) so that D4's disjointness argument is true by construction. Everything else I raised in three rounds is now folded. I am recording explicitly that I looked for a blocking defect beyond this one and did not find one — I checked the D1–D11 rulings adversarially for implementability and the only place a builder must invent something without a stated rule is the tier-due predicate.

#### Evidence run (read-only)

`email_encrypt.go:14-15,21-23,59-75` · `kek.go:15,89,99,126,136,171` · `transit.go:200-208,314` · `kid.go:44,45,207` ·
`authz/pii.go:81-83` · `cmd/admin/b1.go:187-188` · `migrations/000026:45-47` · `migrations/000025:41-44,77-83,117,121` ·
`authz/enrollment_bun.go:217` · `models/{tenant_identity.go:166,173,public.go:57-74,tenant.go:244-249,399-407,anchor_test.go:33-48,105-145,models_test.go:60-80}` ·
`booking/{settlement.go:58-62,80-86,cancel.go:70-84,203-217,285-298,saga.go:70-92,488-501,1130-1158,1170-1200,1298-1315,bun_store.go:185-215,service.go:588-625,700-720,845-865}` ·
`journey/service.go:120-160,750-775` · `audit/relay/stream.go:10-40` · `db/doc.go:18-33` ·
`bookingconfig/allowlist.go:36-40` · `availability/counter_test.go:5,138-139` · `cache/contract_test.go:4-5,76-81` ·
`crypto-layers.md:20-50` · `ADR-007:{297,410,700-760}` · `ADR-028:{55-100}` · `TKT-099:{51,52}` · `TKT-229:279-298` (AC9's bar).
**Every citation above was re-resolved in this pass — 21 files, 70+ `path:line` pairs. Findings: 2 locators off (N2), 1 blocking defect (B2′), 3 non-blocking observations (N1, N3, N4), 0 out-of-range citations, and 0 citations whose claim the cited line does not carry beyond N2.**

### backend-lead — round 5 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `backend-lead` (buildability against the live surface), fifth round. Not the author
  (`- **Author:** architect`).
- **Stamp:** `2026-10-06`. All six earlier reviewer blocks and both `## Response to review` sections
  are **byte-untouched**; this block is appended only. Verified before and after the append.
- **Verdict:** **`backend-lead: CHANGES-REQUESTED`** — **two** blocking items (**B5′**, **B6′**) and
  four non-blocking observations (N5–N8). **AC9 stays unchecked** and with it AC10. This does not
  flip the status line; the ADR stays `draft`.

I opened this round willing to return `ACCEPT` and saying so. **The fold is real and most of it is
excellent** — the round-3 checklist is discharged item for item (below), all four of my round-3
non-blocking items landed, and the architect's own self-audit found a defect *I* would have called
blocking. **B5′ is a defect I missed in round 3 and asserted the opposite of** — I verified two
fields of a three-field struct literal and declared the literal expressible. That is the exact
failure mode this document's own method notes keep naming, committed by the reviewer who kept
naming it, and I record it as mine. **B6′ is on the round-3 item itself**: B2′ was answered by
requiring the property and then adding a clamp the requirement explicitly forbids, so the item is
answered in two forms with opposite outcomes.

#### Round-3 checklist — DISCHARGED, all nine items

| Round-3 item | Verdict | What I verified this round, from source |
| --- | --- | --- |
| **B2′** (tier due-window property) | **ANSWERED in the right form — required, not asserted — but the answer now carries a blocking defect (B6′)** | The property is stated as a requirement on the vocabulary at `:423`, mirrored in R9's owner table at `:838`, and D4's "late, never absent" at `:435` is explicitly made conditional on it. That is the shape I asked for: the disjointness proof at `:419` now reads "right *conditional on* the requirement", so the proof step no longer asserts an undecided value. **My B2′ verdict on the property itself: genuinely required, and genuinely implementable** — see the B2′ section below |
| **N1** (guard (d) surfaces) | **DISCHARGED** | `:309` states two surfaces — "declared port interfaces **plus** `internal/notify`'s exported surface … the enumeration is therefore over the **union**" — and `:297` carries it in the guard-table row. The residue I flagged is closed in one sentence and the sentence names the hole it closes ("a helper that is not on a declared interface slips past a guard that walks interfaces alone") |
| **N2** (`settlement.go:58-60` → `:60-61`) | **DISCHARGED, and the correction is exact** | `settlement.go:60-61` is verbatim "The money effect depends on the **ORIGIN state, not on this code**: out of / `PENDING` there is nothing to refund, out of `HELD` there is a full one." and `:58` is `const (` — so `:58-60` was in range while opening one line early, exactly as I said. Corrected at `:110`, `:1110`, and the round-2 disposition row at `:1259` |
| **N3** (rule 5's arithmetic) | **DISCHARGED** | `:884` now states "10,000 / 1,200 ≈ **8.3×**" and "at the ceiling rate the backlog reaches its ceiling in about **83 minutes**". Both figures verified: 10,000 / 1,200 = 8.33; 10,000 / 120 per minute = 83.3 minutes. The adjective is gone and the number a builder sizes against is right |
| **N4** (purge owner) | **DISCHARGED, with both failure directions named as asked** | `:567` names **owner `backend-lead`** alongside R14/R15 and states each direction: a **late** purge is safe ("the dedup row outliving its bound still dedups, so the failure mode is a longer-than-stated retention window, never a duplicate mail"), an **absent** purge is dangerous ("because D7's inequality is stated *against* this bound"). Exactly the clause I asked for |
| **B1′** (Phase B key class) | **STILL DISCHARGED; I withdraw nothing** | `email_encrypt.go` mount/name still `pii`/`pii-email`; `pii.go:81-83` still says **L3**; `kek.go` still offers only wrap/unwrap/read; `DeriveDEKWrappingKey` still caller-less; the only sealed-address producer is still `enrollment_bun.go:217` writing `public.users`. R11b → `security` is still the right split |
| **F1** (`{from}` injectivity) | **STILL DISCHARGED** | Union arms at `:94-98` carry `{from}` on all four booking arms; `:110`'s justification is `settlement.go:60-61` verbatim; `RefundID` remains carried and correctly excluded |
| **F2** bus leg (inverted `MaxAge`) | **STILL DISCHARGED** | `:613`'s `> `retry-horizon **and** `≤ `30-day-purge double bound, with the dedup invariant named as the upper half's meaning, and `:621` prices the corrected direction honestly. The clock argument still holds on re-derivation |
| **F4** (`journey/service.go:756-760`) | **STILL DISCHARGED, and now exact at both sites** | `:756` is `} else if len(cipher) == 0 {`, `:757-759` the comment block, `:760` the `Fprintf` naming `inv.ID` — `:756-760` is the tight range at both D3 rule 4 (`:283`) and D5's `ciphertext-null` row (`:491`) |

**Nothing from my first three rounds regressed in this fold.** That is worth stating plainly: four
rounds of findings and the surface they landed on is stable.

#### B2′ — is the property genuinely required, and implementable?

**Required: yes, and it is the right form of fix.** The failure it closes is real and I re-verified
the input rather than trusting my own round-3 note: `ADR-007:709` is "`reminder_tiers` | Notification
schedule | High no-show industries benefit from same-day **morning** reminder", `:727` is the value
shape `{"24h": true, "1h": true, "15min": true, "morning_of": true}`, `:729-735` is
`DefaultReminderTiers` using it as a day anchor, `:747` is `"min_booking_notice_minutes": 60`, and
`:297`/`:410` spell offsets only. A `bool` carries no instant, so a `morning_of` tier has no firing
instant in the corpus. A booking at **07:30** local is reachable under a 60-minute minimum notice.
Under D4's `slot_start >= now()` scope term that booking is out of scope at 08:05, so the reminder is
**absent**, and `notification_reconcile_gap_total` reports a healthy system because the query never
sees the work. Requiring the property is the only fix that closes it; asserting it is what round 3
rejected. **The ADR got this right.**

**Timezone, DST, and the local-date question — I checked, and they are derivable, so I am not raising
them.** "The booking's local date" is not undefined: an IANA zone is carried on the provider record
(`migrations/000020_availability_ddl.up.sql:66,92,111` all `timezone TEXT NOT NULL`;
`availability/bun_store.go:64` `COALESCE(ps.timezone, 'UTC')`; `availability/validation.go:133-139`
validates it and fails closed on an invalid zone), and `ADR-007:113` states the rule — "Provider
timezone | Stored on the provider record; used to interpret weekly block times". DST is handled by the
repo's own position at `ADR-007:116`: "DST transitions | Handled by the IANA timezone library". The
one residual — a local wall-clock instant that **does not exist** on a spring-forward date — is
already bounded by the requirement itself, because a tier whose instant cannot be placed cannot be
shown to close before `slot_start` and therefore lands in the refusal path. `public.tenants.timezone`
also exists (`models/public.go:68`, nullable) and is the wrong source to prefer, but preferring
wrongly is not a build obstruction. **No finding.**

**The day-anchor formula's arithmetic is right, and it exposes B6′.** `min(<instant>, slot_start − 1s)`
handles every case of the *opening* edge: an instant before `slot_start` opens the window at the
instant; an instant at or after it opens at `slot_start − 1s`; a booking whose local date differs
from the reminder's fire date cannot arise, because for a day-anchored tier the fire date **is** the
booking's local date by definition; and `slot_start` on the *next* local day (the 23:00 case) opens
the window ~15 h early, which the offset arithmetic already covers. **No schema or config change is
needed beyond what the ADR already names**: `reminder_tiers` is an existing allowlisted `JSONB` key
(`bookingconfig/allowlist.go:38`), so carrying an instant in its value is a value-shape decision and
**not** a migration-policy §1 chain item; the reconciler that must read it does not exist yet, so
there is nothing to widen; and `:1393` already records the new obligation on `product` — "any
day-anchored tier must state its firing instant, because the requirement is a property of the value
and a value with no instant cannot satisfy one". **On B2′'s own terms: answered, and implementable.**
The defect is not the property; it is the disposition the property is paired with.

#### B5′ — BLOCKING: rule 2's `CounterKey` is not expressible through the port it charges, and the port turns the rejection into a total denial

`docs/adr/ADR-030:881` states the bound as a literal struct:

> ≤ **20 notice dispatches per tenant per minute**, charged as one `Incr` on the **sustained caller
> window**: `CounterKey{Tenant: kid, Target: ""}` with `Window{Name: "", TTL: time.Minute}` … both
> halves must be written down or **the limit is not expressible through the un-widened `Incr`**.

`CounterKey` has **three** fields (`ADR-028:66-70`: `Tenant`, `Subject`, `Target`). In Go,
`CounterKey{Tenant: kid, Target: ""}` leaves `Subject` at its zero value. **And an empty `Subject` is a
hard error in both landed `Counter` implementations and in the port's own contract:**

- `apps/core/internal/cache/counter.go:56-58` — `if key.Tenant == "" || key.Subject == "" { return … "tenant and subject are required" }`
- `apps/core/internal/availability/counter.go:186-188` — the same guard on `InMemoryCounter`
- `apps/core/internal/availability/counter.go:49-51` — the port contract: "**ANY** error means
  'counter unavailable' and the consumer MUST **deny** (fail-closed per ADR-023:106)"
- `apps/core/internal/availability/counter_test.go:111-112` — the landed test asserts `"empty subject"`
  **is** an error
- `ADR-028:99` states the same normatively: "empty `Tenant`/`Subject` rejected"

**Why this blocks and not merely improves.** The failure direction is **100 % denial of every notice
dispatch**, and it is not recoverable by the builder: the port contract turns the error into a deny,
and `:880` forecloses the other repair — "**no widening of the `Counter` port is requested by this
ADR**". So the literal implementation denies everything, and the one amendment that would fix it is
explicitly out of scope for this ADR to request. The rule's own sentence asserts the opposite — "the
limit **is** expressible through the un-widened `Incr`" — and that assertion is false on the third
field. Meanwhile the alternative a builder *will* reach for is a decision the ADR does not make: to
charge **per tenant** (rule 3: "The limit is per-tenant, so a tenant's own write volume can never
consume another's dispatch capacity") the `Subject` slot must hold a **per-tenant constant**, which
the ADR never names; and if a builder instead charges per `(tenant, subject)`, the bound silently
becomes a *per-subject* rate and rule 3's fairness property changes meaning. Either way the builder
invents something this ADR does not say, which is the test I have applied for four rounds.

**This is `ADR-028`'s own B1 shape, on a different field.** `ADR-028:636` records that a
`Window.Name` regex rejecting `""` "would have denied 100 % of availability traffic" — the identical
failure mode, on the identical port, found and fixed by the same reviewer class three weeks ago.

**The fix is small and I am not dictating it** — one named `Subject` value plus a sentence. The
natural choice is a per-tenant constant (which hashes to `IdentityHash(kid, <const>)` and so is a
**different bucket** from availability's `IdentityHash(kid, userID)` — `counter.go:59` — and
therefore does not collide with the existing caller tier), but whether the notice limiter is per-tenant
or per-subject is a **rule** decision and it belongs to the architect. What cannot stand is a
normative struct literal the port rejects.

**And it is mine.** My round-3 block (`:3215`) states: "`ADR-028:66-70` is the `CounterKey` struct,
`:77-80` the `Window` struct … so `CounterKey{Tenant: kid, Target: ""}` with
`Window{Name: "", TTL: time.Minute}` is expressible through the un-widened port, exactly as `:795`
states." I checked `Window.Name` and `Target`. **I did not check `Subject`.** I verified the
constituents I was already looking at and generalised to the property — which is precisely the
fallacy `security` raised against this fold at round 3 and which `:1371` now names in this document:
"**A probe that greps for the shape of a fix cannot tell a working fix from a stated one.**" I found
it by reading the literal against the adapter, not by any pass, which is the same result `:1365`
reports for its own findings.

#### B6′ — BLOCKING: the tier requirement gives two opposite dispositions for the same case, and each sentence negates the other's verb

The requirement and its implementation paragraph sit **six lines apart in the same `####` subsection**
(`:421`–`:431`) and assign **opposite** dispositions to the **same** case — a day-anchored tier whose
instant is at or after `slot_start`, which is precisely the 07:30-booking case B2′ exists for:

- **`:423`** (the bolded requirement): "a tier whose window would open at or after `slot_start` is
  **not schedulable** — the reconciler **refuses** it, counts it, and alerts it. It is not silently
  dropped and **it is not clamped**."
- **`:429`** (the implementation paragraph): "**the due window is `min(<that instant>, slot_start − 1s)`
  — an anchor whose instant falls at or after `slot_start` is **clamped** to `slot_start − 1s`, which
  is **its last schedulable moment** rather than a licence to fire late."

`:429` is not merely a different emphasis; it **names the clamped instant as schedulable**, which
means the notice fires. `:423` says the tier is not schedulable and explicitly forbids the clamp.
Same predicate (`:429` defines "the window opens" as "the tier's wall-clock instant", so "window would
open at or after `slot_start`" ≡ "instant falls at or after `slot_start`"), same actor (the
reconciler), opposite outcome, and each sentence negates the other's verb in as many words.

**`:429` also contradicts itself.** Under its own arithmetic the clamped window is
`[slot_start − 1s, slot_start − 1s + lead)`, which **does not close before `slot_start`** for any
`lead ≥ 1s`. So `:429`'s own next sentence — "A tier whose window **cannot close before `slot_start` at
all** is **refused**, not clamped" — fires on `:429`'s own clamp. The paragraph clamps and then refuses
the thing it clamped.

**Why this blocks rather than improves.** The two dispositions have opposite, customer-visible
outcomes on a reachable booking, and they are not both survivable:

- Under **clamp**, a notice is dispatched at `slot_start − 1s`. D4's "late, never absent" holds; the
  disjointness argument at `:419` holds; the guarantee at `:435` is true.
- Under **refuse**, **no notice is sent at all**. The reminder is **absent** — the exact failure class
  `:427` exists to eliminate ("Not late — **absent**, and **silently**") — and `:435`'s guarantee,
  which is made *conditional on this very requirement*, is false for every day-anchored tier past
  `slot_start`. Refusal makes it *visible* rather than silent, which is an improvement over the
  round-2 defect, but it is still absence, and `:435` promises otherwise.

Three readings are available to a builder — refuse (`:423`), fire at `slot_start − 1s` (`:429`'s first
clause), or clamp-then-refuse (`:429`'s two clauses together) — and the ADR supplies no precedence.
That is the same defect class this ADR states at `:713` about D9, in the ADR's own words: "**A
control whose enforcement depends on which of two sentences in the same cell the implementer reads is
not a control.**" It is also the same shape as the architect's own round-4 finding 3, where an
enumeration contradicted its own must-not-flag half.

**Which way I think it should go, since a reviewer who only says "pick one" is less useful.** The
**clamp** is the better engineering answer: it preserves D4's headline guarantee, it needs no new
signal, and it costs one second of lead time on a booking whose `morning_of` was never going to be
useful anyway. The refusal is better only if the ADR also amends `:435` to say the guarantee is
conditional on a tier being **schedulable**, not merely **required to close** — which is a real
weakening of the headline claim and would need to be stated as one. **Either is acceptable; having
both in one subsection is not.** R9's owner table at `:838` currently carries the same pair, so the
mirror is wrong in the same way and needs the same edit.

#### N5 — three of the architect's eight round-4 self-audit corrections are recorded as landed and are not in the text (non-blocking on substance; the disposition record is what is wrong)

`## Response to review — round 3`'s findings 5, 6 and 7 each describe a correction to **D9's invariance
argument** and each claims the text was changed. I re-read the paragraph — `:741`, the only place the
argument is stated — and **all three are unchanged**:

| Finding | What `:1360`–`:1362` claims | What `:741` actually says |
| --- | --- | --- |
| 5 (`:1360`) | "the text now names the **five suppression-relevant** values (`d`, `f`, `transient`, `c1`, `c2`) and says why the gauge is excluded rather than leaving it to be counted" | still lists **six** — "…`c1`, `c2`, and `pending_gauge`" — then says "hold **all five** fixed", with no statement of why the gauge is excluded |
| 6 (`:1361`) | "**There is no `S` in this shape** … the subtraction is not zero, it is **undefined**. The text now says so" | still ends "and **`D` is the `S`**" |
| 7 (`:1362`) | "D5's table has **four** `TERMINAL` rows, so `FAILED` is six slugs … **Corrected**, with the arithmetic now stated so it can be checked against the table rather than trusted" | still says "`f` (`FAILED`, over `transient` + **both terminal classes** + `decrypt-failed`)" — the exact wording the finding calls the factual error |

Non-blocking individually: `f` is tenant-visible either way, so the invariance argument's substance
(hold the tenant-readable values fixed, vary `c3`/`c4`, nothing a tenant can read changes) and the span
test's conclusion are unaffected by how many slugs `f` aggregates. **But the disposition record is
demonstrably wrong in three places**, and a reviewer or auditor reads the disposition table last and
trusts it — which is the same reasoning `:1179` gives for the content pass ("a correction applied to
prose and not to the table beside it is a stale claim in the place a reader looks last"). Given that
finding 3 of the same list *was* blocking, a self-audit whose "corrected" rows are unverified is not
currently a trustworthy instrument. **Route:** apply the three edits to `:741`, or downgrade the three
claims. Cheap either way; the fold should not ship claiming them.

#### N6 — the tier refusal needs a signal that D5's closed vocabulary and D9's five signals do not provide (non-blocking; the action is named, the carrier is not)

`:429` requires the refusal to be **counted and alerted**, explicitly rejects `notification_suppressed_total{recipient-unresolvable}` as the class, and says it "alerts on the operator's side and is **recorded against the tier id**". No such carrier exists:

- D5's vocabulary is **closed at ten** with "**any code not in it is not in the vocabulary**" (`:485`).
- D9 rules "**Five named signals**" (`:687-693`); none is a configuration-defect counter.
- D9's partition is stated as total **over D5's ten slugs** (`:705`, `:711-720`), and its totality test
  is specified as enumerating those ten — so adding a non-slug to the partition would contradict the
  test's own stated domain.
- D6's label rule is "`kid` + scope labels only" (`:552`), while `:429` asks for the **tier id** — and a
  tier is not a `template_id` (D1's reminder arm is `reminder:{booking_id}:{template_id}`; the tier
  selects, the template renders).

So a builder must invent a sixth signal and its label set. The *obligation* is unambiguous, which is
why this is not blocking; the *carrier* is not. One clause naming it — or an explicit statement that
the tier refusal rides on the existing operator-side counters under a `tier` label — closes it.

#### N7 — the D9 partition, verified independently: total, disjoint, and 3 + 7 (non-blocking; a confirmation)

I re-derived D5's classes and D9's split from the tables rather than from the disposition row,
because the brief asked and because `:1381` is wrong (see N8).

D5's table at `:489-498` has **exactly four `TERMINAL` + alert rows** — `cross-tenant`,
`template-unknown`, `ciphertext-null`, `backpressure-exhausted` — plus **two** `RETRYABLE →
FAILED_TERMINAL` (`decrypt-failed`, `transient`) and **four** `SUPPRESSED` (`recipient-absent`,
`recipient-unresolvable`, `consent-withdrawn`, `kill-switch-off`). **Ten total, confirmed.**

D9's split at `:717-718` partitions them: **tenant-visible = 3** (`transient`, `consent-withdrawn`,
`kill-switch-off`) and **operator-only = 7** (the remaining). Union = all ten; intersection = ∅. **The
partition is total, with no gap and no overlap.** My independent confirmations of the two review
blocks' claims: `decrypt-failed` is on the operator side, and the **must-not-flag / must-flag halves
of D9's shape are simultaneously satisfiable** — `attempt_total` drops `SUPPRESSED` from the tenant
view (`:706`) and `failure_total` carries `{transient}` only (`:705`), so no tenant-readable series
equals `D = c1+c2+c3+c4`, and varying `c3`/`c4` with the five suppression-relevant values held fixed
changes nothing a tenant can read. The only thing missing is the `:741` text carrying that conclusion
in its corrected form (N5). **I concur with `security`'s S-b and S-c dispositions as folded.**

#### N8 — the extended probe reports an invariant that is arithmetically impossible as written (non-blocking, but it is the probe the brief asked me to distrust)

`:1381` describes the probe's `decrypt-failed` check as asserting "the partition is **7 tenant + 7
operator = 10 distinct**". **7 + 7 = 14, not 10.** The correct description of what the probe parses is
**3 tenant + 7 operator = 10 distinct** (N7). The probe itself may well implement the right check and
only its *description* be wrong — but the description is the only record of what the 87/87 run
asserted, and it is self-contradictory on its face. This is the fourth instance across this fold of the
disposition/descriptive layer asserting a property the text does not carry (N5's three, this one),
and it is the concrete reason I did not accept "87/87 PASS" as evidence and re-derived the partition
by hand instead.

**Spot-check of the probe's other populations, which do hold.** I re-ran the anchor resolver myself:
**125 headings, 150 internal `#` links, 0 broken** (the architect reports 124/148/0; the one-count
difference is a counting-convention boundary, and **0 broken is the claim that matters and it
reproduces**). I specifically confirmed the round-4 fix at `:629` — "The saga's direct sink call is
acknowledged as a bounded gap" is now a real `####` heading and
`#the-sagas-direct-sink-call-is-acknowledged-as-a-bounded-gap` resolves, so the previously
always-dead link is genuinely fixed rather than restated.

#### The architect's eight self-audit findings — 7 verified fixed, 1 partially, and the self-audit itself is not yet a trustworthy instrument

I checked each against source, not against the disposition row.

1. **Enumeration contradicted its own must-not-flag half (the "would have cost a build" one) — FIXED, and this was the right catch.** I confirmed the three facts that made the original scoping wrong: `tenant_template.invitations` **does** carry `email_lookup` (`migrations/000025_tenant_identity.up.sql:120`, `email_lookup TEXT UNIQUE`) so a tenant-schema read does legitimately name a routing column; **every** tenant-scoped query in this repo is unqualified (`bun_store.go:144` `FROM bookings`, `:151` `FROM bookings`, `:179` `SELECT id FROM bookings`), so the old prefix carve-out protected a qualification the codebase never uses; and the sanctioned Phase-B read (`:342-346`) contains **both** `models.SchemaName(kid)` and an unqualified `SELECT encrypted_email FROM users WHERE id = $1`. Forms 3 and 5 are now scoped by what names mean — routing columns only, anchor-only tables only, with `users` explicitly excluded (`:317`) and `encrypted_email` explicitly excluded (`:315`) — and the must-not-flag half is written **as compilable-shaped code** (`:339-346`) so a builder can check the guard against it. I walked the sanctioned read against all five forms: it trips none.
2. **Evidence-table stale `public.go` locators — FIXED.** `:1120` now reads `:57-74` with `:64` `schema_name` and `:73` `deleted_at`, matching `models/public.go:64` (`SchemaName string`) and `:73` (`DeletedAt *time.Time`, soft delete).
3. **Dead internal link — FIXED** (see the probe spot-check above).
4. **`journey/service.go:768-770` → `:768,773-774` — FIXED, exactly right.** `:767` is the `Send` call, `:768` the `fmt.Fprintf` to stderr, `:769-770` two closing braces, `:773` `s.storeOutcome(ctx, op, idemKey, 201, out)`, `:774` `return out, 201, nil`. The two-part claim now carries both parts at both sites (`:53`, `:515`, `:1142`).
5-7. **The three D9 corrections — NOT LANDED.** See N5. This is the one place the self-audit failed, and it failed the same way the round-2 fold failed S-c: the disposition asserts a fix the text does not carry.
8. **Live superlative — FIXED.** `:699` now reads "the sharpest finding this section has had — found in round 1, narrowed in round 2, and only actually closed in round 3", which is the same claim with a date on it.

**Net: the self-audit found a real blocking defect that I missed, and three of its eight fixes are
recorded but absent.** The instrument works when it reads and does not reliably work when it asserts;
that is now measured, not assumed.

#### Implementability of D1–D11 after the fold — one place per ruling

Adversarial pass, asking only: can a Go developer build this to spec without inventing something the
ADR does not say?

| Ruling | Verdict | The load-bearing check |
| --- | --- | --- |
| **D1** | **Buildable** | Identity is one closed union at `:91-99` with `{from}` on all four booking arms; the count reconciliation at `:122` distinguishes six sites / seven emissions / five arms and does not need a reader to guess which is meant. Re-derivation stands: 7/7 distinct |
| **D2** | **Buildable** | Per-channel rows each carry decision + basis; the two OPEN items are named with owners (Q2 → `product`, `:171`); the SMS row's own non-stability is stated rather than hidden (`:175`). A builder can ship Option A without answering Q2 |
| **D3** | **Buildable** | Phase A/B split is stated with the counter that evidences each; the kill switch has a default, a fail-closed disposition, a **forbidden** override (`:364`), and a required test for the branch CI never exercises (`:363`). Guard (d) is implementable as specified — two of its three sources need an AST walk, and the idiom is present twice (`availability/counter_test.go:5,138-139`; `cache/contract_test.go:4-5,76-81`) |
| **D4** | **BLOCKED on B6′** | See above. Everything else is buildable: the two clocks, the three honest limits, and the materialization precondition with a named enumeration source and owner (R13) |
| **D5** | **Buildable** | Ten canonical slugs with class, bound and recoverability; the bound is a number (`:502`); the one-interface/two-contracts resolution keeps the port uniform and makes the invitation carve-out a **call-site** decision (`:506`), which is the shape that does not re-create `SilentEmailSender` one layer up |
| **D6** | **Buildable** | Four rules, a closed per-template fact schema with a registration-time refusal, a stated retention number **with an owner** (`:567`), and a scope-term obligation table rather than a query filter |
| **D7** | **Buildable** | Every stream parameter named including `Replicas` (B8 discharged); the two-sided `MaxAge` bound with the dedup invariant as the reason; the worker runtime named (`cmd/notify-relay`) against a real precedent (`cmd/audit-relay/main.go:26,76,99`); the seam's placement ruled with `TKT-099:51`'s reversal justified |
| **D8** | **Buildable** | `TenantModels()` membership is a mechanical requirement, the sweep's five items are all named including the `schema_name` **runtime** assertion (`:667`) and the one-`WithSearchPath`-per-tenant invariant (`:669`) |
| **D9** | **Buildable as a shape; the text at `:741` carries a stale count** (N5, non-blocking) | Five named signals, closed label sets, a total partition required by a failing build, a span test rather than a forbidding sentence, and the cost stated plainly (`:745`). Nothing here forces a builder to invent |
| **D10** | **Buildable** | Two classes with tracked authority, the untracked source disclosed and re-grounded, every template declaring a purpose, and the one question the ADR declines to decide named as `product`'s with its cost |
| **D11** | **Buildable** | Every deferral has an owner and a trigger; R11/R11b/R12/R13/R14/R15 are distinct and correctly split; rate and queue bounds are both numbers with the arithmetic shown |

**One ordering question, answered: the first slice is coherent, and no builder faces an unresolvable
ordering.** Phase A is the majority of the work and none of it is blocked by R11, R12 or guard (d):
the dispatch/attempt records, the widened `EmailSender` (a **semantic** widening, `:912` — not a
signature one), the template registry, the `notify.` stream, `cmd/notify-relay`, the sweeper, the
reconciler, R13's per-tenant `EnsureTenantSchema` sweep, the rate limiter and the metric shape all
build and test under Phase A with every attempt terminating `SUPPRESSED{recipient-unresolvable}` or
`SUPPRESSED{kill-switch-off}`. `DELIVERED` being unproducible until R12 is a **counter that does not
move**, not a build obstacle, and it is stated as such (`:504`, R12). **The two ordering constraints
that do bind are stated in the ADR**: R13 must complete before the worker or the reconciler starts
(`:455`, `:868`), and guard (d) is a **Phase-B precondition** that lands with R11's column (`:321`).
The reconciler's three inputs all exist (`bookings.status`, `bookings.slot_start`,
`org_booking_policies.reminder_tiers` — `models/tenant.go:89-108` with no index on `Booking`, which
R4 already carries). I looked for a cycle and did not find one. **Coherent.**

#### `TKT-144` / `TKT-151` / `TKT-155d` — fourth confirmation: **both SURVIVE**, unchanged

Unchanged from rounds 1–3, and the fold re-cut none of them.

**`TKT-144`: SURVIVES IN SUBSTANCE — RE-CUT REQUIRED.** **Not superseded.** Its five in-scope bullets
(`:28` transport pin, `:29` template allowlist, `:30` per-tenant sender identity, `:31` fail-closed,
`:48` fail-open rejection) are adopted unchanged, and `:48` is D5's governing asymmetry. What dies is
its build surface, because `:28` scopes it to "the one sanctioned sender implementation behind the
TKT-099 interface" and **both** that interface (D3 rule 2) and that implementation (R12 — no transport
exists) are invalidated. Its missing `- **Priority:**` and `- **Agents (lifecycle):**` fields are
still missing, and `AGENTS.md` requires both.

**`TKT-151`: SURVIVES IN SUBSTANCE — RE-CUT REQUIRED, and still UNBUILDABLE from ADR-030 alone.**
**Not superseded.** All four of its scope bullets (`:21-25`) are the right build and none is wrong, but
every one of its ACs is an implementation AC against a sender that does not exist and a port shape this
ADR has now fixed. I re-verified `:806`'s sharpest observation: `rg '"net/smtp"'` across all Go sources
returns **no matches**, so its `:44` AC ("Exactly one send path; grep shows no second SMTP site for
booking mail") is **already trivially true today and stays trivially true after the build**, because
adopting a transport creates the first SMTP site. The mechanical check with real content is D3 rule 2
(a) — exactly one *decrypt* site, enumerated, failing on a third.

**`TKT-155d`: no re-cut required by this ADR** (I concur, fourth time). Its server half is now
specified rather than unowned; its read/unread and live-region ACs stay unimplementable until Q2 is
ruled; and nothing about its a11y AC requires a realtime plane (R1).

**Phase A does not re-cut either ticket, and the reason is unchanged:** Phase A ships no mail to any
enrolled subject, so it discharges **none** of either ticket's ACs — it builds the machinery they wait
on.

**Fourth re-verification, as required — `git diff --stat` AND `git status --porcelain` on all three:**

```
docs/tickets/TKT-144-booking-notification-channel.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-151-notification-transport-build.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-155d-notifications-e2e.md             git diff --stat → empty   git status --porcelain → empty
```

No Go source, no migration, no `docs/architecture/` file, no `ADR-007`/`ADR-002` body, and no status
line was modified by this review. **This determination is mine as owner, and the ADR's handoff rows at
`:891`–`:893` record it with the correct attribution.**

#### AC9 — **not satisfied**

AC9's pass bar (`TKT-229:303`) is a recorded `backend-lead:` verdict carrying `ACCEPT`, from a reviewer
who is not the author. This verdict is `CHANGES-REQUESTED`, so **AC9 remains unchecked**, and AC10 with
it. The path to a clean verdict is **two items, both narrow**: state one disposition for a day-anchored
tier whose instant is at or after `slot_start` and delete the other (B6′), and name a `Subject` value
for the per-tenant limiter or rule on per-subject (B5′). Everything I have raised across four rounds
that is not one of those two is folded.

I am recording explicitly that I looked for a blocking defect beyond these two and did not find one. I
re-derived the D5 classification and the D9 partition by hand (N7), re-ran the anchor probe
independently (0 broken), and read D1–D11 adversarially for implementability. **The places I expected
this round's defects — the guard-(d) enumeration and the D9 invariance — hold.** The defects I found are
in the *tier requirement* and the *rate limiter*, neither of which this fold rewrote heavily, which is
itself a small argument for the fold's quality.

#### Evidence run (read-only, 2026-10-06)

`journey/service.go:129-130,126,135-154,736-743,750-775` · `email.go:12-14,24,53-54,68,71-76,79,83,92` ·
`booking/settlement.go:58-62,80-86` · `booking/bun_store.go:144,151,179,188-206` ·
`booking/{cancel.go,saga.go,service.go}` emission sites per the round-3 table ·
`models/tenant.go:89-108,244-249,399-407` · `models/public.go:57-74` ·
`models/tenant_identity.go:43-51,113-121,166,173` · `models/{models_test.go:60-80,anchor_test.go:33-48,105-145}` ·
`migrations/000025:15-16,41-44,77-83,117-121` · `migrations/000009:62-63` · `migrations/000026:45-50` ·
`migrations/000013:1-21` · `migrations/000003:275` · `migrations/000011:94-95` ·
`migrations/000020_availability_ddl.up.sql:66,92,111` ·
`authz/pii.go:62-66,81-83` · `authz/enrollment_bun.go:217` · `authz/bun_repo.go:290` ·
`openbao/{email_encrypt.go:14-23,59-75,kek.go:89-171,transit.go:200-208,314,kid.go:45,207}` ·
`cache/counter.go:45-68` · `cache/{client.go,ratelimit_dimensions_test.go}` ·
`availability/counter.go:31-59,90-133,175-199` · `availability/counter_test.go:51-125` ·
`availability/{query.go,bun_store.go:64,validation.go:133-139}` ·
`availability/counter_test.go:5,138-139` · `cache/contract_test.go:4-5,21-33,76-81` ·
`audit/relay/{stream.go:11-38,nats.go:95,102}` · `db/{doc.go,setters.go:25-34,db_test.go:54-59,rls.go:91}` ·
`bookingconfig/allowlist.go:38` · `cmd/core/serve.go` · `cmd/audit-relay/main.go:26,76,99` ·
`docs/adr/ADR-007:{297,405-407,706-747,812-813,825}` · `docs/adr/ADR-028:{55-99,636}` ·
`docs/adr/ADR-025:{69,75,89}` · `docs/adr/ADR-017:{49,64,69}` · `docs/architecture/crypto-layers.md:{26-27,44,46-47}` ·
`docs/tickets/TKT-229:303` · `docs/adr/README.md:12-13`.

**Every citation above was re-resolved this pass — 30 files, 150+ `path:line` pairs.** Findings:
**2 blocking** (B5′ at `cache/counter.go:56` / `availability/counter.go:186` against
`ADR-030:881`; B6′ at `ADR-030:423` against `ADR-030:429`), **4 non-blocking** (N5, N6, N7, N8),
**0 out-of-range citations**, and **0 citations whose claim the cited line does not carry** — including
the two the fold corrected, both of which I confirmed exact.

### security — round 5 — 2026-10-06 — ACCEPT

- **Reviewer:** `security`, fifth round, on the round-4 folded text (`c287b868`). Same remit as rounds 1–4: the
  ADR's `security` tag and the routing rule at `docs/adr/README.md:10`. Not the author
  (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06T02:58:01+08:00`, the exact system clock at the moment of writing (`date -Iseconds`).
- **Verdict:** **`security: ACCEPT`**, plain and unconditional, on the security surface I own. **All five
  round-3 items are closed on substance.** One guard I was told to try to break **held**, and one invariance I
  was told to test for completeness **is complete for the tenant-readable metric span**. I found **no blocking
  finding**, and I record eight non-blocking observations with `file:line` because a clean verdict with no
  defects recorded would misrepresent the fold.
- **What this round is, in one sentence:** the architect's own warning predicted defects in "the guard-(d)
  enumeration and the D9 invariance argument, the two places I rewrote most" — **the enumeration survived my
  break attempt intact, and the invariance argument is sound, but the prose *about* the invariance still carries
  three self-disclosed errors the fold says it corrected.** I reached the same three independently before reading
  `backend-lead`'s round-5 block, which independently reports them as N5 and as non-blocking; I concur with that
  grading and say why below, because the reason is the whole verdict.
- **Scope of verification (round 5, re-derived from source, not from the disposition tables):**
  `apps/core/internal/authz/{pii.go,bun_repo.go}`, `apps/core/internal/models/{membership.go,tenant.go,tenant_identity.go,anchor_test.go}`,
  `apps/core/internal/booking/bun_store.go`, `apps/core/internal/availability/bun_store.go`,
  `apps/core/internal/availability/counter_test.go`, `apps/core/internal/cache/contract_test.go`,
  `apps/core/internal/journey/service.go`, `apps/core/internal/bookingconfig/allowlist.go`,
  `apps/core/migrations/{000003_rbac_membership.up.sql,000009_pii_blind_indexes.up.sql,000025_tenant_identity.up.sql}`,
  `docs/adr/{ADR-007-booking-scheduling-engine.md,ADR-025-tenant-isolated-identity.md}`, `docs/adr/README.md`.
  **Twenty distinct code/document locators re-read against the line they cite; twenty carried the claim.** I did
  not re-verify the architect's 288-pair sweep or the 89-point probe (see observation 8 — the probe is not a
  tracked artefact, so its pass count is a claim and I spot-checked its *conclusions* instead).
- **No file was modified by this review except this block and the ticket's decision log.** All six earlier
  reviewer blocks — mine at `:1589`, `:2325`, `:2808`, and `backend-lead`'s three — are byte-untouched. I
  appended **after** the concurrently-landed `backend-lead` round-5 block rather than in front of it.

---

#### 1. My round-3 checklist, rebuilt from my own block and re-verified item by item

Built from the four "Changes requested" in my round-3 block plus B2′ from `backend-lead`'s, not from the fold's
disposition table. **Five of five closed on substance.**

| # | My round-3 item | Verdict | What I verified, and how |
| --- | --- | --- | --- |
| **S-a** | Guard (d)'s FAIL predicate did not cover `WithSearchPath(ctx,"public")` + `email_lookup`, so the builder I named could resolve the wrong recipient silently | **CLOSED — and this is the strongest result in the fold** | I wrote my round-3 bypass again and walked it against all five forms; it trips **three** of them, including the enabler I named. Full trace in §2 below. The scoping-by-meaning fix does **not** re-open the false positive — I checked the sanctioned Phase-B read against all five forms individually. Guard (d) is now closed over two surfaces, the fixture is the chain, and it is a **Phase-B precondition** (`:321`), which closes the "already handled under Phase A" misreading |
| **S-b** | D9's oracle closure was asserted and refuted by the ADR's own arithmetic | **CLOSED AS A SHAPE. The closure is genuinely established; three prose errors about it remain (observations 1–3)** | Re-derived the tenant-readable set from D9's own label sets and the D5 table: **no tenant-readable series contains `c3`, `c4`, `c3+c4` or `D`**, so my round-3 subtraction is **dead** — `attempt_total` has no suppression outcome at all, and `failure_total` has no `suppressed` reason. Dropping rather than renaming was the right call and I say so. See §3 for completeness and for the one route the span test cannot cover |
| **S-c** | `decrypt-failed` sat in no visibility bucket, and the split did not determine the implementation | **CLOSED, and total** | Assigned operator-only on my reasoning, adopted without softening (`:718`). I derived the partition **by hand from D5's table rather than from the split table**: D5 has 4 `TERMINAL` + 2 `RETRYABLE` + 4 `SUPPRESSED` = **ten**; the split is **3 tenant + 7 operator**; the union is all ten and the intersection is empty. **No gap, no overlap**, and totality is now required by a failing build rather than asserted (`:720`) — the class fixed, not the instance |
| **S-d** | Three locators named lines that exist and say something else | **CLOSED — all three corrections verified exact against source** | `ADR-025:75` is §6's body and carries every clause attributed to it. `tenant.go:89-108` is exactly `type Booking struct {` … `}` with no index declared. `journey/service.go:129-130` is the quoted comment with the word *decrypt* on `:129`, **and `:128` is a blank line** — the fold did not "correct" a good locator into a worse one this time. The verbatim quote at `:265` is byte-exact against source. Full table in §6 |
| **B2′** | `morning_of` is a day-anchored tier, so `slot_start >= now()` dropped it permanently and silently | **ANSWERED IN THE REQUIRED FORM — the property is now required, not asserted** | The requirement is a **MUST on the vocabulary** with a refuse / count / alert path and an explicit "not silently dropped and not clamped", mirrored in R9's owner table, and D4's disjointness proof now reads "right *conditional on* the requirement". I verified `morning_of`'s premise from source and tested the day-anchor formula on three cases in §4. **One contradiction remains inside the requirement** — `backend-lead`'s B6′, which I confirm independently and which is theirs; see §4 |

**And the fold's own standard was met where it matters.** Every one of the four round-3 changes that asked for a
*property* rather than a *sentence* got a property: guard (d) is a closed enumeration with a chain fixture and a
Phase-B precondition; the oracle closure is a span test that fails the build; the visibility split is total by a
failing test; the tier requirement is a MUST with a named refusal path. **This is the first round in which I
found no defect in text written in response to my own findings** — and that is the specific thing I have tested
for since round 2, so I am recording it rather than leaving it implied.

---

#### 2. Guard (d) — I tried to break it and could not

My round-3 bypass, verbatim from my own block, against the new five-form enumeration:

```go
db.WithSearchPath(ctx, "public", func(tx *sql.Tx) error {          // → form 2
    row := tx.QueryRow(`SELECT encrypted_email FROM users
                        WHERE email_lookup = $1`, tag)             // → form 3
    ...
})
tag, _ := blindIndex.BlindIndexEmailLookup(ctx, invEmail)           // → form 4
```

**It trips three of the five forms, and the third is the enabler I named last round.** Form 2 fires on the
`"public"` schema string; form 3 fires on `email_lookup` *unconditionally*, which is the fix that matters because
the statement carries no anchor token at all; form 4 fires on the tag producer, which the first version omitted
precisely because its doc comment reads as a hash rather than a read. I verified that doc comment from source:
`apps/core/internal/authz/pii.go:63-64` says "**BlindIndexEmailLookup returns HMAC-SHA256(email) for the
public.users / public.invitations email_lookup columns**" — so form 4's justification is textually exact, not a
characterisation, and the first version's omission was the predictable error of reading a doc comment for intent
instead of for what it names.

**Four variants I tried to get through, and why each fails:**

1. **`SET LOCAL search_path TO public` instead of `WithSearchPath`.** Form 2 names `SET search_path`, not `SET
   LOCAL search_path`, so a substring-matching implementation would miss it. It does not survive the *scope* of
   form 2, which is "**anywhere on the notification path**" — and I verified that scope is load-bearing rather
   than decorative, because the repo's own sanctioned idiom is string concatenation, not a literal:
   `apps/core/internal/booking/bun_store.go:305` reads `"SET LOCAL search_path TO "+quoted`. A literal-walk over
   the whole package finds the non-`tenant_*` schema string wherever it is produced. **This is why "anywhere"
   is the operative word, and the enumeration has it.**
2. **An ORM builder instead of a SQL literal** (`bun.NewSelect().Table("users").Where("email_lookup = ?", tag)`).
   Form 3 covers the routing column "**anywhere on the notification path, qualified or not**", and the token
   still appears in a string literal. Caught.
3. **Qualified with the tenant schema** (`tenant_5.users WHERE email_lookup = $1`). Form 3 is unconditional and
   form 5 covers anchor-only tables "qualified or not", so the qualification does not launder it. Caught. This is
   the case the architect's self-audit finding 3 caught in the *other* direction, and its fix is right for it:
   I confirmed `apps/core/internal/models/tenant_identity.go:114` is `bun:"table:users"` on the tenant-side
   `TenantUser` — unqualified, under a tenant search path — so the carve-out it removed protected a qualification
   **this codebase never uses**. I re-derived that claim independently: `booking/bun_store.go` contains five
   unqualified `FROM/UPDATE/DELETE/INSERT` statements against tenant tables and zero `tenant_*`-qualified ones.
4. **A locally re-implemented keyed hash instead of `authz.BlindIndexer`.** Not a bypass of the enumeration but
   a *sixth form*, and the ADR already governs that case explicitly: "**Widening the enumeration is an ADR-level
   decision, not a code tweak**" (`:352`, quoting `anchor_test.go:33-36`, which I verified carries that sentence
   verbatim). The frozen-set rule is the right answer here and it is now stated.

**The must-not-flag half admits the sanctioned resolution — checked form by form, because getting this wrong is
what would have cost a build.** The architect's self-audit finding 3 is right that its first enumeration forbade
`encrypted_email` and `users`, both of which appear in the sanctioned read, and that the guard would have failed
its own second half on the first Phase-B build. Against the fold as it now stands:

| Form | Sanctioned Phase-B read contains it? |
| --- | --- |
| 1 — anchor objects (`public.users`, `models.User`, …) | **No.** It passes `models.SchemaName(kid)`, and form 1 names *anchor* types, not the `models` package |
| 2 — non-`tenant_*` schema string | **No.** `models.SchemaName` composes `tenant_{tid}`; I verified `tenant.go:244-249` returns `"tenant_" + tenantID` **after** `ValidateTenantID`, and the call produces no literal for a literal-walk to reject |
| 3 — routing columns `email_lookup` / `sub_lookup` | **No.** `encrypted_email` is excluded from form 3, with the reason stated |
| 4 — blind-index tag producer | **No.** No `authz` import on the resolution leg |
| 5 — anchor-only tables | **No.** `users` is excluded from form 5, with the reason stated |

**So the fix is genuine in both directions: my chain is caught and the sanctioned resolution is not.** That is
the check the fold was rewritten for and it now passes. Two scoping decisions I endorse specifically: excluding
`users` from form 5 is *required* (it is simultaneously the anchor and the Phase-B destination —
`membership.go:93` and `tenant_identity.go:114`), and including `invitations` is *reasoned* rather than arbitrary
(a tenant-schema invitations read is legitimate in general, but R10 puts notices about invites out of scope, so
the notification path has no business naming it — a stated reason, not a name list).

**Implementability: yes, in the idiom the ADR names, and I verified every precedent citation exactly.**
`counter_test.go:5` is `"go/parser"` and `:138-139` is `parser.ParseFile(fset, "counter.go", nil,
parser.ImportsOnly)`; `contract_test.go:4-5` is `"go/ast"`, `"go/parser"` and `:76-81` is the `ast.Inspect`
walk over a package's files; `anchor_test.go:33-36` carries "Widening this set is an ADR-level decision, not a
code tweak" verbatim and `:37-43` is the frozen allowlist; `:128-143` is the mutation check. **Ten of ten exact.**
Forms 1, 3, 4 are import/literal/`reflect` walks — the `models_test.go` shape. Form 2 is the same literal-walk
comparing a schema *string* to a list rather than a table reference to a list, which is one step out from form 1,
exactly as `:350` says. **The guard is writable, and `backend-lead`'s point that two of three sources need an AST
walk is right and does not weaken it.**

---

#### 3. The D9 invariance — complete for the metric span, and one route outside it

**I re-derived the closure from D9's own label sets and D5's table, not from the argument.** Tenant-readable:
`d` = `attempt_total{outcome=DELIVERED}`, `f` = `attempt_total{outcome=FAILED}`, `t` =
`failure_total{reason=transient}`, `c1` = `suppressed_total{reason=consent-withdrawn}`, `c2` =
`suppressed_total{reason=kill-switch-off}`, plus a per-channel backlog gauge. Operator-only: `c3` =
`recipient-absent`, `c4` = `recipient-unresolvable`, and `D = c1+c2+c3+c4`.

- **`c3` reachable?** No series contains it. **`c4`?** No. **`c3+c4`?** No. **`D`?** No —
  `attempt_total` has no suppression outcome to over-total it, `failure_total` has no `suppressed` reason, and
  `suppressed_total` is split rather than aggregated. **My round-3 reconstruction
  `attempt_total{outcome=OTHER-SUPPRESSED} − c1 − c2` is dead, and it is dead structurally rather than by
  renaming**, because the series it subtracted *from* no longer exists. **That is the property I asked for and
  the fold delivered it.**
- **Is the enumeration complete?** The 2⁵ × 2⁵ sign sweep over the five suppression-relevant values covers every
  `±1` linear combination, and I checked the two classes it cannot: **arbitrary integer coefficients** cannot help
  because `c3`/`c4` appear in *no* tenant vector at all, so no coefficient isolates them; and **per-`channel` and
  per-`template_id` decomposition** adds dimensions but no new suppression-bearing label, since `outcome ∈
  {DELIVERED, FAILED}` and `reason = transient` are the only tenant-visible values on those axes. **The gauge
  carries no `reason` and contributes nothing to any combination** — the exclusion the fold says it made and
  did not (observation 1). **For the metric span the enumeration is complete.**
- **One route it does not cover, stated because I can construct it and it is not the shape's fault.** A tenant can
  count notices **out of band**: D4 defines the due set as *CONFIRMED bookings with a due tier*, which lives in
  the tenant's own schema and is therefore the tenant's own permitted data. `(# due bookings the tenant can
  enumerate itself) − d − f − c1 − c2` = `c3 + c4`. The same quantity is reachable from the gauge, which
  `:707` declares tenant-visible and "explicitly FINE": a tenant polling `notification_pending_gauge{channel}`
  closely enough counts *handled* notices, and handled = delivered + failed + suppressed.
  **No label-set change closes either route**, because the first reads the tenant's own bookings and the second
  reads a level over time rather than a scalar. This is precisely my round-3 **option (a)** — record it as an
  **accepted, bounded residual** — which the fold declined in favour of option (b) on the reasonable ground that
  (b) is testable. **I am not re-opening the shape**: it is correct, it is tested, and the residual is a per-tenant
  aggregate with no per-subject resolution, which I characterised as weak in round 3 and which is **predictable
  under Phase A** because the steady-state class is `recipient-unresolvable` by rule. **Recorded as an accepted
  residual, in the honest sentence, because a document that knows the price is better than one that believes the
  price was never charged.** This is a strengthening, not a blocker, and I am not requesting it as a change.

**A correction to the fold's own history, since the disposition is mine.** `:727-731` prints the round-2
arithmetic and `:741` is the new argument; **the `OTHER-SUPPRESSED` label set still exists at `:706`?** No — I
checked: `:706` reads `{DELIVERED, FAILED}` with the suppression outcome dropped, exactly as ruled. **The fold
is internally consistent on the shape**, which is not something I expected to be able to say after round 3.

---

#### 4. B2′'s required property — required, not asserted; the formula is sound on the cases I tested, and it contradicts itself once

**The property is genuinely required, and that is the fix.** It is a **MUST on the vocabulary** (not a claim about
it), it carries a refusal / count / alert path, it is mirrored in R9's owner table as a constraint on `product`'s
values rather than a ruling about them, and D4's disjointness proof and the "late, never absent" headline are
both explicitly made conditional on it. **A requirement with a named non-schedulable path cannot be satisfied by
believing it**, which was my round-3 standard.

**The premise is verified from source, not accepted.** `ADR-007:727` carries
`{"24h": true, "1h": true, "15min": true, "morning_of": true}`; `:729-735` is `DefaultReminderTiers` with
`morning_of` in four of five industries; `:709` is the rationale "same-day **morning** reminder"; and §3.5 spells
offsets only (`:297` "24h before + 1h before", `:410` `reminder_type = "24h" | "1h"`). **`rg -i morning` over
ADR-007 returns the tier names and that rationale and nothing else — the firing instant is defined nowhere**, so
B2′ is a real defect and not a misreading. `bookingconfig/allowlist.go:38` confirms `reminder_tiers` is a
writable allowlisted key with no reader, so a tenant admin can write one today that is silently ignored.

**The day-anchor formula `min(<wall-clock fire time on the booking's local date>, slot_start − 1s)` — three cases:**

1. **A booking whose local date differs from the fire date.** *Cannot arise, and this is the right way round.* The
   anchor is the instant **on the booking's own local date**, so the fire instant and `slot_start` are on the same
   local calendar day by construction. There is no cross-date case to handle, which is why anchoring on the
   booking's date rather than on "today" is the sound choice and I endorse it.
2. **DST fall-back (a local wall-clock time that occurs twice).** The instant is not uniquely defined. `min`
   resolves it **safely in the permissive direction**: whichever occurrence is taken, the value is clamped at
   `slot_start − 1s`, so an ambiguous instant cannot produce a fire at or after `slot_start`. **Sound.**
3. **DST spring-forward (a local wall-clock time that does not exist).** The instant is undefined and `min` over
   an undefined operand is undefined. The requirement's own escape covers it — a tier "whose window cannot close
   before `slot_start` at all" is **refused, counted and alerted** — and a nonexistent instant is not schedulable.
   **The refusal path absorbs it**, which is why I record this as an observation (7) and not a defect: the branch
   exists, and it fails **closed** and **loudly**, which is the direction that matters.

**One contradiction, inside the requirement, which I confirm independently: `backend-lead`'s B6′.** `:423` says a
tier whose window would open at or after `slot_start` is "**not schedulable** … **it is not clamped**"; `:429`
says such an anchor "is **clamped** to `slot_start − 1s`, which is its last schedulable moment", and then, in the
next sentence, "A tier whose window cannot close before `slot_start` at all is **refused, not clamped**". **The
same predicate gets both dispositions in one subsection, six lines apart, and `:429` refutes its own clamp** —
a window clamped to open at `slot_start − 1s` closes at `slot_start − 1s + lead`, which is **at or after
`slot_start` for any `lead ≥ 1s`**, so its own next sentence fires on its own clamp. **The two outcomes are not
cosmetically different**: under refusal the reminder is **absent**, the exact failure class `:427` exists to
eliminate and which `:435` makes conditional on this very requirement; under the clamp the tenant receives a
"morning_of" reminder **one second before the appointment**. **I record this as `backend-lead`'s item, which it
already carries as blocking in its round-5 block — I am confirming it, not duplicating it, and it does not change
my verdict.** Their judgement that the clamp is the better engineering answer is, in my view, right, and the
resolution belongs to the architect as the author.

---

#### 5. `decrypt-failed` operator-only, and the total partition — verified by hand

D5's ten canonical slugs, read off `:489-498`: `cross-tenant`, `template-unknown`, `ciphertext-null`,
`backpressure-exhausted` (four `TERMINAL`); `decrypt-failed`, `transient` (two `RETRYABLE → FAILED_TERMINAL`);
`recipient-absent`, `recipient-unresolvable`, `consent-withdrawn`, `kill-switch-off` (four `SUPPRESSED`).

D9's split, read off `:717-718`: tenant-visible `transient`, `consent-withdrawn`, `kill-switch-off` (**3**);
operator-only the other **7**.

**Union = all ten. Intersection = ∅. No gap, no overlap.** `decrypt-failed` is on the operator side, on my
reasoning, which the fold adopts without softening — a per-subject count of a ciphertext that exists and did not
unseal answers "did it decrypt?", which the underlying rule forbids outright, and it is a *different*
identity-row property from `transient`. **S-c is discharged, and the totality is required by a failing build
rather than asserted, which is what fixes the class.**

---

#### 6. The corrected locators, re-derived from source — twenty read, twenty carry the claim

| Cited as | Source says | Result |
| --- | --- | --- |
| `ADR-025:75` — S-d's correction, now load-bearing for guard (d) form 1 | §6's body: "routing table", "blind-index **exact-match** (equality only, no plaintext)", "never accrete profile/verifier/`sub`", the operator residual | **exact** |
| `tenant.go:89-108` — S-d's correction | `type Booking struct {` … `}`, declaring no index | **exact** |
| `journey/service.go:129-130` — S-d's correction | the quoted comment, *decrypt* on `:129`; **`:128` is blank** | **exact** |
| `journey/service.go:129-130` quoted verbatim at `:265-268` | byte-identical to source | **exact** |
| `000025:119` | `email TEXT NOT NULL` (form 3's plaintext-availability claim) | **exact** |
| `000025:120` | `email_lookup TEXT UNIQUE` — **the self-audit's claim that this table *does* carry `email_lookup`** | **exact** |
| `000025:41-44` | "duplicating the tag per tenant would persist a cross-tenant correlator; no stored anchor↔tenant join exists by design" | **exact** |
| `000025:15-16` | "no RLS policies (**the schema IS the boundary**)" | **exact** |
| `000009:63` | `ADD COLUMN IF NOT EXISTS sub_lookup TEXT` on `public.bootstrap_sessions` | **exact** |
| `authz/pii.go:62-66` | `type BlindIndexer interface` + `BlindIndexEmailLookup` | **exact** (see observation 5) |
| `authz/pii.go:63-64` | "returns HMAC-SHA256(email) for the public.users / public.invitations email_lookup columns" | **exact** — form 4's justification |
| `models/membership.go:93` | `bun:"table:public.users"` | **exact** |
| `models/membership.go:96` | `EmailLookup *string \`bun:"email_lookup,nullzero"\`` | **exact** |
| `models/tenant_identity.go:114` | `bun:"table:users"` on tenant-side `TenantUser` — the Phase-B destination | **exact** |
| `models/tenant.go:244-249` | `SchemaName` → `ValidateTenantID` first, then `"tenant_" + tenantID` | **exact** |
| `booking/bun_store.go:305` | `"SET LOCAL search_path TO "+quoted` | **exact** (see §2 case 1) |
| `bookingconfig/allowlist.go:38` | `"industry": {}, "reminder_tiers": {}` | **exact** |
| `availability/counter_test.go:5,138-139` | `"go/parser"`; `parser.ParseFile(…, parser.ImportsOnly)` | **exact** |
| `cache/contract_test.go:4-5,76-81` | `"go/ast"`, `"go/parser"`; the `ast.Inspect` walk | **exact** |
| `models/anchor_test.go:33-36,37-43,128-143` | the "ADR-level decision" rule, the frozen allowlist, the mutation check | **exact** |

---

#### 7. Non-blocking observations — eight, recorded because a clean verdict with no defects would misrepresent the fold

**None of these is blocking, and I say why in each case rather than asserting it.**

1. **`:741` — the fold records three corrections to this paragraph that are not in it.** `:1360` says the text
   "now names the five suppression-relevant values … and says why the gauge is excluded"; `:741` lists **six**
   values (`d`, `f`, `transient`, `c1`, `c2`, `pending_gauge`) and says "hold **all five** fixed", with no
   sentence about the gauge. **Not blocking** because the gauge carries no `reason` and contributes to no
   combination (§3), so the invariance holds on either reading. **This is the counting defect the architect
   itself disclosed as its own finding 5, and the disposition record says it landed when it did not.**
2. **`:741` — the paragraph still ends "and `D` is the `S`",** asserting the `S − S = 0` form, while `:1361`
   says the opposite is now the text ("the subtraction is not zero, it is **undefined** … 'the subtraction is
   zero' is the weaker claim and the one this would regress to") and says "The text now says so". **Not blocking**
   because the operative control is the **span test at `:747`**, which asserts the strong form and fails the
   build; `:741` is its prose summary. But a future editor simplifying this subsection reads the weaker claim.
3. **`:741` — "`FAILED`, over `transient` + **both** terminal classes + `decrypt-failed`".** D5's table has
   **four** `TERMINAL` rows, so `FAILED` is **six** slugs; `:1362` calls this a factual error and says it is
   "Corrected, with the arithmetic now stated". **Not blocking** because `f`'s composition does not change which
   slugs are operator-only — the split table (`:717-718`) and D5's table both say that correctly, and I verified
   both — and `f` is tenant-visible as a scalar either way. It **is** the exact wording `:1362` identifies.
4. **`:1381` — the probe description says "**7 tenant + 7 operator = 10 distinct**", and 7 + 7 = 14.** The split
   it describes is **3 tenant + 7 operator = 10** (§5). **Not blocking** on the check, which I re-derived by hand
   and which is total. It is the fourth instance of the descriptive layer asserting something the text does not
   carry.
5. **Form 4's "i.e. `BlindIndexEmailLookup` / `BlindIndexOpaqueSub`" with the citation `authz/pii.go:62-66`.**
   That interface declares **only** `BlindIndexEmailLookup`; `BlindIndexOpaqueSub` is a method on
   `*openbao.BlindIndexService` (`openbao/blind_index.go:171`), so a guard written literally against the interface
   would not see it. **Not blocking** because reaching `opaque_records` still trips form 3 (`sub_lookup`) and form 5
   (`opaque_records`), so the chain is closed by two other forms. Worth one clause for precision.
6. **`bun_store.go:144,151,179` at `:1357` is a bare basename with no directory, and two tracked files have it.**
   Under `apps/core/internal/booking/` the three lines are `FROM bookings`, `FROM bookings`,
   `SELECT id FROM bookings`; under `apps/core/internal/availability/` they are unrelated. And **no line is
   `UPDATE bookings`**, which the sentence claims. **Not blocking** because the conclusion — every tenant-scoped
   query in this repo is unqualified — is **true**, and I re-derived it independently (§2 case 3). This is the
   S-d class on a bare-basename citation, which a range sweep cannot catch because the path does not resolve.
7. **`:429`'s `[slot_start − Δ, slot_start − Δ + lead)` for an offset tier "holds by arithmetic" only if
   `lead < Δ`**, and `lead` is not a value in the tier vocabulary. **Not blocking** because the requirement is a
   MUST and the refusal path catches a window that cannot close; the sentence over-claims rather than the property
   being wrong. Same class as N3, where the fold correctly replaced a characterisation with a stated number.
8. **The consistency probe is not a tracked artefact.** `scripts/` holds only `check-ports.sh`, `gate-atomic-commit.mjs`,
   `gate-doc-integrity.mjs`, `gate-pristine.sh`, `dev-native.sh`, `a.mjs` — **no probe**, and `git ls-files`
   returns nothing matching. So "87/87 PASS" and the 89-point figure **cannot be re-run or inspected by a
   reviewer**, which matters more than usual here because the architect's own disclosure is that two earlier
   probe checks "asserted the properties they were checking". I therefore spot-checked the probe's
   *conclusions* instead: the form-3/form-5 exclusions hold (§2), the partition is total (§5), the span
   conclusion holds (§3) — and the probe's own description at `:1381` is wrong (observation 4). **A pass count
   from an untracked script is a claim about the world in the same shape as the defect the fold names at
   `:1357`**: "a negative result from a tool is a claim about the world only if the tool could have found the
   thing".

**Plus one item already blocking elsewhere, recorded so the two verdicts agree:** `backend-lead`'s **B6′**, the
`:423`/`:429` clamp-versus-refuse contradiction, which I confirm from source and analysis in §4. **It is theirs
and it does not change my verdict.**

---

#### 8. The security surface, re-read for D1–D11 — what four rounds have not caught

- **Unlinkability — passes, and it is independent of the key question.** A per-tenant notice row keyed
  `(TenantScope, subject-ref)` introduces no correlator, because `sub` is tenant-local and never recycled. I
  re-verified the two load-bearing records: `000025:41-44` ("**no stored anchor↔tenant join exists by design**")
  and `models/tenant_identity.go:43-51`. Key separation and join-absence are independent properties and this
  design only ever needed the second, so deleting the false confidentiality claim removed an assertion the code
  could not support rather than a capability it had. **Phase B still delivers a real, tenant-scoped resolution.**
- **Phase A ship-dark plus guard (d) — the posture is right and the guard now makes it mechanical.** An address's
  blind index cannot be computed from a `sub` (every relevant function takes the plaintext address), so under
  Phase A the bypass is unreachable **for a reason that is not a control**, and shipping dark converts a missing
  capability into no new capability. `:321` now states this correctly and makes guard (d) a **Phase-B
  precondition**, which is the sentence that stops the Phase-B slice assuming it is already handled. **This is
  the item I have raised every round since round 2 and it is finally closed in the required form.**
- **Phase B is L3-only — ratified, not reopened.** `openbao/email_encrypt.go`'s single `pii-email` key with no
  tenant segment and no AAD means the deleted claim was false, and the L2 reading is *unavailable* (a new L2
  purpose, a DEK-based helper, and a new enrollment write path are each absent, not merely unwired).
- **The fact map and its retention — pass.** Closed enumerated field set per `template_id`, field-level refusal
  of anything derived from a person other than the recipient, machine-valued, no rendered prose on the bus, and a
  **stated** 30-day bound with a named owner (`backend-lead`), with the failure directions named: a **late** purge
  is safe, an **absent** one is dangerous because D7's inequality is stated against it. The bound is a requirement
  with an owner, which is the difference between a bound and an aspiration.
- **Consent (D10) — passes, with the disclosure intact.** Templates declare a purpose or are refused;
  promotional sends require a per-`(tenant, subject)` record in the tenant schema; transactional sends carry no
  consent gate **on classification, not on a claim that consent is irrelevant**, and the cost is recorded.
  `docs/architecture/mfa.md`, `signup-fields.md` and `compliance-readiness.md` are confirmed untracked and no
  load-bearing ruling rests on any of them.
- **The sweep — bounded on all five axes I asked for.** `public.tenants` for enumeration, non-PII, with
  `schema_name` **validated against `SchemaName(tid)` and the row refused** rather than trusted; a worker
  credential scoped to notice tables with no platform role; exactly one `WithSearchPath` per tenant, never a
  value carried across tenants and never a parameter; and batching two tenants into one transaction forbidden and
  structurally forbidden by `SET LOCAL`. **The residual I raised in round 2 is closed, and it is closed as a
  required rule rather than a note.**
- **Tenant-scope mechanism — named, with its consequence recorded.** `SET LOCAL search_path` as the first
  statement plus `set_config('app.current_tenant', …)`, which is why intent write, resolution read and attempt
  write **cannot** share one transaction — the same thing D1's at-least-once model requires, recorded as a fact of
  the mechanism instead of left to be rediscovered. Notices carry no `tenant_id` column and no RLS policy, and the
  one-winner mechanism is enforced on the **write**.
- **No bearer capability on a notice — passes.** The invitation carve-out is preserved and is not extended.

---

#### AC8 — satisfied

**AC8 is satisfied on the ticket's own pass bar** (`TKT-229` AC8: "the ADR contains `security:` with a date and
an `ACCEPT` verdict, and the `security` reviewer is **not** the author"): this block is dated
`2026-10-06`, records a plain `ACCEPT`, and the author line (`:6`) is `architect`.

**AC9 is not, and the ADR stays `draft`.** `backend-lead` returned `CHANGES-REQUESTED` this round with two
blocking items (B5′, B6′). Per `docs/adr/README.md:12`, `reviewed` is earned **only when every summoned reviewer
has returned `ACCEPT`**, and per `:13` `accepted` is the user's act alone — **no reviewer may set it, and this
review does not flip the status line.** The architecture is converged on my side; the remaining work is
`backend-lead`'s two items and the architect's fold of them.

**One note on the tree, because it is how this commit was made and a reviewer should be able to check it.** Another
lane had **395 uncommitted lines appended to this ADR and a decision-log row appended to `TKT-229`**
(`backend-lead`'s round-5 verdict) while I was reviewing, and it committed as `0a1af11d` **part way through this
review** — after I had read the text and before I staged. I appended **after** that block, so the file order is
`… backend-lead round 5`, then this block, and this block is last in `## Review verdicts`. The staged set is
**384 insertions and 0 deletions across exactly two files**, and I verified the committed prefix directly:
**all 3,734 lines preceding my block are byte-identical to `HEAD`** (`diff` of the worktree's first 3,734 lines
against `git show HEAD:docs/adr/ADR-030-notification-subsystem.md`, empty). No other lane's hunk was staged,
modified, reordered or absorbed, and `git status --short` was inspected before staging. `docs/sessions/` is a
distinct scope root and my session section there is **left unstaged**.

### backend-lead — round 6 — 2026-10-06 — CHANGES-REQUESTED

- **Reviewer:** `backend-lead` (buildability against the live surface), sixth round. Not the author
  (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06`. All eight earlier reviewer blocks and both `## Response to review` sections are
  **byte-untouched**; this block is appended only. Verified before and after the append.
- **Verdict:** **`backend-lead: CHANGES-REQUESTED`** — **one** blocking item (**B7**) and three
  non-blocking observations (N9–N11). **AC9 stays unchecked** and AC10 with it. The status line stays
  `draft`; `reviewed` is not earned and `accepted` remains the user's act alone
  (`docs/adr/README.md:12-13`).

I opened this round willing to return `ACCEPT` and saying so, and I want the record to show that I got
further than I expected to before stopping: **both of round 5's blocking items are discharged on the
merits, my refusal recommendation was declined on an argument that I verified is arithmetically sound,
and the two surfaces `security`'s `ACCEPT` rides on are byte-identical — I recomputed both hashes myself.**
The one item I am raising is not in either of the passages I was told to check hardest; it is **three
lines downstream of one of them**, in the sentence the N6 carrier fix added, and I found it by
implementing `:436-438` and `:441` and `:445` together and watching them contradict each other.

#### Round-5 checklist — DISCHARGED, all six items

| Round-5 item | Verdict | What I verified this round, from source |
| --- | --- | --- |
| **B5′** (the `CounterKey` literal denied 100 % of dispatch) | **DISCHARGED** — the fix is correct and complete, and the pinned value is the right one | `:901` now names all three fields: `CounterKey{Tenant: kid, Subject: "notice-dispatch", Target: ""}` on `Window{Name: "", TTL: time.Minute}`. I re-derived the whole shape against source rather than against the disposition row: `cache/counter.go:56` and `availability/counter.go:186` both reject an empty `Subject` **before any wire is touched**; `availability/counter.go:49-51` is the port contract ("ANY error means 'counter unavailable' and the consumer MUST deny"); `availability/counter_test.go:111` pins `"empty subject"` as an error. So the previous literal's failure direction was exactly as I said, and the port is not widened — `:880`'s prohibition survives and rule 1 now explains why that prohibition is what makes the pinned `Subject` load-bearing rather than cosmetic. **The bucket claim holds by construction, not by assertion:** `cache/counter.go:59` is `RateLimitKeyForTarget(slug, IdentityHash(key.Tenant, key.Subject), key.Target, window.Name)`, so with `Target: ""` and `Window.Name: ""` on both charges the **only** discriminating segment between a notice charge and an availability charge is `IdentityHash(kid, subject)` — and `subject` differs, so the keys differ. `availability/counter.go:105` is `windowNameRegex = ^([a-z0-9-]{1,32})?$` and `:115-121` `ValidateWindowName` accepts the empty string; `:125-127` `ValidateCounterTarget` accepts `""` as the caller tier. **"notice-dispatch" is 15 characters of `[a-z0-9-]`** — segment-safe under that charset, as claimed, and it survives a future tightening of `Subject` validation. **The `Target`-smuggling prohibition is respected structurally:** `Target: ""` is kept on its own field, where ADR-028's own comment gives it the meaning it has. **The one objection a builder could raise against `"notice-dispatch"` is that ADR-028:63 documents `Subject` as "authenticated subject (sub)" — a constant is not a `sub`.** I considered this and it does not block: ADR-028's rule at `:99` constrains `Subject` only by being non-empty and by carrying no key material (it is hashed by the adapter, `cache/counter.go:59`), and the port already selects buckets by sentinel on two of its three fields — `Target: ""` means the caller tier and `Window.Name: ""` means the sustained window. Rule 2 states the adaptation and its reason (the dispatch path has no human caller; the caller is the tenant), so a builder implements what the ADR says rather than reconciling two fields. What the constant must **not** become is a place to smuggle a target, and the shape respects that. **The residual is real and correctly bounded:** `authz/context.go:18-19` calls `UserID` "the stable opaque subject from the validated claims", with no shape constraint, so an IdP *could* issue that literal; the consequence is one subject's availability traffic sharing one bucket inside one tenant, and it cannot cross tenants because `Tenant` is the tenant id on both charges. I agree that is the right size of disclosure |
| **B6′** (two contradictory dispositions) | **DISCHARGED** — one disposition, stated once, with the arithmetic deciding it | `:423` is now a single MUST plus a single disposition ("**Refusal is the only disposition this ADR states**" — correctly scoped to *this ADR* rather than to correctness, which is the precise hedge). `:429-439` states `opening`/`closing`/`schedulable` as one test with both branches. `:441` is the only disposition paragraph; `:443` explains the clamp's refutation; `:453` states the guarantee at its true width and names the weakening as one. The R9 mirror at `:858` carries the same MUST, the same `min()`/`closing` formula, the same single refusal, and the same `lead ≥ 1s` refutation — **I compared the two side by side and they agree.** Nothing anywhere states a clamp that fires. **B7 is separate and does not reopen this** |
| **N5** (three `:741` corrections) | **DISCHARGED** | `:761` now names **five** suppression-relevant values (`d`, `f`, `transient`, `c1`, `c2`) and **explicitly excludes and explains** `pending_gauge` ("it carries no `reason` label and contributes to no combination, so it is neither held nor varied — counting it as a sixth held value is the wrong count, and so is dropping it from the enumeration without saying why"). `f` is "the four `TERMINAL` slugs + `transient` + `decrypt-failed` — **six slugs**", stated as the complement of the four `SUPPRESSED` slugs, so it is checkable against D5's table rather than trusted. And the paragraph now says "**there is no `S` in this shape** … the subtraction is not `S − S = 0`, it is **undefined**". All three landed. Round 3's rows were deliberately left unrewritten and a new row carries the correction, which is the right call — the false "corrected" claims are now evidence rather than decoration |
| **N6** (the refusal had no carrier) | **DISCHARGED, and the carrier is placed correctly** | `notification_tier_unschedulable_total` exists in both D9 tables (`:712` inventory, `:729` visibility), `:703` says "**Six named signals**", `:441` names it in the disposition, `:447` rules why the tier id is not a label. `kid` + scope only, no `reason`, operator-only — so it is outside D5's closed ten and outside the split's domain **by construction**, exactly as required. **The label set is the one thing about it that is unambiguously right, and that is why B7 does not touch the security surface** (see below) |
| **N7** (the D9 partition, my confirmation) | **DISCHARGED as recorded** | The 3 + 7 = 10 derivation still holds from D5's table, and `security`'s independent derivation agrees. Nothing to re-verify beyond what I did last round; recorded as a confirmation, which is what a confirmation is for |
| **N8** (`7 + 7 = 14`) | **DISCHARGED** | `:1401` now reads "the partition is **3 tenant + 7 operator = 10 distinct**", with the note that the *check* was total and only the description was wrong. Correct, and correctly attributed to N5's class |

**Nothing from rounds 1–5 regressed.** Six rounds of findings and the surface they landed on is stable.

#### B7 — BLOCKING: `:445`'s increment frequency for the new counter is unsatisfiable together with the test at `:436-438` and the counting obligation at `:441`, for the one tier class this section exists for

The N6 fix named the carrier. Three lines later, the sentence that tells the builder **how often to
increment it** makes a claim that is true for offset tiers and false for day-anchored tiers, and the ADR
gives the builder no way to resolve the difference:

- `:436-438` — the test: `opening = min(<the tier's wall-clock instant on the booking's local date>, slot_start − 1s)`; `closing = opening + lead`; `schedulable ⟺ closing < slot_start`.
- `:441` — the obligation: the refusal "is **counted and alerted** on `notification_tier_unschedulable_total`".
- `:445` — the frequency: "**The check runs on the tier value, not per booking**, so the counter reports a configuration defect rather than a volume. The reconciler validates the tenant's `org_booking_policies.reminder_tiers` when it loads the value, so an unschedulable tier increments the counter **once per load per tier** and **never once per booking** — otherwise a single bad value would produce a counter proportional to the tenant's booking volume."
- `:712` and `:1428` restate the same premise: the counter's trigger is "**a tier value** the reconciler refuses to schedule — a reminder-tier window that cannot close before `slot_start`", and it "is evaluated when the reconciler loads the value, **not per booking**".

**For a day-anchored tier, `schedulable` is a function of the booking, not of the value.** `slot_start`
is a property of the booking and the deciding input in `:436-438`. One tier value, two opposite
verdicts, both reachable:

| Tier value (`morning_of`, `lead` = 1 h) | Booking | `opening` | `closing` | `schedulable` |
| --- | --- | --- | --- | --- |
| fires 08:00 local | A: `slot_start` = **12:00** local | 08:00 (instant < 11:59) | 09:00 < 12:00 | **YES** |
| *the same value* | B: `slot_start` = **07:30** local | 07:29:59 (the `min()` fires) | 08:29:59 ≥ 07:30 | **NO** |

Booking B is the ADR's own 07:30 case (`:427`), reachable because `min_booking_notice_minutes` defaults to
60 (`ADR-007:747`). **So there is no tenant-level verdict for a day-anchored tier at all** — and
therefore no load-time instant at which `:445`'s "once per load per tier" could be evaluated. The value
is not malformed: `08:00` is a perfectly well-formed instant. What is unschedulable is the **booking**,
late relative to the tier.

`:445` is **correct for an offset tier** — the predicate there is `lead < Δ` (`:431`), a pure function of
the value, so a load-time verdict exists. It is **unsatisfiable for a day-anchored tier**, which is the
only tier class B2′ and B6′ exist to handle.

**Why this blocks rather than improves.** I wrote the reconciler's inner loop from the three sentences
and they do not compose:

- Honour `:441` + `:436-438`, and the increment lands in the per-booking loop — **a counter proportional to booking volume**, which `:445` itself names as "the alert-storm shape D5's terminal classes exist to prevent". One bad `morning_of` value against a tenant with 10<sup>5</sup> bookings is 10<sup>5</sup> increments, all collapsing into a single `kid`-labelled series because D9 correctly forbids a tier or reason label.
- Honour `:445`, and you need a tenant-level verdict that **does not exist**, so you must invent a dedup rule — an increment key and a lifetime (per tick? per `(kid, tier, booking-local-date)`? per `reminder_tiers` revision?) — that the ADR does not state anywhere. I grepped `per load`, `per booking`, `once per load`, `configuration defect`, `configuration refusal` across the architect's text: `:445` is the only statement of the rule and nothing qualifies or reconciles it.

Either way a builder **invents something this ADR does not say**, which is the test I have applied for
five rounds and the same test that made B5′ blocking. It is a build obstruction inside a Phase-A
deliverable, with a named bad outcome in each direction — an alert storm, or a refusal that `:441` says
is counted and is not. And it is the same defect class as B6′ itself: **one predicate, two sentences, no
precedence** — which is this ADR's own maxim at `:713`, "a control whose enforcement depends on which of
two sentences in the same cell the implementer reads is not a control."

**The fix is narrow and I am not dictating it.** Pick one and say it: (a) state an increment key and its
lifetime so the counter is bounded per `(kid, tier)` rather than per booking; (b) drop "**never once per
booking**" and accept a per-booking increment with a stated bound and a stated alert posture; or (c) split
the two cases explicitly — a per-load verdict for offset tiers (`lead < Δ`), a per-booking verdict for
day-anchored ones — and let the counter be incremented at most once per `(kid, tier)` per tick with the
per-booking verdicts served by the reconciler's log, which `:447` already says is where *which* tier is
answered. Any of the three closes it. What cannot stand is `:441` and `:445` together.

**Where it lives is worth recording.** `:441`–`:447` is the text the round-5 fold added, and this is the
second time three successive rounds have found the error in the sentence *written to record the previous
round's fix* — N5 and the architect's own `:1133` both, and now the N6 carrier's frequency. The descriptive
layer is not the fragile part any more; the **specification sentences that describe an observer's
behaviour** are. They are written after the decision rather than with it, and they assert a property of
the thing they observe without re-deriving what the thing's inputs actually are. That is a pattern worth
naming once, and I am naming it rather than filing it as a process note against the author: it is the same
metamorphic failure this document keeps identifying in *passes* — "a probe that greps for the shape of a fix
cannot tell a working fix from a stated one" — now occurring in prose a human wrote.

#### N9 — two rows in `TKT-229`'s own Verification table are still malformed (non-blocking; it is in my ticket, and the architect's self-audit did not catch it)

The architect fixed the malformed **Audit** row (`47f33213^:287` had three cells against a four-cell
header and no closing pipe; it is now four cells and closed — I diffed both blobs). The adjacent defect
class is **not** fixed. `docs/tickets/TKT-229-notification-subsystem-adr.md:324` and `:325` each render
**four** cells against a three-cell header, because the command contains an unescaped pipe inside an inline
code span:

```
| `ls docs/adr/ | grep -c '^ADR-0'` | 29 | `001`–`029` taken; ADR-030 is the next free number |
| `ls docs/tickets/ | grep -c 'TKT-229'` | 0 | number free at cut |
```

Both need `\|` on the shell pipe. Not blocking: it is a display defect in an evidence table, it predates
this fold, and it changes no ruling. It is in my ticket, so I am recording it here for the slice that
owns the fix rather than editing another lane's line inside this commit.

#### N10 — the gate covers table shape inside `## Decision log` and nowhere else (non-blocking; `devops-qa`'s scope, recorded because the brief asked and because N9 is the proof)

The architect's self-audit called the Audit-row defect "one no gate check covers". I tested it, and the
gap is real and precisely characterisable. `scripts/gate-doc-integrity.mjs` implements D1/D2/D3 for
**decision-log tables only** (`// decision-log table structure (D1 continuity, D2 cell count, D3 row
order)`, and D2's own scope line reads "decision-log-row-cell-count"); L1–L7 cover lifecycle *fields*,
never table geometry. I ran the gate: it reports `[D2] docs/tickets/TKT-231-…:61` and `:62` as
**REGRESSION** — two malformed rows, escape-aware counting working correctly — and that is a
decision-log table. **So D2 is a working, blocking check on one section and there is no equivalent for
`## Audit`, `## Verification`, or any other table in the corpus.** N9's two surviving rows and the Audit
row that was just fixed are both outside D2's reach.

I judge this **worth a follow-up ticket for `devops-qa`, not a gate change from me**: D2's splitter is
already escape-aware and already blocks, so extending its scope to `## Audit` and `## Verification` is a
small change to a check that is known to work. It needs a baseline decision, because widening a blocking
check onto 262 tickets' worth of history would surface a large HISTORICAL-DISCLOSED set — exactly the
adoption problem the gate already solved once with `GATE_ADOPTED_FROM`, and the same trade-off. It is
**not** this ADR's blocker and not mine to land.

#### N11 — a stale locator in **my own** round-5 block, corrected here by addition (non-blocking)

My round-5 block cites "AC9's pass bar (`TKT-229:303`)". In the tree this block is committed against,
AC9 is at **`TKT-229:310`**; `:304` is **AC3**. (Both pointers drifted by one while this block was being
written — the decision-log row this review appends sits above them — which is itself the smallest possible
demonstration of why a bare line pointer into an append-only file is a fragile citation. The verdict is
unaffected: AC9's pass bar is the ADR carrying `backend-lead:` with a date and an `ACCEPT` from a
non-author, which this block does not carry.) The pointer is wrong and I am not editing an append-only
reviewer block to fix it. This is the fourth instance in this document of a descriptive-layer claim the
text does not carry, and the first I have found **in my own** prose rather than the architect's.
Recording it on the same terms I applied to N5.

#### B6′ — the question the brief told me to press hardest: was refusal right, or did the architect decline a correct fix?

**The arithmetic objection is sound and I withdraw my clamp recommendation.** Re-derived independently: a
clamped window is `[slot_start − 1s, slot_start − 1s + lead)`, so `schedulable ⟺ lead < 1s`, which fails
for every `lead ≥ 1s` — and `:443` states `lead` is measured in minutes or hours, so it is never below a
second. The clamp does not satisfy the MUST it was written to satisfy. My round-5 preference ranked the
delivery advantage above that, and on re-derivation it does not: **a clamp that fires would violate a
normative requirement in the same paragraph.** I would not have accepted it from a builder and should not
have proposed it in review.

**Shift-the-window was technically sound, and the architect was right to decline it — for a reason I
accept.** `opening = min(<instant>, slot_start − 1s − lead)` does satisfy the MUST (`closing ≤ slot_start − 1s
< slot_start`) and does deliver. So this *is* a delivery regression relative to a fix that exists, and I
am not going to pretend otherwise: under refusal, a 07:30-booking tenant receives **no** `morning_of`
reminder until `product` changes the value. Three reasons I accept it rather than press a seventh round:

1. **It was not declined to avoid scope.** The cost is **named in the ADR**, not hidden — `:453` states that the reminder is "**absent** — counted on `notification_tier_unschedulable_total`, alerted, and named in the reconciler's log, so **loudly** absent rather than silently", names the remedy ("a one-value change to `reminder_tiers`, owned by `product` (R9)"), and states that "no operator action on a notice is required, because no notice was ever produced". `:423` frames the ruling as "the only disposition **this ADR states**", not as the only correct one. That is a scope-scoped claim, not a correctness claim, and it is accurate.
2. **The decision belongs to the owner, and the owner has not ruled.** R9 hands the vocabulary **and the values** to `product` (`ADR-007` §8.4 is "a proposal, not a decision", `:425`). Choosing a firing instant, and therefore choosing what a malformed instant should do, is a value decision. Adopting shift-the-window would also have required amending `:435`'s guarantee and keeping an alert path for a still-malformed value — three changes to the headline, on a value nobody has chosen yet.
3. **The refusal is the more honest failure.** Under a shift-and-fire rule, a tenant whose config is wrong gets a stale "morning" reminder 61 minutes before a 07:30 appointment and **nothing alerts**, because the value is still wrong — `:443` names that as "the same **silent** defect class in a new costume, with a stronger appearance of working". Refusal converts a silent wrong notice into a counted, alerted, tenant-actionable one. That is the whole point of this section.

I record one residual honestly: **a tenant on a day-anchored tier gets no reminder for the value's whole unschedulable range**, and the ADR routes that to `product` rather than bounding it. If `product` rules an instant that is unschedulable for a large share of bookings, the fix is not in this ADR. That is a `product` acceptance-criteria item, and R9's owner table is where it belongs.

#### Implementability of D1–D11 after this fold — D4 unblocked as I predicted, then re-blocked one step downstream

| Ruling | Verdict | The load-bearing check |
| --- | --- | --- |
| **D1** | **Buildable** | Unchanged. One closed `TriggerRef` union, `{from}` on all four booking arms, count reconciliation stated |
| **D2** | **Buildable** | Unchanged. Per-channel rows carry decision + basis; both OPEN items named with owners; the SMS row's own non-stability stated |
| **D3** | **Buildable** | Unchanged. Guard (d) is byte-identical (hash verified above) and implementable as specified |
| **D4** | **B6′ is discharged — and D4 is now blocked on B7 instead** | I said last round that D4 was blocked on B6′ alone and that everything else was buildable. That was right about B6′ and it no longer holds for the ruling as a whole: the tier predicate is now single and testable, and the **counter's increment frequency is not implementable for the day-anchored case** (B7). Every other part of D4 — the two clocks, the three honest limits, the materialization precondition with R13 — is unchanged and buildable |
| **D5** | **Buildable** | Unchanged. Ten slugs with class, bound, recoverability; the bound is a number; the one-interface/two-contracts resolution keeps the port uniform |
| **D6** | **Buildable** | Unchanged. Four rules, a closed fact schema with registration-time refusal, a retention number **with an owner**, scope-term obligations rather than a query filter |
| **D7** | **Buildable** | Unchanged. Every stream parameter named; the two-sided `MaxAge` bound; the worker runtime named against a real precedent; the seam's placement ruled with the reversal justified |
| **D8** | **Buildable** | Unchanged. `TenantModels()` membership is mechanical; all five sweep items named including the `schema_name` runtime assertion and the one-`WithSearchPath`-per-tenant invariant |
| **D9** | **Buildable** | "Six named signals" is consistent across the ruling and both tables; the new counter is `kid` + scope only, no `reason`, operator-only, and outside the split's domain by construction — **so the split is still 3 + 7 over D5's ten and the span test's input set is unchanged.** `:761`'s three corrections make the prose say what the test already enforces |
| **D10** | **Buildable** | Unchanged. Two classes with tracked authority, the untracked source disclosed, every template declaring a purpose, the declined question named as `product`'s with its cost |
| **D11** | **Buildable** | Unchanged. Every deferral has an owner and a trigger; R11/R11b/R12/R13/R14/R15 are distinct; rate and queue bounds are both numbers with the arithmetic shown |

**The ordering question is unchanged and still answered: coherent.** The two constraints that bind are
both still stated in the ADR (R13 before the worker or reconciler starts; guard (d) as a Phase-B
precondition), Phase A still builds and tests under every attempt terminating `SUPPRESSED`, and B7 does not
create a cycle — it is a one-clause amendment inside a Phase-A deliverable, not a reordering.

#### `security`'s ACCEPT survives this fold — YES, and I say so explicitly because the brief requires it

**Yes. I did not find anything that reopens it, and I am not reopening a settled verdict.** My reasoning,
so it is checkable rather than a wave:

- **Both load-bearing surfaces are byte-identical, and I recomputed the digests myself** rather than accepting the reported ones. Guard (d) `:305-355` → `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` ✓. The D9 span test (pre-fold `47f33213^:747`, now `:767`) → `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` ✓ — and I confirmed the "before" side against the **pre-fold blob**, not against a file that has since moved, which is the check that matters.
- **I ruled on the two things the fold says it touched inside D9, and I agree neither re-opens the surface.** The inventory gained one **operator-only** row per table, carrying `kid` + scope labels and **no `reason` label** — so it contributes **no tenant-readable vector**, and `:729` says so and names the span test as unchanged. The `:761` prose edit replaced three self-disclosed errors with what the test already enforced; the **operative control is the test**, and the edit's direction is toward it. Both are genuinely non-surface, and I reached that from the label sets rather than from the disposition row.
- **B7 does not touch the security surface either, and I checked it against the label set rather than assuming.** My finding is about a counter's **increment frequency**. Frequency does not change a counter's label set, does not add a tenant-readable series, and cannot add or remove a dimension the differencing attack spans over. The new counter is `kid`-labelled and operator-only, so it is not an input the span test reads. `security`'s `ACCEPT` rests on the tenant-readable span and on the Phase-B guard, and neither is moved by how often an operator-only counter ticks.
- What I am raising is **operational observability and buildability** — an alert-storm shape and a builder's forced invention. That is my remit (`docs/adr/README.md:10`, the `backend` tag), not the security surface.

#### `TKT-144` / `TKT-151` / `TKT-155d` — fifth confirmation: **both SURVIVE**, unchanged

Unchanged from rounds 1–4; the fold re-cut none of them. `TKT-144`: survives in substance, **re-cut
required** — its five in-scope bullets are adopted unchanged and its fail-open rejection at `:48` is D5's
governing asymmetry; what dies is its build surface, because both the TKT-099 interface and the sender
implementation are invalidated, and it still lacks the `- **Priority:**` and `- **Agents (lifecycle):**`
fields `AGENTS.md` requires. `TKT-151`: survives in substance, **re-cut required and still unbuildable
from ADR-030 alone** — every AC is an implementation AC against a sender that does not exist; `rg
'"net/smtp"'` across all Go sources still returns no matches, so its "exactly one send path" AC is
trivially true today and stays trivially true because adopting a transport creates the first SMTP site.
`TKT-155d`: **no re-cut required** (I concur, fifth time). **Phase A discharges none of either ticket's
ACs** — it ships no mail to an enrolled subject, so it builds the machinery they wait on.

**Fifth re-verification, as required — `git diff --stat` AND `git status --porcelain` on all three:**

```
docs/tickets/TKT-144-booking-notification-channel.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-151-notification-transport-build.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-155d-notifications-e2e.md             git diff --stat → empty   git status --porcelain → empty
```

No Go source, no migration, no `docs/architecture/` file, no `ADR-007`/`ADR-002` body, and **no status
line** was modified by this review. This determination is mine as owner.

#### The gate, reported honestly because it is red and the reason is not my slice

`node scripts/gate-doc-integrity.mjs` exits **1** with **2 REGRESSION** findings — `[D2]
docs/tickets/TKT-231-scoped-migrate-subcommands.md:61` and `:62`, malformed rows in another lane's ticket,
which is **modified in the working tree** by a lane that owns it. That is the gate working: D2 caught two
malformed decision-log rows and blocked. **It is not my slice, I did not stage it, and I am not fixing
another lane's lines inside this commit.** Recorded so nobody reads my commit as the cause. **On my own two
files the gate reports nothing at all** — `TKT-229` appears in neither the REGRESSION nor the
HISTORICAL-DISCLOSED list, and ADR files are outside the gate's ticket/session scope by design.

#### AC9 — **not satisfied**

AC9's pass bar (`TKT-229:310` — **not** `:304`, see N11) is a recorded `backend-lead:` verdict carrying
`ACCEPT`, from a reviewer who is not the author. This verdict is `CHANGES-REQUESTED`, so **AC9 remains
unchecked**, and AC10 with it. **The path to a clean verdict is one item, and it is one clause:** state
how often `notification_tier_unschedulable_total` increments, or drop "never once per booking" and state
the bound you accept instead (B7). Everything else I have raised across five rounds is folded.

I am recording explicitly that I looked for a second blocking defect and did not find one. B5′ I re-derived
field by field against both landed adapters and the port contract; B6′ I re-derived arithmetically and
**withdrew my own recommendation**; the descriptive layer around both rewritten passages I read cell by
cell, including the R9 mirror, both D9 tables, the Evidence row and the probe description; and D1–D11 I
re-read adversarially. **The defect I did find is three lines from one of the two passages I was told to
press hardest, in a sentence written to record the previous round's fix** — which is where the brief told
me an error would now be, and it was.

#### Evidence run (read-only, 2026-10-06)

`cache/counter.go:56,59` · `availability/counter.go:49-51,105,115-121,125-127,186` ·
`availability/counter_test.go:111` · `ADR-028:63,66-70,77-80,99,636` · `authz/context.go:18-19` ·
`ADR-007:709,727,747` · `bookingconfig/allowlist.go:38` · `TKT-229:279` (this round's decision-log row, 4 cells) · `:281,283` (`## Audit` and its header) · `:288,292` (the `backend-lead` Audit row and the architect's round-4 row) · `:304` (AC3) · `:310` (AC9) · `:324,325` (N9's two malformed rows) ·
`ADR-030:{3,6,10-13,116-120}` (status, author, tags) · `ADR-030:{421-453,431,436-438,441,443,445,447,453,703,712,729,761,767,858,901,1133,1401,1425-1430,1440-1449}` ·
`docs/adr/README.md:10-13` · `scripts/gate-doc-integrity.mjs` (D1/D2/D3 scope) ·
`TKT-231-scoped-migrate-subcommands.md` (gate output only; **not modified**).

**Twenty-one files' worth of citation targets re-resolved, 40+ `path:line` pairs.** Findings: **1
blocking** (B7, `ADR-030:445` against `:436-438` and `:441`), **3 non-blocking** (N9, N10, N11),
**0 out-of-range citations** among the ones I re-resolved, and **0 citations whose claim the cited line
does not carry** — with the one exception being **a stale pointer in my own round-5 block** (N11),
disclosed rather than fixed, because reviewer blocks are append-only. The two reported hashes were
recomputed from the blobs rather than trusted, and both match.

### backend-lead — round 7 — 2026-10-06 — ACCEPT

- **Reviewer:** `backend-lead` (buildability against the live surface), seventh round. Not the author
  (`- **Author:** architect`, `:6`).
- **Stamp:** `2026-10-06`. All nine earlier reviewer blocks and all five `## Response to review` sections are
  **byte-untouched**; this block is appended only. Verified by per-block `sha256` before and after the append.
- **Verdict:** **`backend-lead: ACCEPT`** — plain and unconditional, on the whole document and not conditional
  on a further fold. **Zero blocking findings.** Four non-blocking observations (N12–N15) are recorded, because
  a clean verdict with an empty list would misrepresent what I read.
- **AC9 is satisfied.** AC10 becomes the architect's and the Supervisor's to complete; the status line is
  promoted `draft` → `reviewed` by the architect, and `accepted` remains the user's act alone
  (`docs/adr/README.md:12-13`). **I set no status line and no AC box.**

I am going to record the shape of this round honestly rather than as a formality. **Round 6 found one blocking
item in a sentence written to record round 5's fix.** This round I went looking for a seventh in the same class
— the specification sentences that describe an observer's behaviour rather than the rulings — and I read every
one of them cell by cell against the source, and I did not find it. That is not a prediction I would have made
after round 6, and it is the first round in which the descriptive layer came back clean. **Two folds in a row
moving a mirror, plus one fold that withdrew a claim by name rather than deleting it, is what convergence looks
like from the inside**, and the record should say so plainly instead of manufacturing a seventh round of work to
match the sixth.

#### Round-6 checklist — DISCHARGED, all four items

| Round-6 item | Verdict | What I verified this round, from source and from the fold's own diff |
| --- | --- | --- |
| **B7** (`:445`'s increment frequency unsatisfiable together with `:436-438` and `:441` for a day-anchored tier) | **DISCHARGED — and the fix is the one I preferred, for the reason I gave** | Option (c), the explicit split. `:445` now separates *where* the verdict is decided from *how often* it is counted, states the evaluation site, states the bound as a bound with its arithmetic, states what the counter counts, and **withdraws all three superseded clauses by name with their reasons** — "The check runs on the tier value, not per booking", "once per load per tier", "never once per booking". See [the ruling below](#the-three-part-b7-fix--sound-stated-once-and-the-withdrawal-propagated) for the three parts I pressed |
| **N9** (two malformed `## Verification` rows in this ticket) | **DISCHARGED** | Two correcting rows appended at `TKT-229:334` and `:335`, each carrying the figure at cut **and** now (29→30, 0→1) with `\|` on the shell pipe. The originals at `:324`/`:325` are byte-untouched, which is the right call: they are rows of committed evidence about a specific run, and re-rendering one destroys the only record that it was ever malformed. **The correction is itself well-formed** — I checked cell counts against the three-cell header on both new rows |
| **N10** (the gate checks table shape inside `## Decision log` and nowhere else) | **DISCHARGED as recorded** | FU-1 is named, greppable, and owned by `devops-qa`, with the baseline-decision precondition stated and the reason the author did not widen a blocking check across 262 tickets of history. **Not fixed here is correct, twice over**: it is not this ADR's blocker, and a gate-widening baseline is not a notice-design decision. The gate's scope is confirmed in source — `scripts/gate-doc-integrity.mjs` implements D1/D2/D3 for decision-log tables and L1–L7 for lifecycle fields, and nothing for `## Audit` or `## Verification` |
| **N11** (a stale locator in **my own** round-5 block) | **DISCHARGED as recorded** | Recorded, not edited — reviewer blocks are append-only, and the architect declined to touch my prose, which is correct. N11's own lesson is the useful residue: a bare `path:line` pointer into an append-only file drifts every time a dated row lands above it |

#### The three-part B7 fix — sound, stated once, and the withdrawal propagated

**I pressed all three parts and I rule each of them sound.**

**Part 1 — *where* the verdict lives: correct, and forced rather than chosen.** The split is not a preference
between two dispositions; it is what the deciding input permits. An **offset** tier's predicate reads `Δ` and
`lead` (`lead` is named as a **notice parameter, not a tier value**, at `:429`), both properties of the loaded
configuration, so a load-time verdict exists. A **day-anchored** tier's deciding input is the booking's
`slot_start` (`:436`), so no tenant-level verdict exists — the same `08:00`/`lead 1 h` value is schedulable
against a 12:00 booking and not against a 07:30 one, which I re-derived against the formula rather than against
the disposition row. `:445` states this in one paragraph with no second answer anywhere, which is the test B6′
and B7 were both raised against. **The author's reason for preferring (c) over (a) and (b) also holds:** both
alternatives leave the sentence asserting that the **check** runs on the tier value, which is false for the one
class the section exists for, so each would re-decorate an unsatisfiable premise rather than remove it.

**Part 2 — *where the per-booking verdict is reached*: this is the part that was genuinely missing, and the
one-second-window claim is CORRECT. I verified it against the formula and the due filter rather than against
the sentence asserting it.**

| Tier value (`morning_of`, `lead` = 1 h) | Booking | `opening = min(anchor, slot_start − 1s)` | `closing` | in scope? | due? | `schedulable` |
| --- | --- | --- | --- | --- | --- | --- |
| fires 08:00 local | **A**: `slot_start` = 12:00 | `min(08:00, 11:59:59)` = **08:00** | 09:00 | `12:00 >= now()` ✓ | from 08:00 | 09:00 < 12:00 → **YES** |
| *the same value* | **B**: `slot_start` = 07:30 | `min(08:00, 07:29:59)` = **07:29:59** | 08:29:59 | until 07:30 | **from 07:29:59** | 08:29:59 ≥ 07:30 → **NO** |

Booking B is reachable (`min_booking_notice_minutes` defaults to 60, `ADR-007:747`, cited at `:427`), and in the
`min()`-fires case the window is due from `slot_start − 1s` while the scope term `slot_start >= now()` (`:416`)
drops the booking at `slot_start`. **So the due-and-in-scope window is exactly one second wide, and any sweep
with a coarser cadence observes it with probability ≈ cadence/1 s — which for a minute tick is ~1.7 %.** The
requirement at `:423` and the "loudly absent" guarantee at `:453` are both about *detecting* that refusal, so a
detection path that a realistic sweep would miss would make both false. **The added
"evaluate the predicate for every CONFIRMED booking inside its own scope term, not only for those whose window
has already opened" is therefore necessary, not thoroughness.**

**On the question the brief told me to press — does it introduce an invocation path with its own cost or rate
problem? No, and here is the accounting:**

- **No new rows outside the stated scope term.** The evaluation happens *inside* the sweep's own scope term and
  adds no scope. The one thing it changes is the **candidate set within** the scope: due-filtered rows become
  all in-scope CONFIRMED bookings. That sits inside the bound D4 limit 1 already states at `:459` ("bounded by
  the tenant's own CONFIRMED bookings", cost `N schemas per tick`, owner `database-lead`) — so the widening is
  within a cost envelope the ADR has already declared, not a new envelope. See **N12** for the one sentence that
  characterises this loosely.
- **No new alert path.** A refusal still increments exactly one counter, still `kid`-labelled and operator-only,
  and "non-zero is an alert" is unchanged (`:445`, on the precedent at `:710`). The added evaluation changes how
  *early* the refusal is found, which is the point.
- **No unbounded metric.** See part 3.
- **No false refusal introduced.** The predicate evaluated for detection is the identical predicate the dispatch
  path uses, so a schedulable-but-not-due pair is skipped exactly as before and a schedulable-and-due pair
  dispatches exactly as before. The evaluation is read-only with respect to the dispatch decision.
- **One consequence the fold states rather than absorbs:** the reconciler's structured log line is now the
  per-booking record, so a tenant with a bad value and 100,000 in-scope bookings writes a proportionate number
  of log lines. That is *proportional to bookings by design* — `:445` says the counter counts `(tenant, tier)`
  pairs and the log answers how many bookings — and log volume is not an alert, so it does not recreate the storm
  the bound exists to prevent. D6's hygiene rule is satisfied: the counter carries no tier id, and the log is
  precisely where `:447` puts *which* tier.

**Part 3 — *how often*, once for both classes: the bound is REAL. I tried three ways to break it and could not.**

| Attack on the bound | Result |
| --- | --- |
| **One tick, one replica, 100,000 bookings in scope, one bad `morning_of`** | **One increment.** The dedup set is local to the tick, so the first `(kid, tier)` hit wins and every later per-booking evaluation for that tier is already in the set. This is the case `:445` states and it holds |
| **Three replicas** | **Three increments per tick**, which is exactly the stated `… × reconciler replicas` term. Per-replica local state cannot de-duplicate across replicas, and the ADR does not pretend it can — it puts the replica count **in** the bound rather than claiming an invariance it cannot have. Declining to pin cadence or replica count is correct for the same reason: the claim is *independence from booking volume*, which holds for any value of either |
| **Tick N+1 starts before tick N finishes** (overlapping ticks on one replica) | **Still once per tick.** The set is scoped to *a* tick, so two overlapping ticks are two ticks and each contributes its own increment. The bound `tiers × ticks × replicas` already counts them. No violation, and no new rate class: the quantity is a function of ticks, which is the unit the operator controls |

Three properties make this a bound rather than an adjective, and I re-derived each: the dedup key is
**`(kid, tier)`**, and a tick is defined as **one sweep of one tenant's scoped query** (`:445`, citing `:459`), so
`kid` is fixed within a tick and the set need only hold tier ids — **no cross-tenant bleed and no cross-tenant
counter mixing**. The rule is **normative** ("increments **at most** once per `(kid, tier)` per reconciliation
tick"), so a builder who validated `reminder_tiers` on some other schedule would be violating a MUST rather than
misreading a comment — which is the difference that made B5′ blocking and this one not. And **no §1 migration
item arises**: the dedup state is a local variable, so `reminder_tiers` stays a value-shape decision on an
existing allowlisted `JSONB` key and R9's no-migration argument survives intact, as `:858` now says.

**Did the withdrawal propagate? Yes — I swept for it, because a fixed rule surviving verbatim in a mirror is the
one failure this ADR has now served four times.** I grepped the whole file for `once per load`, `per booking`,
`never once per booking`, `runs on the tier value`, `loads the value`, `load-time`, `configuration defect`,
`configuration refusal`, and `notification_tier_unschedulable_total`, and classified every hit by whether it sits
in the architect's prose, in a reviewer block, or in a disposition row:

| Location | Old frequency claim present? | Disposition |
| --- | --- | --- |
| `:445` (the ruling) | **withdrawn by name**, all three clauses, each with its reason — and the paragraph closes by restating that the disposition, label set, operator-only visibility and the span test's input set are unchanged | **corrected** |
| `:712` (D9 inventory) | **corrected in place** — "a tier **value**" → "a tier … for some booking", plus "for a day-anchored tier the refused thing is the `(tier, booking)` pair, not the value", and the frequency pointer | **corrected** (see N13 on one clause of it) |
| `:858` (R9's owner-table mirror) | **corrected** — the load-time premise is replaced by "the check runs wherever the deciding input lives — at load for an offset tier, per booking for a day-anchored one", naming B7 as the reason | **corrected** |
| `:1428` (round-5 N6 disposition row) | **corrected by addition, in place in the cell** — the cell now quotes its own superseded clause and says so ("is corrected in round 6: … the load-time premise was true only of an *offset* tier") | **corrected, append-only inside the cell** — the right discipline, and the only one available |
| `:1449`, `:1501` (round-4 / round-5 self-audit rows) | none — they are historical records of earlier folds and correctly describe them | **correct as history** |
| `:4290`, `:4291`, `:4304`, `:4309`, `:4316`, `:4483` | **yes, verbatim** — in **my own round-6 block**, where they are the quotation of the defect being raised | **append-only, correct** |

**Five of ten prose occurrences carried the old claim; all five now carry the correction, and no mirror, evidence
row, disposition row or alternative row retains the refuted premise.** I checked the mirror specifically because
my round-6 review is on record as having compared it against D4 on four things, found four agreements, and missed
the fifth — and `:858` now agrees with D4 on the fifth as well as the four.

#### `security`'s ACCEPT survives — YES, and I recomputed both digests from the blobs rather than trusting the report

**Yes, it survives, and I did not reopen it.** The reasoning, so a reader can check it rather than take it:

- **Both surfaces reproduce exactly, and I derived the "before" side from the pre-fold blob** — not from a file
  that has since moved, which is the check that matters:

  | Surface | Range | `sha256` at `HEAD` | `sha256` at `47f33213^` (pre-fold blob) | Result |
  | --- | --- | --- | --- | --- |
  | **Guard (d)** | `:305-355` | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | `ed345778fb089541790c0a8d9e600291a79a3466a6774e23ad58f75f2e1a1498` | **byte-identical** |
  | **The D9 span test** | `:767` (was `:747` at `c287b868`) | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | `4e630ac9edbb95fdb4bebde9011dcf001ec3a603048bb44a4cc9808f58d82071` | **byte-identical** |

- **The span test's input set is unchanged, and I reached that from the label sets rather than from the
  disposition row.** The fold's only touch inside D9 is one clause in `:712`'s "Answers" cell. I extracted that
  cell from the pre-fold blob and from `HEAD` and diffed them: **the shape cell is byte-identical** —
  ``counter, `kid` + scope labels only, **no `reason` label`` — and `:729`'s visibility row is byte-identical too.
  So the counter gains **no tenant-readable vector**, the invariant's five held values (`d`, `f`, `transient`,
  `c1`, `c2`) are untouched, and the span test is byte-identical rather than merely still-true. Nothing in this
  fold touches a label set, so the differencing attack's span cannot have grown.
- **B7's fix cannot move the surface either, and I checked it against the labels rather than by assertion.** The
  fix changes an increment **frequency** and an **evaluation site**. Neither creates a series, a label, or a
  dimension the span ranges over; the counter remains `kid`-labelled, `reason`-free and operator-only, so it is
  not an input the span test reads. This is the same reasoning I gave in round 6 and it has not changed.
- **Nine of nine reviewer blocks byte-intact.** I hashed each block by heading across `47f33213` and `HEAD`:
  the eight blocks that existed at the round-5 fold are byte-identical, and my round-6 block is the ninth,
  appended. The two apparent mismatches I hit on the way were my own extraction artifacts, not edits — the
  security ACCEPT block diffs empty at 387 lines / 36,061 bytes, and the other was the known EOF-newline
  artifact (see the concurrency note at the end of this block).

#### Is the recorded citation-sweep method reproducible? My ruling — partly, and that is **not** blocking

I ran the method at `:1195` against both blobs rather than reasoning about it, because a reproducibility claim
is either reproducible or it is not.

| Figure | ADR's table | My run, recorded method | Verdict |
| --- | --- | --- | --- |
| Occurrences, architect's prose (HEAD) | **378** | **378** | **reproduces exactly** |
| Occurrences, whole file (HEAD) | **884** | **884** | **reproduces exactly** |
| Headings / link occurrences / distinct targets (HEAD) | **174 / 172 / 43** | **174 / 172 / 43** | **reproduces exactly** |
| Out of range, prose and whole file | **0** | **0** | **reproduces** |
| Cited but untracked | **2** (`signup-fields.md`, `mfa.md`) | **2** — the same two | **reproduces** |
| Occurrences against `c287b868`, prose / whole | **359 / 756** | **359 / 756** | **reproduces exactly — including the disclosure's own numbers** |
| Distinct pairs, HEAD prose | **242** | 242 on a literal key; **210** if a uniquely-resolvable bare basename is canonicalised into `file` first | **implementation-sensitive — see N14** |
| Distinct pairs, `c287b868` prose | **227** (disclosed as not comparable to the old 195) | 233 literal / 201 resolved | **implementation-sensitive — see N14** |
| Unresolved bare basenames, prose / whole | **4 / 9** | 6 / 14 under my resolver, which assigns the two untracked files to the untracked column instead and additionally finds `README.md`, `store.go`, `main.go` | **the ADR undercounts by a few; every form it does list is a bare basename, exactly as it says** |

**My ruling, in three parts.**

1. **The author's disclosure is CORRECT, and it is a disclosure against the author's own earlier figures.** The
   recorded method run against `c287b868`'s blob returns **359** occurrences where the round-3 table said **353**
   — I reproduced the disclosed figure to the digit. So the round-3 numbers genuinely were not reproducible by
   any recorded method, which is precisely what `:1195` says, and the author's stated conclusion — *"a count
   whose method is unrecorded is a claim about a pass, not evidence about the file"* — is the right one. Writing
   down the method **and disclosing against your own prior table** is the behaviour the evidence chain needs.
2. **The method is sound for the results the sweep gates, and those results reproduce exactly.** Out-of-range 0,
   untracked 2, all unresolved forms bare basenames, anchors 0 broken: I re-derived every one from source rather
   than from the table, including a separate resolution pass that reports **0 unresolved in-document anchor
   targets** once slug-algorithm differences are normalised. **A sweep whose distinct-pair count is
   implementation-sensitive still produces a trustworthy range check**, because the range check does not depend on
   the distinct-pair count.
3. **The residual is real and is N14: the method does not record two choices that move a number it reports.** It
   does not say how a *uniquely-resolvable* bare basename is canonicalised into the `file` component of the
   `(file, start, end)` triple, and it does not say how a comma-list like `stream.go:11,15,24-26` is tokenised.
   Those two unrecorded choices are the whole difference between 242 and 210, and between 227 and 233. **This is a
   finding about the completeness of a method disclosure, not about the soundness of the evidence chain**, and it
   is non-blocking on a specific ground: a reviewer reproducing the sweep gets **a different count of the same
   set of resolved locators**, not a different verdict on any of them. No out-of-range, untracked, or unresolved
   result moves.

#### Non-blocking observations

**N12 — `:445`'s cost sentence characterises its own change loosely, in the one sentence written to justify it.**
"Evaluating before the due filter costs a predicate over rows the sweep already reads (`:416`)" — `:416` describes
the query as *"CONFIRMED bookings whose slot has not yet passed **with a due tier** and no dispatch row"*, so the
sweep as specified reads **due** rows. The new requirement widens the candidate set within the scope term from
due-filtered to **every in-scope CONFIRMED booking**, which is a real increase in rows read, not only in predicates
evaluated. **Not blocking**, on two grounds: the widened set is inside the bound D4 limit 1 already publishes at
`:459` ("bounded by the tenant's own CONFIRMED bookings … `N schemas per tick`", owner `database-lead`), and the
requirement itself is stated unambiguously, so a builder is told exactly what to evaluate over exactly which set —
the imprecise sentence is the cost rationale, not the instruction. Recorded because it is the descriptive layer in
a newly written sentence, which is where this document's last two defects were.

**N13 — `:712` says in one sentence that the frequency is not restated there, and then restates it.** The cell
reads "Its increment frequency is stated once, in that requirement, and **not restated here**: at most once per
`(kid, tier)` per reconciliation tick." The bound is correct, identical to `:445`'s, and correctly attributed to
B7; only the "not restated here" clause contradicts what the same sentence does. Dropping those four words (or
dropping the restatement) resolves it. **Not blocking** — two consistent statements of the same number cannot
produce two implementations.

**N14 — the sweep method does not record two choices that move one of the figures it reports.** Detailed in the
ruling above. **Not blocking**, on the ground stated there: the affected figure (distinct pairs) gates nothing,
every gated result reproduces exactly, and the untracked-file disclosure — the reason the bare-basename pass
exists — reproduces exactly. It is recorded because the whole point of writing the method down was to make the
numbers reproducible rather than trustworthy, and the honest completion of that intent is to pin these two.

**N15 — a stale range pointer in **my own** round-6 block, recorded here by addition rather than edited.** My
round-6 block's evidence line cites `ADR-030:… 1440-1449` for the round-4 guard/span verification range. This fold
deleted one **blank line** at (pre-fold) `:1450` — the missing blank line before
`### My own round-5 self-audit`, a heading-spacing fix in the author's own prose, not in a reviewer block — so that
range is now `:1440-1448`. **The substantive claim is unaffected**: I recomputed both digests from the blobs this
round and both match. This is N11's class one round later, in the same append-only file, and I am recording it on
exactly the terms N11 was recorded on. It is also the reason I would not treat a bare line pointer into an
append-only file as durable evidence in either direction.

#### Implementability of D1–D11 — everything buildable, **D4 unblocked**

| Ruling | Verdict | The load-bearing check, and what regressed (nothing) |
| --- | --- | --- |
| **D1** | **Buildable** | Unchanged. One closed `TriggerRef` union, `{from}` on all four booking arms, `Reason` as the discriminator, D4's competing tuple still deleted |
| **D2** | **Buildable** | Unchanged. Per-channel rows carry decision + basis; both OPEN items named with owners |
| **D3** | **Buildable** | Unchanged. Guard (d) byte-identical (digest recomputed above) and implementable as specified |
| **D4** | **BUILDABLE — unblocked.** B7 is the last item that touched it, and B6′ was discharged last round | `:423`'s MUST, `:436-438`'s single test, `:441`'s single disposition, `:445`'s split verdict/frequency with a real bound, and `:453`'s guarantee at its true width all agree with each other and with R9's mirror at `:858`. **A builder can now write the reconciler's tier check end to end without inventing anything** — which is the test, and which was false for three rounds. The three honest limits at `:459-461` and the materialization precondition with R13 are unchanged |
| **D5** | **Buildable** | Unchanged. Ten canonical slugs with class, bound and recoverability; I re-read the table and D9's partition against each other again this round: **4 `TERMINAL` + 2 `RETRYABLE→FAILED_TERMINAL` + 4 `SUPPRESSED` = 10; split 3 tenant + 7 operator = 10, union all ten, intersection ∅** |
| **D6** | **Buildable** | Unchanged. Four rules, closed fact schema with registration-time refusal, the 30-day bound **with an owner**, the `MaxAge` inequality in its corrected direction, scope-term obligations rather than a query filter |
| **D7** | **Buildable** | Unchanged. Every stream parameter named; the two-sided `MaxAge` bound; `Replicas: 3` on a real precedent; the seam's placement ruled with the reversal justified |
| **D8** | **Buildable** | Unchanged. `TenantModels()` membership is mechanical; all five sweep items named including the `schema_name` runtime assertion and the one-`WithSearchPath`-per-tenant invariant |
| **D9** | **Buildable** | "Six named signals" is consistent across the ruling and both tables (`:703` "Six"; `:441`/`:712`/`:1428` correctly say "D9's **original** five"/"D9 named five", which is history, not a stale count). The new counter is `kid` + scope only, no `reason`, operator-only, outside the split's domain by construction — **so the split is still 3 + 7 over D5's ten and the span test's input set is unchanged** |
| **D10** | **Buildable** | Unchanged. Two classes with tracked authority, the untracked source disclosed, every template declaring a purpose, the declined question named as `product`'s with its cost |
| **D11** | **Buildable** | Unchanged. Every deferral has an owner and a trigger; R11/R11b/R12/R13/R14/R15 distinct; rate and queue bounds both numbers with the arithmetic shown; FU-1 recorded with an owner |

**The ordering question is unchanged and still coherent.** The two binding constraints are both still stated (R13
before the worker or reconciler starts; guard (d) as a Phase-B precondition), Phase A still builds and tests under
every attempt terminating `SUPPRESSED`, and **B7's fix created no cycle** — it is a paragraph in a Phase-A
deliverable, and the evaluation site it adds sits inside D4's existing scope term, so it moves no ruling's
scheduling. **`docs/architecture/migration-policy.md` §1 remains untouched:** the dedup state is a local variable
and `reminder_tiers` is an existing allowlisted `JSONB` key with no reader today, so no model, no column and no
`migrate diff` item arises from this fold.

#### `TKT-144` / `TKT-151` / `TKT-155d` — sixth confirmation: **both SURVIVE**, unchanged

Unchanged from rounds 1–5, and this fold re-cut none of them. `TKT-144`: survives in substance, **re-cut
required** — its five in-scope bullets are adopted unchanged and its fail-open rejection at `:48` is D5's governing
asymmetry; what dies is its build surface, because both the TKT-099 interface and the sender implementation are
invalidated, and it still lacks `- **Priority:**` and `- **Agents (lifecycle):**`. `TKT-151`: survives in
substance, **re-cut required and still unbuildable from ADR-030 alone** — every AC is an implementation AC
against a sender that does not exist, and `rg '"net/smtp"'` across all Go sources still returns no matches, so
its "exactly one send path" AC is trivially true today and stays trivially true **because adopting a transport
creates the first SMTP site**; the mechanical check with real content is **exactly one *decrypt* site**.
`TKT-155d`: **no re-cut required** (I concur, sixth time). **Phase A discharges none of either ticket's ACs** — it
ships no mail to an enrolled subject, so it builds the machinery they wait on. **This determination is mine as
owner.**

**Sixth re-verification, as required — `git diff --stat` AND `git status --porcelain` on all three, both empty:**

```
docs/tickets/TKT-144-booking-notification-channel.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-151-notification-transport-build.md   git diff --stat → empty   git status --porcelain → empty
docs/tickets/TKT-155d-notifications-e2e.md             git diff --stat → empty   git status --porcelain → empty
```

I also re-checked the two byte-frozen predecessors: `git diff --stat` over `ADR-007-booking-scheduling-engine.md`
and `ADR-002-temporal-workflows.md` is **empty**. No Go source, no migration, no `docs/architecture/` file, no
`ADR-007`/`ADR-002` body, and **no status line** was modified by this review or by the fold it accepts.

#### The gate is GREEN, and it went green without my slice

`node scripts/gate-doc-integrity.mjs` exits **0**: `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=235  PLACEHOLDER=1
UNDATED=0` / `VERDICT: PASS — no REGRESSION-class finding`. **This is a change from round 6**, where the gate was
red on two malformed decision-log rows in `TKT-231` — another lane's file, which I recorded rather than fixed and
did not stage. That lane has since corrected its own rows; **the gate moved because of their commit, not because
of anything in this ADR, and I want that on the record so nobody reads this verdict as having cleared it.**
`TKT-229` appears in neither the REGRESSION nor the HISTORICAL-DISCLOSED list. The gate remains `devops-qa`'s
final, read-only step at close, and I have not run it as a substitute for that step.

#### AC9 — **satisfied**

AC9's pass bar (`TKT-229:317`; note `:310` in my round-6 block was AC9 before the fold's decision-log rows landed,
and `:303` in my round-5 block was AC3 — see N11 and N15) is a recorded `backend-lead:` verdict carrying `ACCEPT`
from a reviewer who is not the author. **This verdict is plain, unconditional, and carries no outstanding
condition, no follow-up that gates the artifact, and no "accept subject to".** It therefore satisfies AC9, and
**AC9 is satisfied.**

**What the architect may do next, and what nobody may:** promote the status line `draft` → `reviewed`
(`docs/adr/README.md:12` — `reviewed` is earned once every summoned reviewer has returned plain `ACCEPT`, which
is now the case: `security` in round 5, `backend-lead` in round 7), record the promotion, and hand the artifact
to the user for the `accepted` decision. **No agent may set `accepted`** (`:13`), and I set no status line and
ticked no AC box in either file — AC8, AC9, AC10, AC11 and AC12 are QA's and the closer's to record, not a
reviewer's.

**Two things I am deliberately leaving on the table, so the next reader knows they were considered.** **N12** and
**N13** are both one-clause wording corrections in the descriptive layer, **N14** is a one-sentence completion of
a method disclosure, and **N15** is a pointer in prose that is append-only by rule. I could have held
`CHANGES-REQUESTED` for any of them and the fold would have cost another round. **None of them blocks**, on the
specific ground recorded against each: the first two change no number a builder implements, the third changes no
result the sweep gates, and the fourth is in a file whose append-only rule is the whole point. A seventh round
spent on preferences would be a worse outcome for the artifact than an `ACCEPT` with four recorded observations,
and that is the judgement this verdict is making.

#### Evidence run (read-only, 2026-10-06)

`sha256` of `ADR-030:305-355` at `HEAD` **and** at `47f33213^` (`ed345778…a1498`, identical) · `sha256` of
`ADR-030:767` at `HEAD` **and** at `47f33213^:747` (`4e630ac9…2071`, identical) · per-block `sha256` over all nine
`## Review verdicts` blocks at `47f33213` vs `HEAD` (8/8 common blocks byte-identical; the security ACCEPT block
additionally diffed empty at 387 lines / 36,061 bytes) · `git diff -U0 181ec995 HEAD` hunk headers
(`445`, `712`, `858`, `1191-1193`, `1195`, `1428`, one blank-line deletion at pre-fold `1450`, and the appended
response section — **no hunk inside any reviewer block**) · `:712`'s shape cell and `:729` extracted from
`47f33213` and `HEAD` and diffed (identical) · `ADR-030:{416,423,429,436-441,445,447,453,459,710,712,729,737-738,
767,858,1191-1195,1428,1501}` · `TKT-229:{324-325,334-335,317}` · `ADR-007:747`, `:721-737`, `:709`
(`apps/core/cmd/core/serve.go` line count unchanged at 12) · `bookingconfig/allowlist.go:38` ·
`migration-policy.md` §1 · `scripts/gate-doc-integrity.mjs` D1/D2/D3 scope · four independent citation-sweep and
anchor-resolution passes against `HEAD` and `c287b868` · `node scripts/gate-doc-integrity.mjs` (exit 0) ·
`git diff --stat` + `git status --porcelain` on `TKT-144`, `TKT-151`, `TKT-155d`, `ADR-007`, `ADR-002` (all empty).

**Thirty-one citation targets re-resolved across twelve files, plus two blob digests recomputed from the
pre-fold side.** Findings: **0 blocking**, **4 non-blocking** (N12–N15), **0 out-of-range citations** among the
ones I re-resolved, **0 citations whose claim the cited line does not carry** on the fold's own changed lines
(`:445`, `:712`, `:858`, `:1428`, `:1191-1193`, `:1195` — each read against the source and the formula, not
against its own disposition row), and **2 stale pointers, both in my own append-only blocks** (N11, N15),
disclosed rather than fixed. The two digests `security`'s `ACCEPT` rides on were recomputed from the blobs rather
than trusted, and both match.
